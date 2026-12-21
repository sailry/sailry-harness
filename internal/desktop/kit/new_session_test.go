package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestNewSessionButtonBinding(t *testing.T) {
	var clicks int
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(s.Width(240)).Children(func() {
			ui.Dynamic(func() { NewSessionButton(c, "new", "New session").OnClick(func() { clicks++ }) })
		})
	}, 320, 160, "en")
	t.Cleanup(tt.Close)
	button, ok := tt.AccessByRole(ui.RoleButton, "New session")
	if !ok || button.Bounds.W != 240 || !tt.HasText("New session") {
		t.Fatalf("new session button: %+v", button)
	}
	tt.ClickAt(button.Bounds.Center())
	tt.Frame()
	if clicks != 1 {
		t.Fatalf("clicks = %d, want 1", clicks)
	}
}
