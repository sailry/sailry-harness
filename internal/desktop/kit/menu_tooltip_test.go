package kit

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// A Tooltip describes its anchor and shows, on its side, once the pointer
// rests on it.
func TestTooltipShowsAndDescribes(t *testing.T) {
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Size(s.Fill), s.Padding(80)).Children(func() {
			b := ui.ButtonBase().Label("Share").Style(s.Size(40, 24))
			Tooltip(c, b, "Share the session", TooltipProps{Placement: Bottom, Hotkey: "⌘S"})
		})
	}, 400, 300, "")
	t.Cleanup(tt.Close)
	b, ok := tt.AccessNamed("Share")
	if !ok || b.Description != "Share the session" {
		t.Fatalf("anchor %+v", b)
	}
	tt.MoveTo(b.Bounds.Center())
	tt.Advance(time.Second)
	r, ok := tt.Find("Share the session")
	if !ok || r.Y < b.Bounds.Y+b.Bounds.H || !tt.HasText("⌘S") {
		t.Errorf("tip %v below %v, shows %v", r, b.Bounds, ok)
	}
}

func TestChartTooltipDescribesFigures(t *testing.T) {
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(s.Size(s.Fill), s.Padding(160, 80, 20, 80)).Children(func() {
			ui.Dynamic(func() {
				anchor := ui.Button("Chart")
				ChartTooltip(c, anchor, ChartTip{
					Heading: "Tuesday", Title: "Activity",
					Rows:   []ChartTipRow{{Label: "Sent", Value: "12", Swatch: theme.Of(c).Success}},
					Footer: &ChartTipRow{Label: "Total", Value: "18"},
				})
			})
		})
	}, 400, 300, "")
	t.Cleanup(tt.Close)
	b, ok := tt.AccessByRole(ui.RoleButton, "Chart")
	if !ok || b.Description != "Tuesday\nActivity\nSent 12\nTotal 18" {
		t.Fatalf("chart description: %+v", b)
	}
	tt.MoveTo(b.Bounds.Center())
	tt.Advance(time.Second)
	if !tt.HasText("Activity") || !tt.HasText("Sent") || !tt.HasText("18") {
		t.Fatalf("missing figures: %q", tt.Texts())
	}
}
