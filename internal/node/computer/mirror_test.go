package computer

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"testing"
)

func TestMirrorListCaptureAndActions(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	b64 := base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	var seen [][]string
	m := &Mirror{
		run: func(_ context.Context, _ Invocation, args []string, _ int64) ([]byte, bool, error) {
			seen = append(seen, slices.Clone(args))
			switch args[0] {
			case "list-windows":
				b, err := json.Marshal(map[string]any{
					"ok": true,
					"data": []map[string]any{
						{"id": "w-min", "app_name": "Notes", "title": "Minimized", "bounds": map[string]float64{"x": 0, "y": 0, "width": 400, "height": 300}, "minimized": true},
						{"id": "w-zero", "app_name": "Ghost", "title": "Zero", "bounds": map[string]float64{"x": 0, "y": 0, "width": 0, "height": 0}},
						{"id": "w-main", "app_name": "Safari", "title": "Docs", "bounds": map[string]float64{"x": 100, "y": 50, "width": 800, "height": 600}, "is_focused": true},
					},
				})
				return b, err == nil, err
			case "screenshot":
				b, err := json.Marshal(map[string]any{
					"ok": true,
					"data": map[string]any{
						"data":         b64,
						"format":       "png",
						"width":        4,
						"height":       2,
						"scale_factor": 2.0,
					},
				})
				return b, err == nil, err
			default:
				return []byte(`{"ok":true,"data":{}}`), true, nil
			}
		},
	}

	windows, err := m.ListWindows(t.Context(), Invocation{})
	if err != nil {
		t.Fatalf("ListWindows: %v", err)
	}
	if len(windows) != 2 || windows[0].ID != "w-main" || windows[1].ID != "w-min" {
		t.Fatalf("unexpected sorted windows: %+v", windows)
	}

	frame, err := m.CaptureWindow(t.Context(), Invocation{}, "w-main", "Safari")
	if err != nil {
		t.Fatalf("CaptureWindow: %v", err)
	}
	if frame.Width != 4 || frame.Height != 2 || frame.Image == nil {
		t.Fatalf("unexpected frame: %+v", frame)
	}

	if err := m.ClickWindow(t.Context(), Invocation{}, windows[0], 0.5, 0.25); err != nil {
		t.Fatalf("ClickWindow: %v", err)
	}
	if err := m.ScrollWindow(t.Context(), Invocation{}, windows[0], "down", 5); err != nil {
		t.Fatalf("ScrollWindow: %v", err)
	}
	if err := m.FocusWindow(t.Context(), Invocation{}, "w-main", "Safari"); err != nil {
		t.Fatalf("FocusWindow: %v", err)
	}

	want := [][]string{
		{"list-windows"},
		{"screenshot", "--window-id=w-main"},
		{"mouse-click", "--headed", "--xy=500,200"},
		{"mouse-wheel", "--headed", "--x=500", "--y=350", "--dy=-5"},
		{"focus-window", "--headed", "--window-id=w-main"},
	}
	if len(seen) != len(want) {
		t.Fatalf("commands = %v, want %v", seen, want)
	}
	for i := range want {
		if !slices.Equal(seen[i], want[i]) {
			t.Fatalf("command[%d] = %v, want %v", i, seen[i], want[i])
		}
	}
}

func TestMirrorActivitySubscription(t *testing.T) {
	var m Mirror
	notified := 0
	unsub := m.Subscribe(func() { notified++ })
	defer unsub()

	m.RecordActivity(Activity{SessionID: "s1", Tool: "desktop_click", App: "Safari", WindowID: "w1", Active: true, Mutating: true})
	if notified != 1 {
		t.Fatalf("notified = %d, want 1", notified)
	}
	m.RecordActivity(Activity{SessionID: "s1", Tool: "desktop_click", Active: false})
	act := m.CurrentActivity()
	if act.App != "Safari" || act.WindowID != "w1" || act.Active {
		t.Fatalf("expected app/window preserved across same session completion: %+v", act)
	}
}

func TestMirrorOverlappingActivityAndScrollBounds(t *testing.T) {
	var m Mirror
	tok1 := m.BeginActivity(Activity{SessionID: "s1", Tool: "desktop_snapshot", App: "Safari", WindowID: "w1"})
	tok2 := m.BeginActivity(Activity{SessionID: "s1", Tool: "desktop_list_windows", App: "Safari", WindowID: "w1"})
	m.EndActivity(tok1, "Safari", "w1")
	if !m.CurrentActivity().Active {
		t.Fatal("expected Active=true while a second overlapping call is still in flight")
	}
	m.EndActivity(tok2, "Safari", "w1")
	if m.CurrentActivity().Active {
		t.Fatal("expected Active=false once all overlapping calls finish")
	}
	if err := m.ScrollWindow(t.Context(), Invocation{}, WindowInfo{
		ID: "w1", Bounds: WindowBounds{X: math.NaN(), Y: 0, Width: 100, Height: 100},
	}, "down", 3); err == nil {
		t.Fatal("expected ScrollWindow to reject NaN window bounds")
	}
}
