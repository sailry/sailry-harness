package hostui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ShareNodeOption describes one selectable network/relay route in the Share Window.
type ShareNodeOption struct {
	ID        string
	Title     string
	TitleKey  string
	DescKey   string
	Locales   map[string]string
	Selection *protocol.NetworkSelection
	LatencyMS *uint64
	Probing   bool
	Custom    bool
}

// ShareWindowModel holds the renderable state and callbacks of the Share Window.
type ShareWindowModel struct {
	AppName          string
	LoopbackOnly     bool
	NodeSwitching    bool
	SelectedNodeID   string
	Nodes            []ShareNodeOption
	CustomAddress    string
	CustomError      string
	StateKind        string // "preparing", "retrying", "ready", "paired", "failed"
	Code             string
	RemainingSeconds int
	TotalSeconds     int
	Copied           bool
	OnSelectNode     func(id string)
	OnChangeCustom   func(address string)
	OnApplyCustom    func(address string)
	OnCopyCode       func()
	OnRefreshCode    func()
}

// ShareController manages network route selection, live ShareForRole sessions, and the native Share Window.
type ShareController struct {
	ctx           context.Context
	appName       string
	endpoint      *link.Link
	controller    *client.Client
	pairingOrigin string
	copyClipboard func(string)
	onPaired      func()
	onVisibility  func()

	updates     windowUpdates
	mu          sync.Mutex
	model       ShareWindowModel
	revision    uint64
	presets     []protocol.NetworkPreset
	win         *mygo.Window
	shareCancel context.CancelFunc
	shareGen    uint64
	copyTimer   *time.Timer
}

// NewShareController constructs a ShareController for standalone Host.
func NewShareController(ctx context.Context, appName string, endpoint *link.Link, controller *client.Client, pairingOrigin string, onPaired func(), onVisibility func()) *ShareController {
	sc := &ShareController{
		ctx:           ctx,
		appName:       appName,
		endpoint:      endpoint,
		controller:    controller,
		pairingOrigin: pairingOrigin,
		copyClipboard: func(text string) { mygo.Clipboard.WriteText(text) },
		onPaired:      onPaired,
		onVisibility:  onVisibility,
		model: ShareWindowModel{
			AppName:        appName,
			SelectedNodeID: "auto",
			StateKind:      "preparing",
			TotalSeconds:   60,
			Nodes:          defaultShareNodeOptions(),
		},
	}
	sc.model.OnSelectNode = sc.selectNode
	sc.model.OnChangeCustom = func(addr string) {
		sc.mu.Lock()
		sc.model.CustomAddress = addr
		sc.model.CustomError = ""
		sc.mu.Unlock()
		sc.invalidate()
	}
	sc.model.OnApplyCustom = sc.applyCustomNode
	sc.model.OnCopyCode = sc.copyCode
	sc.model.OnRefreshCode = func() { sc.restartShareSession() }
	return sc
}

func defaultShareNodeOptions() []ShareNodeOption {
	direct := protocol.NetworkSelection{Kind: "direct"}
	return []ShareNodeOption{
		{
			ID:       "auto",
			TitleKey: "hostui_share_node_auto",
			DescKey:  "hostui_share_node_auto_desc",
		},
		{
			ID:        "direct",
			TitleKey:  "hostui_share_node_direct",
			DescKey:   "hostui_share_node_direct_desc",
			Selection: &direct,
		},
		{
			ID:       "custom",
			TitleKey: "hostui_share_node_custom",
			DescKey:  "hostui_share_node_custom_desc",
			Custom:   true,
		},
	}
}

func (sc *ShareController) snapshot() ShareWindowModel {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	m := sc.model
	m.Nodes = append([]ShareNodeOption(nil), m.Nodes...)
	return m
}

func (sc *ShareController) invalidate() {
	sc.mu.Lock()
	win := sc.win
	sc.mu.Unlock()
	sc.updates.notify(win)
}

// IsVisible reports whether the Share Window is currently open and visible.
func (sc *ShareController) IsVisible() bool {
	sc.mu.Lock()
	win := sc.win
	sc.mu.Unlock()
	return win != nil && !win.IsDestroyed() && win.IsVisible()
}

