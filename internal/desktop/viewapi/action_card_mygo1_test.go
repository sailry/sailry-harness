//go:build mygo1

package viewapi

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestActionCardMenuAndMedia(t *testing.T) {
	for _, structured := range []bool{false, true} {
		opened, exported, previewed := 0, 0, 0
		card := ActionCard{
			ID: "report", Title: "Report", Open: func() { opened++ },
			Media:   MediaGrid{{Title: "Preview", Open: func() { previewed++ }}},
			Actions: []CardAction{{Label: "Export", Run: func() { exported++ }}},
		}
		if structured {
			card.Status = "Ready"
			card.Chips = ChipStrip{"  Draft  ", " "}
			card.Buttons = []CardButton{{Label: "Locked", Disabled: true, Run: func() { t.Error("disabled action ran") }}}
		}
		tt := uitest.Fast(card.Render, 640, 480, "en")
		t.Cleanup(tt.Close)
		if structured {
			locked, ok := tt.AccessByRole(ui.RoleButton, "Locked")
			if !ok || !locked.Disabled || !tt.HasExactText("Ready") || !tt.HasExactText("Draft") {
				t.Fatalf("structured content: %+v, %q", locked, tt.Texts())
			}
			tt.ClickAt(locked.Bounds.Center())
			tt.Frame()
		}
		for _, label := range []string{"Report", "Preview", "More actions", "Export"} {
			if err := tt.Click(label); err != nil {
				t.Fatalf("structured=%t, click %q: %v, texts %q", structured, label, err, tt.Texts())
			}
		}
		if opened != 1 || exported != 1 || previewed != 1 {
			t.Fatalf("structured=%t, opened=%d exported=%d previewed=%d", structured, opened, exported, previewed)
		}
		if len(tt.OwnedWrites()) != 0 || len(tt.Untracked()) != 0 {
			t.Fatalf("owned writes %v, untracked %v", tt.OwnedWrites(), tt.Untracked())
		}
	}
}
