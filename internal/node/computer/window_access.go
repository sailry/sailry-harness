package computer

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// A window ID is a short-lived scheduling hint, never an authorization or
// evidence that an interaction can be delivered without shared input.
type windowInventory struct {
	ids   map[string]bool
	until time.Time
}

func validWindowID(id string) bool {
	if len(id) < 3 || len(id) > 12 || !strings.HasPrefix(id, "w-") || id[2] == '0' {
		return false
	}
	_, err := strconv.ParseUint(id[2:], 10, 32)
	return err == nil
}

// RecordWindows replaces this turn's inventory from a successful native
// list-windows response. Never use the model's arguments or mirror state.
func (task *ScreenTask) RecordWindows(data json.RawMessage) {
	var windows []struct {
		ID string `json:"id"`
	}
	var next windowInventory
	if len(data) <= 1<<20 && json.Unmarshal(data, &windows) == nil && len(windows) > 0 && len(windows) <= 1024 {
		next.ids = make(map[string]bool, len(windows))
		for _, w := range windows {
			if validWindowID(w.ID) || (runtime.GOOS != "darwin" && w.ID != "" && len(w.ID) <= 512) {
				_, duplicate := next.ids[w.ID]
				next.ids[w.ID] = !duplicate
			}
		}
		next.until = time.Now().Add(30 * time.Second)
	}
	task.screen.mu.Lock()
	if !task.closed {
		task.windows = next
	}
	task.screen.mu.Unlock()
}

var ErrWindowClick = errors.New("use a fresh desktop_list_windows ID and window_xy as x,y relative to that window")

func (task *ScreenTask) listed(id string) bool {
	task.screen.mu.Lock()
	defer task.screen.mu.Unlock()
	return !task.closed && task.windows.ids[id] && time.Now().Before(task.windows.until)
}

// Expose only the helper's window-relative route. Physical coordinates
// must never become a fallback for an unavailable background action.
func windowClick(args map[string]any) (string, bool) {
	id, _ := args["window_id"].(string)
	point, _ := args["window_xy"].(string)
	x, y, ok := strings.Cut(point, ",")
	if id == "" || !ok {
		return "", false
	}
	for _, value := range []string{x, y} {
		n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil || math.IsNaN(n) || n < 0 || n > math.MaxInt32 {
			return "", false
		}
	}
	for key := range args {
		switch key {
		case "window_id", "window_xy", "button", "count", "modifiers":
		default:
			return "", false
		}
	}
	return id, true
}

// AcquireOperation covers exactly one tracked transport call. A scoped
// click is a writer for its window. The helper retains its OS input lease.
func (task *ScreenTask) AcquireOperation(ctx context.Context, name string, args map[string]any, canObserve bool, notify func(string) func()) (func(), error) {
	var access screenAccess
	if name == "desktop_mouse_click" {
		id, ok := windowClick(args)
		if !ok || !task.listed(id) {
			return nil, ErrWindowClick
		}
		// Only the plain macOS route has been verified for independent
		// window scheduling. Other platforms and modifiers remain exclusive.
		if runtime.GOOS == "darwin" && args["modifiers"] == nil {
			access.window = id
		}
		release, err := task.acquire(ctx, access, notify)
		if err == nil && !task.listed(id) {
			release()
			return nil, ErrWindowClick
		}
		return release, err
	}
	if runtime.GOOS == "darwin" && canObserve {
		if id := observationWindow(name, args); id != "" {
			access = screenAccess{window: id, read: true}
		}
	}
	return task.acquire(ctx, access, notify)
}

// Fail closed on alternate targets, file output, focus-dependent surfaces,
// refs, new options, or malformed values. MCP permissions are independent.
func observationWindow(name string, args map[string]any) string {
	id, _ := args["window_id"].(string)
	if !validWindowID(id) {
		return ""
	}
	switch name {
	case "desktop_screenshot":
		if len(args) == 1 {
			return id
		}
		return ""
	case "desktop_snapshot", "desktop_find":
	default:
		return ""
	}
	for k, v := range args {
		var ok bool
		switch k {
		case "window_id":
			continue
		case "surface":
			ok = v == "window"
		case "timeout_ms", "max_depth", "limit", "nth":
			n, number := v.(float64)
			option := k == "timeout_ms" || k == "max_depth" && name == "desktop_snapshot" ||
				(k == "limit" || k == "nth") && name == "desktop_find"
			ok = option && number && n >= 0 && n <= math.MaxInt32 && n == math.Trunc(n)
		case "compact", "interactive_only", "include_bounds", "skeleton":
			_, ok = v.(bool)
			ok = ok && name == "desktop_snapshot"
		case "exact", "first", "last", "count":
			_, ok = v.(bool)
			ok = ok && name == "desktop_find"
		case "role", "name", "text", "value", "description", "native_id":
			_, ok = v.(string)
			ok = ok && name == "desktop_find"
		}
		if !ok {
			return ""
		}
	}
	return id
}
