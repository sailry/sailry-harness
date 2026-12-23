package desktop

import (
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestEditorSelectionPaint(t *testing.T) {
	for _, n := range []model.Node{
		{ID: "card", Kind: "text", Name: "Note", Text: "Body"},
		{ID: "annotation", Kind: "text", Name: "First", Text: "First\nSecond"},
		{ID: "frame", Kind: "frame", Name: "Group", Text: "Body"},
	} {
		t.Run(n.ID, func(t *testing.T) {
			for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
				selected, hover := ui.NewSignal(false), ui.NewSignal(false)
				v := uitest.New(func(c *ui.Context) {
					theme.Apply(c, "", mode)
					ui.Box().Style(st.Size(st.Fill), st.Background(func() st.Color { return theme.Of(c).Background })).Children(func() {
						ui.Dynamic(func() {
							editorCard(c, theme.Of(c), n, ui.Rect{X: 10, Y: 10, W: 180, H: 120}, selected.Get(), func(string) bool { return hover.Get() }, nil, false)
						})
					})
				}, 200, 140, 1, "en", uitest.Quiet)
				t.Cleanup(v.Close)
				defer uitest.CheckSignals(t, v)
				v.Frame()
				body, ok := v.Find(n.Text)
				if !ok {
					t.Fatalf("missing body: %q", v.Texts())
				}
				for _, over := range []bool{false, true} {
					hover.Set(over)
					selected.Set(false)
					v.Frame()
					fill := v.Image().RGBAAt(100, 110)
					selected.Set(true)
					v.Frame()
					if got, ok := v.Find(n.Text); !ok || got != body {
						t.Errorf("mode %v hover %t: body moved from %v to %v", mode, over, body, got)
					}
					img := v.Image()
					inside := img.RGBAAt(100, 110)
					if inside == fill {
						t.Errorf("mode %v hover %t: selection did not tint the fill", mode, over)
					}
					// The second pixel from the left must still be interior, not a wider stroke.
					if img.RGBAAt(11, 110) != inside {
						t.Errorf("mode %v hover %t: selection widened the border", mode, over)
					}
				}
			}
		})
	}
}
