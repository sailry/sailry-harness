//go:build mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestAlertToneAndAction(t *testing.T) {
	for _, tone := range []Tone{Info, Positive, Caution, Negative} {
		clicked := 0
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Dark)
			Alert(c, "status", tone, "Refresh required", func() {
				ui.Button("Refresh").OnClick(func() { clicked++ })
			}).Label("Status")
		}, 420, 140, "")
		if _, ok := tt.AccessByRole(ui.RoleStatus, "Status"); !ok || !tt.HasText("Refresh required") {
			t.Errorf("tone %d: missing status or label", tone)
		}
		if err := tt.Click("Refresh"); err != nil || clicked != 1 {
			t.Errorf("tone %d: action ran %d times: %v", tone, clicked, err)
		}
		tt.Close()
	}
}
