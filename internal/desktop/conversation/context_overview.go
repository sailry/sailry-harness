package conversation

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ContextOverview shows current occupancy in a narrow details column.
func ContextOverview(c *ui.Context, d *ContextStats) {
	if d == nil || d.Tokens == nil {
		return
	}
	p := theme.Of(c)
	usage := tokenLabel(d.Tokens, d.Estimated)
	if d.Limit > 0 {
		usage += " / " + Count(int(d.Limit))
	}
	parts := currentContextParts(d)
	ui.Column(c.Key("context-usage")).FillWidth().MinWidth(0).Gap(10).Children(func() {
		ui.Row(c.Key("heading")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			title := i18n.T(c, "chat_assets_usage")
			heading := ui.Text(c, title).FontSize(kit.RowFont).TextColor(p.Foreground).Grow(1).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…")
			kit.Tooltip(c, heading, title)
			ui.Text(c, usage).FontSize(kit.RowFont).FontFeatures("tnum").TextColor(p.MutedForeground).Shrink(0).SingleLine()
			if d.Limit > 0 {
				ui.Text(c, percentLabel(d.percent())).FontSize(kit.RowFont).FontFeatures("tnum").TextColor(p.Foreground).Shrink(0).SingleLine()
			}
		})
		if d.Limit > 0 {
			ui.Row(c.Key("track")).FillWidth().Height(8).Radius(4).Clip().Background(p.Muted).Children(func() {
				if *d.Tokens == 0 {
					return
				}
				// Keep the measured width exact. Unattributed usage retains
				// the primary color, and estimates cannot overrun the fill.
				ui.Row(c.Key("used")).WidthPercent(float32(min(100, d.percent()))).FillHeight().Background(p.Primary).Children(func() {
					var sum float64
					for _, part := range parts {
						sum += float64(*part.Tokens)
					}
					total := max(float64(*d.Tokens), sum)
					for _, part := range parts {
						share := float32(100 * float64(*part.Tokens) / total)
						ui.Box(c.Key(part.Key)).WidthPercent(share).FillHeight().Background(chartColor(p, part.Chart))
					}
				})
			})
		}
		for i := 0; i < len(parts); i += 2 {
			ui.Row(c.Key(i)).FillWidth().Gap(14).Children(func() {
				for _, part := range parts[i:min(i+2, len(parts))] {
					label := i18n.T(c, part.Key)
					cell := ui.Row(c.Key(part.Key)).Grow(1).Basis(0).MinWidth(0).Gap(5).AlignItems(ui.Center)
					kit.Tooltip(c, cell, label)
					cell.Children(func() {
						ui.Box(c).Size(7, 7).Radius(4).Shrink(0).Background(chartColor(p, part.Chart))
						ui.Text(c, label).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
						ui.Text(c, tokenLabel(part.Tokens, true)).FontSize(kit.RowFont).TextColor(p.Foreground).FontFeatures("tnum").Shrink(0).SingleLine()
					})
				}
				if i+1 == len(parts) {
					ui.Box(c).Grow(1).Basis(0)
				}
			})
		}
	})
}

// ContextStats.Parts spans multiple requests. Only the most recent step
// can explain the current window, and it may lag behind a model switch.
func currentContextParts(d *ContextStats) []ContextPart {
	if len(d.Steps) == 0 || d.Tokens == nil || *d.Tokens == 0 {
		return nil
	}
	last := d.Steps[len(d.Steps)-1]
	if last.Tokens == nil || *last.Tokens != *d.Tokens || last.Estimated != d.Estimated ||
		last.Model != "" && d.Model != "" && last.Model != d.Model ||
		last.Limit != 0 && d.Limit != 0 && last.Limit != d.Limit {
		return nil
	}
	var parts []ContextPart
	for _, part := range last.Parts {
		if part.Key != "" && part.Tokens != nil && *part.Tokens > 0 {
			parts = append(parts, part)
		}
	}
	return parts
}