// Show opens or raises the Share Window and starts a live executor pairing session.
func (sc *ShareController) Show(lang string) {
	sc.mu.Lock()
	win := sc.win
	sc.mu.Unlock()

	title := TextIn(lang, "hostui_share_window_title", "app", sc.appName)
	if win != nil && !win.IsDestroyed() {
		win.SetTitle(title)
		win.Show()
		win.Focus()
		sc.invalidate()
		if sc.onVisibility != nil {
			sc.onVisibility()
		}
		sc.loadNetworkAndShare()
		return
	}

	created := mygo.NewWindow(mygo.WindowOptions{
		Title:          title,
		Width:          660,
		Height:         640,
		MinWidth:       580,
		MinHeight:      560,
		UseContentSize: true,
		Content:        sc.view(),
	})
	created.OnClose(func(e *mygo.CloseEvent) {
		if sc.ctx.Err() == nil {
			e.PreventDefault()
			sc.Hide()
		}
	})
	created.OnClosed(func() {
		sc.stopShareSession()
		sc.mu.Lock()
		if sc.win == created {
			sc.win = nil
		}
		sc.mu.Unlock()
		if sc.onVisibility != nil {
			sc.onVisibility()
		}
	})

	sc.mu.Lock()
	sc.win = created
	sc.mu.Unlock()
	created.Show()
	created.Focus()
	if sc.onVisibility != nil {
		sc.onVisibility()
	}
	sc.loadNetworkAndShare()
}

// Hide hides the Share Window and cancels its active pairing session.
func (sc *ShareController) Hide() {
	sc.stopShareSession()
	sc.mu.Lock()
	win := sc.win
	sc.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Hide()
	}
	if sc.onVisibility != nil {
		sc.onVisibility()
	}
}

// Destroy closes the Share Window during Host shutdown.
func (sc *ShareController) Destroy() {
	sc.stopShareSession()
	sc.mu.Lock()
	win := sc.win
	sc.win = nil
	sc.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Destroy()
	}
}

func (sc *ShareController) loadNetworkAndShare() {
	sc.restartShareSession()
	if sc.controller == nil {
		return
	}
	go func() {
		settings, ok := sc.readNetworkSettings(sc.ctx)
		if ok {
			sc.mu.Lock()
			sc.revision = settings.Revision
			sc.model.LoopbackOnly = settings.Effective == nil
			active := settings.Effective
			if active == nil {
				active = settings.Selection
			}
			sc.syncSelectedNodeLocked(active)
			sc.mu.Unlock()
			sc.invalidate()
		}

		if listing, ok := sc.listPresets(sc.ctx, false); ok {
			sc.applyPresets(listing.Presets)
		}
		if listing, ok := sc.listPresets(sc.ctx, true); ok {
			sc.applyPresets(listing.Presets)
		}
	}()
}

func (sc *ShareController) applyPresets(presets []protocol.NetworkPreset) {
	sc.mu.Lock()
	sc.presets = presets
	direct := protocol.NetworkSelection{Kind: "direct"}
	nodes := []ShareNodeOption{
		{
			ID:       "auto",
			TitleKey: "hostui_share_node_auto",
			DescKey:  "hostui_share_node_auto_desc",
		},
		{
			ID:        "direct",
			TitleKey:  "hostui_share_node_direct",
			DescKey:   "hostui_share_node_direct_desc",
			Selection: &direct,
		},
	}
	for _, preset := range presets {
		if preset.Selection.Kind != "custom" || preset.ID == "direct" || preset.ID == "custom" {
			continue
		}
		if _, err := link.NetworkRelayURLs(sc.ctx, preset.Selection); err != nil {
			continue
		}
		sel := preset.Selection
		nodes = append(nodes, ShareNodeOption{
			ID:        "preset/" + preset.ID,
			Title:     preset.Label.Label,
			Locales:   preset.Label.Locales,
			DescKey:   "hostui_share_node_preset_desc",
			Selection: &sel,
		})
	}
	nodes = append(nodes, ShareNodeOption{
		ID:       "custom",
		TitleKey: "hostui_share_node_custom",
		DescKey:  "hostui_share_node_custom_desc",
		Custom:   true,
	})
	sc.model.Nodes = nodes
	if sc.endpoint != nil {
		sc.syncSelectedNodeLocked(sc.endpoint.NetworkSelection())
	}
	sc.mu.Unlock()
	sc.invalidate()

	// Probe preset latencies concurrently.
	for _, preset := range presets {
		sel := preset.Selection
		id := "preset/" + preset.ID
		go func() {
			ms := sc.probeSelection(sc.ctx, sel)
			if ms == nil {
				return
			}
			sc.mu.Lock()
			for i := range sc.model.Nodes {
				if sc.model.Nodes[i].ID == id {
					sc.model.Nodes[i].LatencyMS = ms
				}
			}
			sc.updateAutoLatencyLocked()
			sc.mu.Unlock()
			sc.invalidate()
		}()
	}
}

