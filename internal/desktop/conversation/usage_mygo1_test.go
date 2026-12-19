//go:build mygo1

package conversation

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestUsageBarPinsAndDismisses(t *testing.T) {
	open := false
	groups := [][]Metric{{{ID: "tokens", Label: "Tokens", Value: "48.2k", Rows: []Row{{Label: "This session", Value: "41.0k"}}}}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill), style.Justify(style.End), style.Align(style.End), style.Padding(40)).Children(func() {
			UsageBar(c, nil, groups, true, &open)
		})
	}, 600, 400, "en")
	t.Cleanup(tt.Close)
	button := i18n.In("en", "composer_statistics")
	b, ok := tt.Find("48.2k")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.MoveTo(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	tt.Advance(time.Second)
	meterSettle(tt)
	if open || !tt.HasText("41.0k") {
		t.Fatalf("hover: pinned=%v, texts=%q", open, tt.Texts())
	}
	for _, escape := range []bool{true, false} {
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
		tt.MoveTo(ui.Point{})
		meterSettle(tt)
		if !open || !tt.HasText("41.0k") {
			t.Fatalf("click: pinned=%v, texts=%q", open, tt.Texts())
		}
		if escape {
			tt.Key(0, ui.KeyEscape)
		} else {
			tt.ClickAt(ui.Point{X: 5, Y: 5})
		}
		meterSettle(tt)
		if open || tt.HasText("41.0k") {
			t.Fatalf("dismiss: pinned=%v, texts=%q", open, tt.Texts())
		}
	}
}
