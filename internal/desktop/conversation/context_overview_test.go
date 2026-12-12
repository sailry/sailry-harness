package conversation_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestContextOverview(t *testing.T) {
	d := meterStats()
	d.Limit = 100_000
	last := &d.Steps[len(d.Steps)-1]
	last.Parts = append(last.Parts,
		conversation.ContextPart{Key: "meter_user", Tokens: amount(13_000), Chart: 3},
		conversation.ContextPart{Key: "meter_tools", Tokens: amount(4_000), Chart: 1},
		conversation.ContextPart{Key: "meter_injected", Tokens: amount(0)},
		conversation.ContextPart{Key: "meter_results"},
	)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column(c).Fill().Children(func() { conversation.ContextOverview(c, d) })
	}, 240, 220, "zh-CN")
	for _, width := range []int{240, 360} {
		tt.SetSize(width, 220)
		for _, label := range []string{i18n.In("zh-CN", "chat_assets_usage"), "47.2k / 100k", "47%", "≈ 6k", "≈ 13k", "≈ 4k"} {
			if b, ok := tt.Find(label); !ok || b.X < 0 || b.X+b.W > float32(width)+0.5 {
				t.Fatalf("width %d, missing or clipped %q at %+v, texts %q", width, label, b, tt.Texts())
			}
		}
		a, _ := tt.Find("≈ 6k")
		b, _ := tt.Find("≈ 13k")
		c, _ := tt.Find("≈ 4k")
		if a.Y != b.Y || b.X < a.X+a.W || c.Y <= a.Y || c.X+c.W != a.X+a.W {
			t.Fatalf("misaligned legend: %v %v %v", a, b, c)
		}
		if tt.HasText("≈ 11k") || tt.HasText(i18n.In("zh-CN", "meter_injected")) || tt.HasText(i18n.In("zh-CN", "meter_results")) {
			t.Fatalf("aggregate or unknown entries visible: %q", tt.Texts())
		}
	}
	// Changing the model, limit or request invalidates the legend even
	// when a previous step happens to match the new count.
	for _, change := range []func(){
		func() { last.Model = "another-model" },
		func() { last.Limit = 42_000 },
		func() { last.Tokens = nil },
		func() { d.Tokens = d.Steps[0].Tokens },
	} {
		original, step := d.Tokens, *last
		change()
		tt.Frame()
		if tt.HasText(i18n.In("zh-CN", "meter_system")) {
			t.Fatalf("stale breakdown: %q", tt.Texts())
		}
		d.Tokens, *last = original, step
	}
	d.Limit, d.Estimated = 0, true
	tt.Frame()
	if !tt.HasText("≈ 47.2k") || tt.HasText("47%") {
		t.Fatalf("unknown limit: %q", tt.Texts())
	}
	d.Tokens = nil
	tt.Frame()
	if tt.HasText(i18n.In("zh-CN", "chat_assets_usage")) {
		t.Fatal("unmeasured occupancy was shown")
	}
}