func (sc *ShareController) updateAutoLatencyLocked() {
	var best *uint64
	for _, node := range sc.model.Nodes {
		if strings.HasPrefix(node.ID, "preset/") && node.LatencyMS != nil {
			if best == nil || *node.LatencyMS < *best {
				val := *node.LatencyMS
				best = &val
			}
		}
	}
	for i := range sc.model.Nodes {
		if sc.model.Nodes[i].ID == "auto" {
			sc.model.Nodes[i].LatencyMS = best
			break
		}
	}
}

func (sc *ShareController) syncSelectedNodeLocked(active *protocol.NetworkSelection) {
	if active == nil {
		return
	}
	if active.Kind == "direct" {
		sc.model.SelectedNodeID = "direct"
		return
	}
	activeJSON, _ := json.Marshal(active)
	for _, opt := range sc.model.Nodes {
		if opt.Selection != nil {
			optJSON, _ := json.Marshal(opt.Selection)
			if string(optJSON) == string(activeJSON) {
				sc.model.SelectedNodeID = opt.ID
				return
			}
		}
	}
	if active.Kind == "custom" {
		if payload, ok := decodeValue[protocol.NetworkSelectionCustomPayload](active.Data); ok && len(payload.Relays) > 0 {
			sc.model.CustomAddress = link.RelayInputAddress(payload.Relays[0])
		}
		sc.model.SelectedNodeID = "custom"
	}
}

func (sc *ShareController) selectNode(id string) {
	sc.mu.Lock()
	sc.model.SelectedNodeID = id
	sc.model.CustomError = ""
	if id == "custom" {
		sc.mu.Unlock()
		sc.invalidate()
		return
	}
	var target protocol.NetworkSelection
	found := false
	if id == "auto" {
		target, found = sc.bestAutoSelectionLocked()
	} else {
		for _, opt := range sc.model.Nodes {
			if opt.ID == id && opt.Selection != nil {
				target = *opt.Selection
				found = true
				break
			}
		}
	}
	sc.mu.Unlock()
	sc.invalidate()
	if found {
		go sc.applyNetworkSelection(target)
	}
}

func (sc *ShareController) bestAutoSelectionLocked() (protocol.NetworkSelection, bool) {
	var chosen *protocol.NetworkSelection
	var bestMS *uint64
	for _, opt := range sc.model.Nodes {
		if strings.HasPrefix(opt.ID, "preset/") && opt.Selection != nil {
			if chosen == nil || (opt.LatencyMS != nil && (bestMS == nil || *opt.LatencyMS < *bestMS)) {
				sel := *opt.Selection
				chosen = &sel
				bestMS = opt.LatencyMS
			}
		}
	}
	if chosen != nil {
		return *chosen, true
	}
	return protocol.NetworkSelection{Kind: "direct"}, true
}

func (sc *ShareController) applyCustomNode(address string) {
	trimmed := strings.TrimSpace(address)
	if trimmed == "" {
		return
	}
	sc.mu.Lock()
	sc.model.CustomAddress = trimmed
	sc.model.CustomError = ""
	presets := append([]protocol.NetworkPreset(nil), sc.presets...)
	sc.mu.Unlock()

	go func() {
		candidate := protocol.NetworkSelection{
			Kind: "custom",
			Data: protocol.NetworkSelectionCustomPayload{Relays: []string{trimmed}},
		}
		if _, err := link.NetworkRelayURLs(sc.ctx, candidate); err != nil {
			resolved, resolveErr := link.ResolveNetworkSelection(sc.ctx, candidate, presets)
			if resolveErr != nil {
				sc.mu.Lock()
				sc.model.CustomError = resolveErr.Error()
				sc.mu.Unlock()
				sc.invalidate()
				return
			}
			candidate = resolved
		}
		sc.applyNetworkSelection(candidate)
	}()
}

