//go:build mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestSplitButtonIndependentActions(t *testing.T) {
	clicked := false
	var button ui.Element
	tt := uitest.Fast(func(c *ui.Context) {
		button = SplitButton(c, "commit", "Commit", "More", SplitProps{Disabled: true, Fill: true}, func(m *Menu) {
			m.Item("Amend")
		}).OnClick(func() { clicked = true })
	}, 300, 180, "en")
	t.Cleanup(tt.Close)
	main, ok := tt.AccessByRole(ui.RoleButton, "Commit")
	more, found := tt.Find("More")
	// The one-DIP border clips the accessible target, not its layout box.
	if !ok || !found || button.LayoutBounds().H != 32 || main.Bounds != (ui.Rect{X: 1, Y: 1, W: 269, H: 30}) || more != (ui.Rect{X: 271, W: 28, H: 32}) {
		t.Fatalf("main %v, more %v", main.Bounds, more)
	}
	tt.ClickAt(main.Bounds.Center())
	tt.Frame()
	tt.ClickAt(more.Center())
	tt.Frame()
	if clicked || !tt.HasText("Amend") {
		t.Fatalf("disabled main clicked=%t, menu %v", clicked, tt.Texts())
	}
}
