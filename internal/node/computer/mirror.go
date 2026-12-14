package computer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxMirrorOutput     = 16 * 1024 * 1024
	mirrorListTimeout   = 4 * time.Second
	mirrorFrameTimeout  = 5 * time.Second
	mirrorActionTimeout = 5 * time.Second
)

// WindowBounds is a desktop window's screen-space frame in points/pixels.
type WindowBounds struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// WindowInfo describes one visible desktop window returned by agent-desktop.
type WindowInfo struct {
	ID         string       `json:"id"`
	App        string       `json:"app_name"`
	Title      string       `json:"title"`
	Bounds     WindowBounds `json:"bounds"`
	Focused    bool         `json:"is_focused"`
	Minimized  bool         `json:"minimized"`
	Visible    bool         `json:"visible"`
	Accessible bool         `json:"accessible"`
}

// Activity describes the latest computer-use tool activity observed on the Node.
type Activity struct {
	SessionID string
	TurnID    string
	Tool      string
	App       string
	WindowID  string
	Label     string
	Active    bool
	Mutating  bool
	UpdatedAt time.Time
}

// CaptureKey identifies one complete helper reply for a particular target.
// Keep only this digest, never an extra copy of the image, between polls.
type CaptureKey struct {
	window, app string
	digest      [sha256.Size]byte
}

// Frame is one captured window screenshot.
type Frame struct {
	WindowID    string
	App         string
	Image       image.Image
	Width       int
	Height      int
	ScaleFactor float64
	CapturedAt  time.Time
	Key         CaptureKey
	Unchanged   bool
}

// Mirror tracks live computer-use activity and drives window listing, window
// screenshot capture, focus, and pointer passthrough via agent-desktop.
type Mirror struct {
	mu           sync.Mutex
	activity     Activity
	nextSub      uint64
	subscribers  map[uint64]func()
	nextToken    uint64
	activeTokens map[uint64]Activity
	run          func(ctx context.Context, inv Invocation, args []string, limit int64) ([]byte, bool, error)
}

func (m *Mirror) runner(ctx context.Context, inv Invocation, args []string, limit int64) ([]byte, bool, error) {
	if m != nil && m.run != nil {
		return m.run(ctx, inv, args, limit)
	}
	return executeBounded(ctx, inv, args, false, limit)
}

// RecordActivity updates the current computer-use activity and notifies subscribers.
func (m *Mirror) RecordActivity(act Activity) {
	if m == nil {
		return
	}
	if act.UpdatedAt.IsZero() {
		act.UpdatedAt = time.Now()
	}
	m.mu.Lock()
	if act.App == "" && act.WindowID == "" && m.activity.SessionID == act.SessionID {
		act.App = m.activity.App
		act.WindowID = m.activity.WindowID
	}
	m.activity = act
	subs := make([]func(), 0, len(m.subscribers))
	for _, fn := range m.subscribers {
		subs = append(subs, fn)
	}
	m.mu.Unlock()
	for _, fn := range subs {
		fn()
	}
}

// BeginActivity records an in-flight computer-use tool call and returns a
// token to pair with EndActivity so overlapping calls do not prematurely clear
// the active state.
func (m *Mirror) BeginActivity(act Activity) uint64 {
	if m == nil {
		return 0
	}
	if act.UpdatedAt.IsZero() {
		act.UpdatedAt = time.Now()
	}
	act.Active = true
	m.mu.Lock()
	m.nextToken++
	token := m.nextToken
	if m.activeTokens == nil {
		m.activeTokens = map[uint64]Activity{}
	}
	if act.App == "" && act.WindowID == "" && m.activity.SessionID == act.SessionID && m.activity.TurnID == act.TurnID {
		act.App = m.activity.App
		act.WindowID = m.activity.WindowID
	}
	m.activeTokens[token] = act
	m.activity = act
	subs := make([]func(), 0, len(m.subscribers))
	for _, fn := range m.subscribers {
		subs = append(subs, fn)
	}
	m.mu.Unlock()
	for _, fn := range subs {
		fn()
	}
	return token
}