func (sc *ShareController) applyNetworkSelection(selection protocol.NetworkSelection) {
	if sc.controller == nil {
		return
	}
	sc.mu.Lock()
	sc.model.NodeSwitching = true
	sc.model.StateKind = "preparing"
	sc.model.Code = ""
	sc.mu.Unlock()
	sc.stopShareSession()
	sc.invalidate()

	settings, ok := sc.readNetworkSettings(sc.ctx)
	if ok {
		sc.mu.Lock()
		sc.revision = settings.Revision
		sc.mu.Unlock()
	}

	sc.mu.Lock()
	rev := sc.revision
	sc.mu.Unlock()

	req := sc.controller.Prepare(protocol.Command{
		Kind: "save_network_settings",
		Data: protocol.CommandSaveNetworkSettingsPayload{
			ExpectedRevision: rev,
			Selection:        selection,
		},
	})
	output, err := sc.controller.Settle(sc.ctx, req)
	sc.mu.Lock()
	sc.model.NodeSwitching = false
	if err == nil {
		if updated, ok := decodeValue[protocol.NetworkSettings](output.Data); ok {
			sc.revision = updated.Revision
		}
	} else if selection.Kind == "custom" {
		sc.model.CustomError = err.Error()
	}
	sc.mu.Unlock()
	sc.invalidate()
	sc.restartShareSession()
}

func (sc *ShareController) copyCode() {
	sc.mu.Lock()
	code := sc.model.Code
	if code == "" {
		sc.mu.Unlock()
		return
	}
	sc.model.Copied = true
	if sc.copyTimer != nil {
		sc.copyTimer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(2*time.Second, func() {
		sc.mu.Lock()
		if sc.copyTimer != timer {
			sc.mu.Unlock()
			return
		}
		sc.copyTimer = nil
		sc.model.Copied = false
		sc.mu.Unlock()
		sc.invalidate()
	})
	sc.copyTimer = timer
	copyFn := sc.copyClipboard
	sc.mu.Unlock()
	if copyFn != nil {
		copyFn(code)
	}
	sc.invalidate()
}

func (sc *ShareController) stopShareSession() {
	sc.mu.Lock()
	if sc.copyTimer != nil {
		sc.copyTimer.Stop()
		sc.copyTimer = nil
		sc.model.Copied = false
	}
	sc.shareGen++
	cancel := sc.shareCancel
	sc.shareCancel = nil
	sc.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (sc *ShareController) restartShareSession() {
	sc.stopShareSession()
	if sc.endpoint == nil {
		return
	}
	sc.mu.Lock()
	sc.shareGen++
	gen := sc.shareGen
	shareCtx, cancel := context.WithCancel(sc.ctx)
	sc.shareCancel = cancel
	sc.model.StateKind = "preparing"
	sc.model.Code = ""
	sc.model.Copied = false
	sc.model.RemainingSeconds = 0
	sc.mu.Unlock()
	sc.invalidate()

	go sc.driveShareSession(shareCtx, gen)
}

func (sc *ShareController) driveShareSession(ctx context.Context, gen uint64) {
	session, err := sc.endpoint.ShareForRole(ctx, sc.pairingOrigin, link.PairingHost)
	if err != nil {
		sc.mu.Lock()
		if sc.shareGen == gen {
			sc.model.StateKind = "failed"
		}
		sc.mu.Unlock()
		sc.invalidate()
		return
	}
	defer session.Close()

	// Ticker updates RemainingSeconds live while a PIN is ready.
	var expiresAtMS uint64
	var stateMu sync.Mutex
	tickerDone := make(chan struct{})
	defer close(tickerDone)
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tickerDone:
				return
			case <-ticker.C:
				stateMu.Lock()
				exp := expiresAtMS
				stateMu.Unlock()
				if exp == 0 {
					continue
				}
				rem := int((int64(exp) - time.Now().UnixMilli() + 999) / 1000)
				if rem < 0 {
					rem = 0
				}
				sc.mu.Lock()
				if sc.shareGen == gen && sc.model.StateKind == "ready" {
					sc.model.RemainingSeconds = rem
				}
				sc.mu.Unlock()
				sc.invalidate()
			}
		}
	}()

	for {
		state, nextErr := session.Next(ctx)
		if ctx.Err() != nil {
			return
		}
		if nextErr != nil {
			if !errors.Is(nextErr, io.EOF) {
				sc.mu.Lock()
				if sc.shareGen == gen {
					sc.model.StateKind = "failed"
				}
				sc.mu.Unlock()
				sc.invalidate()
			}
			return
		}

		stateMu.Lock()
		expiresAtMS = state.ExpiresAtMS
		stateMu.Unlock()

		rem := 0
		total := 60
		if state.ExpiresAtMS > 0 {
			rem = int((int64(state.ExpiresAtMS) - time.Now().UnixMilli() + 999) / 1000)
			if rem < 0 {
				rem = 0
			}
			if rem > total {
				total = rem
			}
		}

		sc.mu.Lock()
		if sc.shareGen != gen {
			sc.mu.Unlock()
			return
		}
		sc.model.StateKind = state.Kind
		if state.Kind == "ready" {
			sc.model.Code = state.Code
			sc.model.RemainingSeconds = rem
			sc.model.TotalSeconds = total
			sc.model.Copied = false
		} else if state.Kind != "paired" {
			sc.model.Code = ""
			sc.model.RemainingSeconds = 0
		}
		sc.mu.Unlock()
		sc.invalidate()

		if state.Kind == "paired" {
			if sc.onPaired != nil {
				sc.onPaired()
			}
			// Show paired confirmation briefly, then auto-refresh with a new pairing code.
			timer := time.NewTimer(2500 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			sc.mu.Lock()
			sameGen := sc.shareGen == gen
			win := sc.win
			sc.mu.Unlock()
			if sameGen && win != nil && !win.IsDestroyed() && win.IsVisible() {
				sc.mu.Lock()
				stillGen := sc.shareGen == gen
				sc.mu.Unlock()
				if stillGen {
					sc.restartShareSession()
				}
			}
			return
		}
	}
}

