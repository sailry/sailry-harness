//go:build mygo1

package onboarding

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestGuideDismissAndReopen(t *testing.T) {
	var g Guide
	mounted := 0
	w := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, &g, "Sailry", nil, false, func() {
			mounted++
			ui.OnCleanup(func() { mounted-- })
			ui.Text("Provider fixture")
		})
	}, 640, 600, "en")
	t.Cleanup(w.Close)
	if g.Seen || mounted != 0 {
		t.Fatal("closed guide counted as dismissed")
	}
	for _, escape := range []bool{true, false} {
		g.SetOpen(true)
		w.Frame()
		w.Advance(time.Second)
		closeButton, ok := w.AccessByRole(ui.RoleButton, "Close")
		if !ok || mounted != 1 || !w.HasText("Provider fixture") {
			t.Fatalf("guide not mounted: %+v", w.AccessAll())
		}
		if escape {
			w.Key(0, ui.KeyEscape)
		} else {
			w.ClickAt(closeButton.Bounds.Center())
		}
		w.Frame()
		w.Advance(time.Second)
		if g.Open || !g.Seen || mounted != 0 {
			t.Fatalf("escape=%v: open=%v seen=%v pickers=%d", escape, g.Open, g.Seen, mounted)
		}
	}
}