// EndActivity completes one BeginActivity call. Active stays true while any
// other tool call remains in flight, and stale completions from an earlier
// session do not overwrite a newer session's metadata.
func (m *Mirror) EndActivity(token uint64, doneApp, doneWindow string) {
	if m == nil || token == 0 {
		return
	}
	m.mu.Lock()
	started, ok := m.activeTokens[token]
	if !ok {
		m.mu.Unlock()
		return
	}
	delete(m.activeTokens, token)
	if m.activity.SessionID == started.SessionID && m.activity.TurnID == started.TurnID && m.nextToken == token {
		if doneApp != "" {
			m.activity.App = doneApp
		}
		if doneWindow != "" {
			m.activity.WindowID = doneWindow
		}
	}
	m.activity.Active = len(m.activeTokens) > 0
	m.activity.UpdatedAt = time.Now()
	subs := make([]func(), 0, len(m.subscribers))
	for _, fn := range m.subscribers {
		subs = append(subs, fn)
	}
	m.mu.Unlock()
	for _, fn := range subs {
		fn()
	}
}

// ClearActive atomically clears in-flight tokens belonging to sessionID and
// marks Active=false when no active calls remain, preventing stale releases
// from clobbering newer turns.
func (m *Mirror) ClearActive(sessionID string) {
	m.clearActivity(func(a Activity) bool { return sessionID == "" || a.SessionID == sessionID })
}

// ClearTurn settles only this lease's turn, even if another turn in the same
// session has already begun.
func (m *Mirror) ClearTurn(sessionID, turnID string) {
	m.clearActivity(func(a Activity) bool { return a.SessionID == sessionID && a.TurnID == turnID })
}

func (m *Mirror) clearActivity(matches func(Activity) bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	changed := false
	for tok, act := range m.activeTokens {
		if matches(act) {
			delete(m.activeTokens, tok)
			changed = true
		}
	}
	stillActive := len(m.activeTokens) > 0
	if !changed && (!m.activity.Active || !matches(m.activity)) {
		m.mu.Unlock()
		return
	}
	if !stillActive && matches(m.activity) {
		m.activity.Active = false
		m.activity.UpdatedAt = time.Now()
	} else if changed {
		m.activity.Active = stillActive
		m.activity.UpdatedAt = time.Now()
	}
	subs := make([]func(), 0, len(m.subscribers))
	for _, fn := range m.subscribers {
		subs = append(subs, fn)
	}
	m.mu.Unlock()
	for _, fn := range subs {
		fn()
	}
}

// CurrentActivity returns the most recently recorded computer-use activity.
func (m *Mirror) CurrentActivity() Activity {
	if m == nil {
		return Activity{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activity
}

// SessionActivity never borrows the node-wide busy bit or a different
// conversation's target. Retain only in-flight calls and the latest reply.
func (m *Mirror) SessionActivity(session string) Activity {
	if m == nil || session == "" {
		return Activity{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var latest uint64
	var act Activity
	for token, pending := range m.activeTokens {
		if pending.SessionID == session && token > latest {
			act, latest = pending, token
		}
	}
	if latest == 0 && m.activity.SessionID == session {
		act = m.activity
		act.Active = act.Active && len(m.activeTokens) == 0
	}
	return act
}

// Subscribe registers a listener notified whenever Activity changes.
func (m *Mirror) Subscribe(fn func()) func() {
	if m == nil || fn == nil {
		return func() {}
	}
	m.mu.Lock()
	if m.subscribers == nil {
		m.subscribers = map[uint64]func(){}
	}
	m.nextSub++
	id := m.nextSub
	m.subscribers[id] = fn
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		delete(m.subscribers, id)
		m.mu.Unlock()
	}
}

// ErrWindowNotFound identifies a stale mirror target even through wrapped helper errors.
var ErrWindowNotFound = errors.New("WINDOW_NOT_FOUND")

type helperEnvelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func parseEnvelope(body []byte) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, errors.New("computer helper returned empty output")
	}
	var env helperEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, fmt.Errorf("decode computer helper response: %w", err)
	}
	if !env.OK {
		if env.Error != nil && env.Error.Code == "WINDOW_NOT_FOUND" {
			return nil, fmt.Errorf("%w: %s", ErrWindowNotFound, env.Error.Message)
		}
		if env.Error != nil && env.Error.Message != "" {
			return nil, fmt.Errorf("%s: %s", env.Error.Code, env.Error.Message)
		}
		return nil, errors.New("computer helper command failed")
	}
	return env.Data, nil
}

