//go:build mygo1

package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestNativePanelFoldsAtItsDraggedWidth(t *testing.T) {
	const route Page = "example.com/review"
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Review", Icon: icons.FileText},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{Render: func(*ui.Context) {}, Slots: func() WorkspaceSlots {
				return WorkspaceSlots{PanelScope: func() string { return "review" }, WideDetails: true, MinDetailsWidth: 320}
			}}
		},
	})
	a.BindWindow(t.Context())
	a.Navigate(route)
	tt := uitest.New(a.View, 1500, 720, .5, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.Frame()
	a.pluginWorkspacePrefs().Width = 360
	var width float32
	a.OpenModulePanelTab(panel.Tab{Kind: "review", ID: "one"}, panel.ModuleTab{
		Title: "Inspector", Icon: icons.FileText, OwnsInset: true,
		Render: func(c *ui.Context) {
			body := ui.Row().Style(style.Width(style.Fill))
			size := body.Size()
			ui.Effect(func() { width = size.Get().Width })
			body.Children(func() { ui.Text("Body") })
		},
	})
	a.Notify()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	body, ok := tt.Find("Body")
	label, found := tt.Find("Inspector")
	if !ok || !found || width < 350 || width > 360 {
		t.Fatalf("open body=%v label=%v width=%v texts=%v", body, label, width, tt.Texts())
	}
	initial := width
	a.togglePanel()
	a.Notify()
	tt.Frame()
	for _, step := range []time.Duration{0, 16, 24} {
		// Advance ends with a 16 ms frame. Sample at 0, 16 and 40 ms.
		if step > 0 {
			tt.Advance((step - 16) * time.Millisecond)
		}
		next, ok := tt.Find("Body")
		title, found := tt.Find("Inspector")
		if !ok || !found || width != initial || next.X < body.X || (step > 0 && next.X == body.X) || title.X < label.X {
			t.Fatalf("content must slide with its tab without resizing: body %v -> %v, title %v -> %v, width %v -> %v", body, next, label, title, initial, width)
		}
		body, label = next, title
	}
	tt.Advance(time.Second)
	if tt.HasText("Body") || tt.HasText("Inspector") {
		t.Fatal("panel still visible after the fold")
	}
}
