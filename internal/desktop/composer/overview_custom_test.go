//go:build !mygo1

package composer

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOverviewCustomBodyShownAndMetadata(t *testing.T) {
	if OverviewCardShown(nil) {
		t.Fatal("nil overview must not show")
	}
	o := &Overview{
		Title:     "Dev Team",
		Icon:      icons.Tasks,
		Badge:     3,
		Attention: true,
		CustomBody: func(c *ui.Context, close func()) {
			ui.Text(c, "Custom contact card")
		},
	}
	if !OverviewCardShown(o) {
		t.Fatal("expected OverviewCardShown to be true when CustomBody is set even without Session")
	}
}

func TestOverviewCardCustomBodyCloseDoesNotPanic(t *testing.T) {
	var state OverviewState
	clicked := 0
	o := &Overview{
		Title: "Dev Team",
		Icon:  icons.Tasks,
		CustomBody: func(c *ui.Context, close func()) {
			ui.Button(c.Key("dismiss-custom"), "Dismiss card").OnClick(func() {
				clicked++
				close()
			})
		},
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		kit.SetPreferences(c, kit.Preferences{})
		OverviewPanel(c, &state, o)
	}, 480, 480, "en")
	tt.Frame()
	if err := tt.Click("Dismiss card"); err != nil {
		t.Fatalf("failed to click button inside OverviewCard CustomBody: %v", err)
	}
	tt.Frame()
	if clicked != 1 {
		t.Fatalf("expected button click count 1, got %d", clicked)
	}
}