// ListWindows returns open desktop windows sorted with visible titled windows first.
func (m *Mirror) ListWindows(ctx context.Context, inv Invocation) ([]WindowInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, mirrorListTimeout)
	defer cancel()
	body, _, err := m.runner(ctx, inv, []string{"list-windows"}, maxMirrorOutput)
	if err != nil {
		return nil, err
	}
	data, err := parseEnvelope(body)
	if err != nil {
		return nil, err
	}
	var windows []WindowInfo
	if err := json.Unmarshal(data, &windows); err != nil {
		return nil, fmt.Errorf("decode windows list: %w", err)
	}
	filtered := make([]WindowInfo, 0, len(windows))
	for _, w := range windows {
		if w.ID == "" {
			continue
		}
		if w.Bounds.Width <= 1 || w.Bounds.Height <= 1 {
			continue
		}
		filtered = append(filtered, w)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		a, b := filtered[i], filtered[j]
		if a.Minimized != b.Minimized {
			return !a.Minimized
		}
		aNamed, bNamed := strings.TrimSpace(a.Title) != "", strings.TrimSpace(b.Title) != ""
		if aNamed != bNamed {
			return aNamed
		}
		if a.Focused != b.Focused {
			return a.Focused
		}
		if la, lb := strings.ToLower(a.App), strings.ToLower(b.App); la != lb {
			return la < lb
		}
		if a.App != b.App {
			return a.App < b.App
		}
		return a.Title < b.Title
	})
	return filtered, nil
}

