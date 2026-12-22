package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestCommandRetainsPressAcrossSiblingChange(t *testing.T) {
	open, query, sel := ui.NewSignal(true), ui.NewSignal(""), ui.NewSignal(0)
	rows := []CommandItem{{ID: "1", Label: "Session", Group: "Recent"}, {ID: "2", Label: "Draft", Group: "Recent"}}
	version := ui.NewSignal(struct{}{})
	picked := -1
	tt := uitest.Fast(func(c *ui.Context) {
		Command(c, "history", open, query, sel, func() []CommandItem { version.Get(); return rows }, CommandProps{Placeholder: "Search"}, func(i int) { picked = i })
	}, 680, 480, "en")
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	row, ok := tt.AccessByRole(ui.RoleButton, "Session")
	if !ok {
		t.Fatal("missing session")
	}
	point := row.Bounds.Center()
	tt.Press(point, 0)
	tt.Frame()
	rows[1].Label = "Renamed"
	version.Notify()
	tt.Frame()
	if !tt.HasText("Renamed") || tt.HasText("Draft") {
		t.Fatal("stale sibling")
	}
	tt.Release(point)
	tt.Frame()
	if picked != 0 {
		t.Fatalf("sibling change lost press: %d", picked)
	}
	rows[0].Group = "Pinned"
	version.Notify()
	tt.Frame()
	if !tt.HasText("Recent") || !tt.HasText("Pinned") {
		t.Fatal("missing group after moving first item")
	}
}
