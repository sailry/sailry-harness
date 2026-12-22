package composer

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestMeterSharesMetricsAndFollowsHostProjection(t *testing.T) {
	var state State
	sample := func() *conversation.ContextStats {
		return &conversation.ContextStats{Limit: 1000, Tokens: new(uint64(100))}
	}
	state.SetContextMeter(sample())
	reads := 0
	metrics := func(value string) func(*ui.Context) conversation.MetricSet {
		return func(*ui.Context) conversation.MetricSet {
			reads++
			return conversation.MetricSet{Groups: [][]conversation.Metric{{{ID: "metric", Label: "Account", Value: value, Panel: func(*ui.Context) {}}}}}
		}
	}
	state.Metrics = metrics("old reading")
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		i18n.Bind(c, nil)
		ui.Column().Style(style.Size(style.Fill), style.Justify(style.End), style.Align(style.End), style.Padding(20)).Children(func() {
			state.mountMeter(c, false, false, func() bool { return true })
		})
	}, 480, 680, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	label := i18n.In("en", "meter_title") + " · " + i18n.In("en", "meter_state_plenty")
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if reads != 1 || !tt.HasText("old reading") {
		t.Fatalf("initial metrics reads=%d texts=%v", reads, tt.Texts())
	}
	before := len(tt.Remakes())
	for range 4 {
		state.SetContextMeter(sample())
		state.Refresh(ActivityPart)
		tt.Frame()
	}
	if reads != 1 {
		t.Errorf("identical feed updates caused %d metrics reads", reads)
	}
	state.Metrics = metrics("old reading")
	state.Refresh(LocationPart)
	tt.Frame()
	for _, rec := range tt.Remakes()[before:] {
		if rec.Remade() {
			t.Errorf("equivalent stats remade %d nodes at %s", rec.Made, rec.At)
		}
	}
	prev := reads
	state.Metrics = metrics("new reading")
	state.Refresh(LocationPart)
	tt.Frame()
	if reads != prev+1 || !tt.HasText("new reading") || tt.HasText("old reading") {
		t.Fatalf("metric update read %d times: %v", reads-prev, tt.Texts())
	}
	state.Meter.ClosePopover()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if state.Meter.Open || tt.HasText("new reading") {
		t.Error("programmatic dismissal left the popup visible")
	}
	state.SetContextMeter(nil)
	state.Refresh(ActivityPart)
	tt.Frame()
	if _, ok := tt.AccessNamed(label); ok {
		t.Error("draft retained meter")
	}
}