type screenshotData struct {
	Data        string  `json:"data"`
	Format      string  `json:"format"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	ScaleFactor float64 `json:"scale_factor"`
}

// CaptureWindow captures a single PNG frame of the requested window or app.
func (m *Mirror) CaptureWindow(ctx context.Context, inv Invocation, windowID, app string) (Frame, error) {
	return m.CaptureWindowSince(ctx, inv, windowID, app, CaptureKey{})
}

// CaptureWindowSince still checks the live window. When the response matches
// the displayed frame exactly, skip JSON, base64, PNG and bitmap upload.
func (m *Mirror) CaptureWindowSince(ctx context.Context, inv Invocation, windowID, app string, previous CaptureKey) (Frame, error) {
	args := []string{"screenshot"}
	trimmedID := strings.TrimSpace(windowID)
	trimmedApp := strings.TrimSpace(app)
	switch {
	case trimmedID != "":
		args = append(args, "--window-id="+trimmedID)
	case trimmedApp != "":
		args = append(args, "--app="+trimmedApp)
	default:
		return Frame{}, errors.New("window id or app name is required")
	}
	ctx, cancel := context.WithTimeout(ctx, mirrorFrameTimeout)
	defer cancel()
	body, ok, err := m.runner(ctx, inv, args, maxMirrorOutput)
	if err != nil {
		return Frame{}, err
	}
	if err := ctx.Err(); err != nil {
		return Frame{}, err
	}
	key := CaptureKey{windowID, app, sha256.Sum256(body)}
	if ok && key == previous {
		return Frame{WindowID: windowID, App: app, Key: key, Unchanged: true, CapturedAt: time.Now()}, nil
	}
	data, err := parseEnvelope(body)
	if err != nil {
		if !ok {
			return Frame{}, fmt.Errorf("agent-desktop screenshot failed: %w", err)
		}
		return Frame{}, err
	}
	var shot screenshotData
	if err := json.Unmarshal(data, &shot); err != nil {
		return Frame{}, fmt.Errorf("decode screenshot payload: %w", err)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(shot.Data))
	if err != nil {
		return Frame{}, fmt.Errorf("decode screenshot base64: %w", err)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return Frame{}, fmt.Errorf("decode screenshot image: %w", err)
	}
	w, h := shot.Width, shot.Height
	if w <= 0 || h <= 0 {
		b := img.Bounds()
		w, h = b.Dx(), b.Dy()
	}
	return Frame{
		WindowID:    windowID,
		App:         app,
		Image:       img,
		Width:       w,
		Height:      h,
		ScaleFactor: shot.ScaleFactor,
		CapturedAt:  time.Now(),
		Key:         key,
	}, nil
}

// FocusWindow brings the target window to the front for manual takeover.
func (m *Mirror) FocusWindow(ctx context.Context, inv Invocation, windowID, app string) error {
	args := []string{"focus-window", "--headed"}
	trimmedID := strings.TrimSpace(windowID)
	trimmedApp := strings.TrimSpace(app)
	switch {
	case trimmedID != "":
		args = append(args, "--window-id="+trimmedID)
	case trimmedApp != "":
		args = append(args, "--app="+trimmedApp)
	default:
		return errors.New("window id or app name is required")
	}
	ctx, cancel := context.WithTimeout(ctx, mirrorActionTimeout)
	defer cancel()
	body, ok, err := m.runner(ctx, inv, args, maxOutput)
	if err != nil {
		return err
	}
	_, err = parseEnvelope(body)
	if err != nil && !ok {
		return fmt.Errorf("agent-desktop focus-window failed: %w", err)
	}
	return err
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func validWindowBounds(b WindowBounds) bool {
	return b.Width > 0 && b.Height > 0 &&
		!math.IsNaN(b.X) && !math.IsInf(b.X, 0) &&
		!math.IsNaN(b.Y) && !math.IsInf(b.Y, 0) &&
		!math.IsNaN(b.Width) && !math.IsInf(b.Width, 0) &&
		!math.IsNaN(b.Height) && !math.IsInf(b.Height, 0)
}

// ClickWindow forwards a normalized [0,1]x[0,1] canvas click to absolute screen
// coordinates within the target window's bounds.
func (m *Mirror) ClickWindow(ctx context.Context, inv Invocation, win WindowInfo, normX, normY float64) error {
	if !validWindowBounds(win.Bounds) {
		return errors.New("window bounds are unavailable")
	}
	nx, ny := clamp01(normX), clamp01(normY)
	maxX := math.Max(0, win.Bounds.Width-1)
	maxY := math.Max(0, win.Bounds.Height-1)
	x := math.Round(win.Bounds.X + nx*maxX)
	y := math.Round(win.Bounds.Y + ny*maxY)
	args := []string{"mouse-click", "--headed", fmt.Sprintf("--xy=%.0f,%.0f", x, y)}
	ctx, cancel := context.WithTimeout(ctx, mirrorActionTimeout)
	defer cancel()
	body, ok, err := m.runner(ctx, inv, args, maxOutput)
	if err != nil {
		return err
	}
	_, err = parseEnvelope(body)
	if err != nil && !ok {
		return fmt.Errorf("agent-desktop mouse-click failed: %w", err)
	}
	return err
}

// ScrollWindow sends a vertical mouse-wheel scroll at the center of win.
// direction must be "up" or "down".
func (m *Mirror) ScrollWindow(ctx context.Context, inv Invocation, win WindowInfo, direction string, amount int) error {
	if !validWindowBounds(win.Bounds) {
		return errors.New("window bounds are unavailable")
	}
	if amount <= 0 {
		amount = 3
	}
	dy := -amount
	if strings.EqualFold(direction, "up") {
		dy = amount
	}
	x := math.Round(win.Bounds.X + win.Bounds.Width/2)
	y := math.Round(win.Bounds.Y + win.Bounds.Height/2)
	args := []string{
		"mouse-wheel",
		"--headed",
		fmt.Sprintf("--x=%.0f", x),
		fmt.Sprintf("--y=%.0f", y),
		fmt.Sprintf("--dy=%d", dy),
	}
	ctx, cancel := context.WithTimeout(ctx, mirrorActionTimeout)
	defer cancel()
	body, _, err := m.runner(ctx, inv, args, maxOutput)
	if err != nil {
		return err
	}
	_, err = parseEnvelope(body)
	return err
}
