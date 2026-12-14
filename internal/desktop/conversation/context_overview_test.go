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

func TestContextMeterDisclosure(t *testing.T) {
	open := false
	d := &conversation.ContextStats{Tokens: amount(159_800), Limit: 400_000, Threshold: 300_000}
	d.Steps = []conversation.ContextStep{{Tokens: d.Tokens, Parts: []conversation.ContextPart{
		{Key: "meter_system", Tokens: amount(70_000), Chart: 1},
		{Key: "meter_user", Tokens: amount(89_800), Chart: 2},
	}}}
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column(c).Fill().Children(func() { conversation.ContextMeterDisclosure(c, d, &open) })
	}, 320, 200, 1, "zh-CN", uitest.Quiet)
	title := i18n.In("zh-CN", "chat_assets_usage")
	left := i18n.In("zh-CN", "meter_left", "count", "240.2k")
	part := i18n.In("zh-CN", "meter_system")
	for _, width := range []int{320, 240} {
		tt.SetSize(width, 200)
		for _, expanded := range []bool{false, true} {
			meter, ok := tt.AccessByRole(ui.RoleDisclosure, title)
			if !ok || meter.Expanded != expanded || tt.HasText(left) != expanded || tt.HasText(part) != expanded {
				t.Fatalf("expanded=%v: meter=%+v texts=%q", expanded, meter, tt.Texts())
			}
			labels := []string{"159.8k / 400k", "40%"}
			if expanded {
				labels = append(labels, left, "≈ 70k", "≈ 89.8k")
			}
			for _, label := range labels {
				if b, ok := tt.Find(label); !ok || b.X < 0 || b.X+b.W > float32(width)+0.5 {
					t.Fatalf("width %d: missing or clipped %q at %+v, texts %q", width, label, b, tt.Texts())
				}
			}
			// The full 5-DIP bar belongs to the disclosure. Category colors
			// appear only in the details, leaving the used portion solid.
			y := int(meter.Bounds.Y+meter.Bounds.H) - 3
			img := tt.Image()
			used := img.RGBAAt(width/10, y)
			if used != img.RGBAAt(width*3/10, y) || used == img.RGBAAt(width/2, y) ||
				used != img.RGBAAt(width/10, y-2) || used == img.RGBAAt(width/10, y-3) {
				t.Fatalf("unexpected track at y=%d width=%d", y, width)
			}
			tt.ClickAt(float32(width/2), float32(y))
			tt.Frame()
		}
	}
}

func TestContextMeterDisclosureAvailability(t *testing.T) {
	open := true
	d := &conversation.ContextStats{Tokens: amount(1500), Limit: 1000}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column(c).Fill().Children(func() { conversation.ContextMeterDisclosure(c, d, &open) })
	}, 240, 200, "en")
	title := i18n.In("en", "chat_assets_usage")
	check := func(disclose bool, label string) {
		t.Helper()
		tt.Frame()
		_, ok := tt.AccessByRole(ui.RoleDisclosure, title)
		if ok != disclose || !tt.HasText(label) {
			t.Fatalf("disclose=%v label=%q: texts=%q", disclose, label, tt.Texts())
		}
	}
	check(true, i18n.In("en", "meter_left", "count", "0"))
	d.Estimated, d.Tokens = true, amount(200)
	check(true, i18n.In("en", "meter_left", "count", "≈ 800"))
	d.Limit = 0
	check(false, "≈ 200")
	d.Steps = []conversation.ContextStep{{Tokens: d.Tokens, Estimated: true, Parts: []conversation.ContextPart{{Key: "meter_user", Tokens: amount(150)}}}}
	check(true, "≈ 150")
	if tt.HasText(i18n.In("en", "meter_tokens")) {
		t.Fatal("unknown limit retained a remaining balance")
	}
	d.Tokens = nil
	check(false, i18n.In("en", "meter_state_unknown"))
}
