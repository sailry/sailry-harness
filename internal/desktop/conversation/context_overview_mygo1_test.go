//go:build mygo1

package conversation

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestContextOverview(t *testing.T) {
	d := meterStats()
	d.Limit = 100_000
	last := &d.Steps[len(d.Steps)-1]
	last.Parts = append(last.Parts,
		ContextPart{Key: "meter_user", Tokens: amount(13_000), Chart: 3},
		ContextPart{Key: "meter_tools", Tokens: amount(4_000), Chart: 1},
		ContextPart{Key: "meter_injected", Tokens: amount(0)},
		ContextPart{Key: "meter_results"},
	)
	updates := ui.NewSignal(0)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill)).Children(func() { ui.DynamicOn(updates.Get, func(int) { ContextOverview(c, d) }) })
	}, 240, 220, "zh-CN")
	t.Cleanup(tt.Close)
	for _, width := range []int{240, 360} {
		tt.Resize(float32(width), 220)
		for _, label := range []string{i18n.In("zh-CN", "chat_assets_usage"), "47.2k / 100k", "47%", "≈ 6k", "≈ 13k", "≈ 4k", "≈ 24.2k", i18n.In("zh-CN", "meter_other")} {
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
		updates.Set(updates.Peek() + 1)
		tt.Frame()
		if tt.HasText(i18n.In("zh-CN", "meter_system")) {
			t.Fatalf("stale breakdown: %q", tt.Texts())
		}
		d.Tokens, *last = original, step
	}
	d.Limit, d.Estimated = 0, true
	updates.Set(updates.Peek() + 1)
	tt.Frame()
	if !tt.HasText("≈ 47.2k") || tt.HasText("47%") {
		t.Fatalf("unknown limit: %q", tt.Texts())
	}
	d.Tokens = nil
	updates.Set(updates.Peek() + 1)
	tt.Frame()
	if tt.HasText(i18n.In("zh-CN", "chat_assets_usage")) {
		t.Fatal("unmeasured occupancy was shown")
	}
}

func TestContextMeterDisclosure(t *testing.T) {
	open := false
	d := &ContextStats{Tokens: amount(159_800), Limit: 400_000, Threshold: 300_000}
	d.Steps = []ContextStep{{Tokens: d.Tokens, Parts: []ContextPart{
		{Key: "meter_system", Tokens: amount(70_000), Chart: 1},
		{Key: "meter_user", Tokens: amount(89_800), Chart: 2},
	}}}
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill)).Children(func() { ContextMeterDisclosure(c, d, &open) })
	}, 320, 200, 1, "zh-CN", uitest.Quiet)
	t.Cleanup(tt.Close)
	title := i18n.In("zh-CN", "chat_assets_usage")
	left := i18n.In("zh-CN", "meter_left", "count", "240.2k")
	part := i18n.In("zh-CN", "meter_system")
	for _, width := range []int{320, 240} {
		tt.Resize(float32(width), 200)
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
			// The full 5-DIP bar belongs to the disclosure. Folding the
			// legend must preserve both colors and the unused portion.
			y := int(meter.Bounds.Y+meter.Bounds.H) - 3
			img := tt.Image()
			used := img.RGBAAt(width/10, y)
			second, empty := img.RGBAAt(width*3/10, y), img.RGBAAt(width/2, y)
			if used == second || used == empty || second == empty ||
				used != img.RGBAAt(width/10, y-2) || used == img.RGBAAt(width/10, y-3) {
				t.Fatalf("unexpected track at y=%d width=%d", y, width)
			}
			tt.ClickAt(ui.Point{X: float32(width / 2), Y: float32(y)})
			tt.Frame()
		}
	}
}

func TestContextMeterDisclosureAvailability(t *testing.T) {
	open := true
	d := &ContextStats{Tokens: amount(1500), Limit: 1000}
	updates := ui.NewSignal(0)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill)).Children(func() { ui.DynamicOn(updates.Get, func(int) { ContextMeterDisclosure(c, d, &open) }) })
	}, 240, 200, "en")
	t.Cleanup(tt.Close)
	title := i18n.In("en", "chat_assets_usage")
	check := func(disclose bool, label string) {
		t.Helper()
		updates.Set(updates.Peek() + 1)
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
	d.Steps = []ContextStep{{Tokens: d.Tokens, Estimated: true, Parts: []ContextPart{{Key: "meter_user", Tokens: amount(150)}}}}
	check(true, "≈ 150")
	if tt.HasText(i18n.In("en", "meter_tokens")) {
		t.Fatal("unknown limit retained a remaining balance")
	}
	d.Tokens = nil
	check(false, i18n.In("en", "meter_state_unknown"))
}

func TestContextMeterDisclosureShares(t *testing.T) {
	open := true
	d := &ContextStats{Tokens: amount(50_000), Limit: 100_000}
	d.Steps = []ContextStep{{Tokens: d.Tokens, Parts: []ContextPart{
		{Key: "meter_user", Tokens: amount(10_000), Chart: 3},
		{Key: "meter_results", Tokens: amount(20_000), Chart: 6},
	}}}
	updates := ui.NewSignal(0)
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill)).Children(func() { ui.DynamicOn(updates.Get, func(int) { ContextMeterDisclosure(c, d, &open) }) })
	}, 400, 200, 1, "en", uitest.Quiet)
	t.Cleanup(tt.Close)
	meter, ok := tt.AccessByRole(ui.RoleDisclosure, i18n.In("en", "chat_assets_usage"))
	if !ok {
		t.Fatal("missing context meter")
	}
	y := int(meter.Bounds.Y+meter.Bounds.H) - 3
	img := tt.Image()
	first, second, other, empty := img.RGBAAt(20, y), img.RGBAAt(80, y), img.RGBAAt(160, y), img.RGBAAt(220, y)
	if first == second || other == first || other == second || other == empty || !tt.HasText(i18n.In("en", "meter_other")) {
		t.Fatalf("missing category or remainder: %v %v %v %v", first, second, other, empty)
	}
	// Overestimates must share the same 50% fill and leave no remainder.
	d.Steps[0].Parts[0].Tokens = amount(60_000)
	updates.Set(updates.Peek() + 1)
	tt.Frame()
	img = tt.Image()
	if img.RGBAAt(140, y) != first || img.RGBAAt(160, y) != second || img.RGBAAt(210, y) != empty || tt.HasText(i18n.In("en", "meter_other")) {
		t.Fatal("estimates changed the reported occupancy")
	}
	d.Steps = nil
	updates.Set(updates.Peek() + 1)
	tt.Frame()
	img = tt.Image()
	if img.RGBAAt(20, y) != img.RGBAAt(160, y) || img.RGBAAt(20, y) == empty || tt.HasText(i18n.In("en", "meter_other")) {
		t.Fatal("missing breakdown should show plain occupancy")
	}
}