func (sc *ShareController) readNetworkSettings(ctx context.Context) (protocol.NetworkSettings, bool) {
	out, err := sc.controller.Do(ctx, protocol.Command{Kind: "read_network_settings"})
	if err != nil || out.Kind != "network_settings" {
		return protocol.NetworkSettings{}, false
	}
	return decodeValue[protocol.NetworkSettings](out.Data)
}

func (sc *ShareController) listPresets(ctx context.Context, refresh bool) (protocol.NetworkListing, bool) {
	out, err := sc.controller.Do(ctx, protocol.Command{
		Kind: "list_network_presets",
		Data: protocol.CommandListNetworkPresetsPayload{Refresh: refresh},
	})
	if err != nil || out.Kind != "network_presets" {
		return protocol.NetworkListing{}, false
	}
	return decodeValue[protocol.NetworkListing](out.Data)
}

func (sc *ShareController) probeSelection(ctx context.Context, sel protocol.NetworkSelection) *uint64 {
	out, err := sc.controller.Do(ctx, protocol.Command{
		Kind: "probe_network",
		Data: protocol.CommandProbeNetworkPayload{Selection: sel},
	})
	if err != nil || out.Kind != "network_latency" {
		return nil
	}
	latency, ok := decodeValue[protocol.NetworkLatency](out.Data)
	if !ok {
		return nil
	}
	return latency.Millis
}

func decodeValue[T any](raw any) (T, bool) {
	switch typed := raw.(type) {
	case T:
		return typed, true
	case *T:
		if typed != nil {
			return *typed, true
		}
	}
	var zero T
	encoded, err := json.Marshal(raw)
	if err != nil {
		return zero, false
	}
	if err := json.Unmarshal(encoded, &zero); err != nil {
		return zero, false
	}
	return zero, true
}
