//go:build mygo1

package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestRailTooltipOpensToTheRight(t *testing.T) {
	a := New(preview.Load())
	tt := uitest.New(a.View, 1280, 820, 1, "en", ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true},
	})
	t.Cleanup(tt.Close)
	tt.Frame()

	label := i18n.In("en", "projects")
	btn, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatalf("missing rail button %q", label)
	}
	tt.MoveTo(ui.Point{X: btn.Bounds.X + btn.Bounds.W/2, Y: btn.Bounds.Y + btn.Bounds.H/2})
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	var tip ui.AccessInfo
	found := false
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleTooltip && info.Bounds.W > 0 {
			tip = info
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected rail tooltip to appear after hover; texts=%v", tt.Texts())
	}
	if tip.Bounds.X < btn.Bounds.X+btn.Bounds.W {
		t.Fatalf("rail tooltip appeared at X=%.1f (btn right=%.1f), want to the right of rail button: tip=%+v btn=%+v",
			tip.Bounds.X, btn.Bounds.X+btn.Bounds.W, tip.Bounds, btn.Bounds)
	}
}
