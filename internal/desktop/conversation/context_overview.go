package conversation

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ContextOverview shows current occupancy in a narrow details column.
func ContextOverview(c *ui.Context, d *ContextStats) {
	if d != nil && d.Tokens != nil {
		ContextMeterDisclosure(c, d, nil)
	}
}

// ContextMeterDisclosure keeps the meter visible while its breakdown is folded.
// A nil open pointer requests the always-expanded, noninteractive view.
func ContextMeterDisclosure(c *ui.Context, d *ContextStats, open *bool) {
	p := theme.Of(c)
	title := i18n.T(c, "chat_assets_usage")
	usage := i18n.T(c, "meter_state_unknown")
	var parts []ContextPart
	known := d != nil && d.Tokens != nil
	if known {
		usage = tokenLabel(d.Tokens, d.Estimated)
		if d.Limit > 0 {
			usage += " / " + Count(int(d.Limit))
		}
		parts = currentContextParts(d)
	}
	ui.Column(c.Key("context-usage")).FillWidth().MinWidth(0).Gap(8).Children(func() {
		hasLimit := known && d.Limit > 0
		disclose := open != nil && (hasLimit || len(parts) > 0)
		heading := func() {
			row := ui.Row(c.Key("heading")).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center)
			if open != nil {
				row.Height(32).Gap(8)
			}
			if !disclose {
				row.TextColor(p.HeadingInk())
			}
			row.Children(func() {
				label := func() ui.Element {
					text := ui.Text(c, title).FontSize(kit.RowFont).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…")
					kit.Tooltip(c, text, title)
					return text
				}
				if disclose {
					ui.Row(c.Key("title")).Grow(1).Basis(0).MinWidth(20).Gap(6).AlignItems(ui.Center).Children(func() {
						label()
						arrow := icons.ChevronUp
						if *open {
							arrow = icons.ChevronDown
						}
						ui.Icon(c, arrow).FontSize(14).Shrink(0).TextColor(p.SecondaryInk())
					})
				} else {
					label().Grow(1)
				}
				value := ui.Text(c, usage).FontSize(kit.RowFont).FontFeatures("tnum").TextColor(p.SecondaryInk()).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
				kit.Tooltip(c, value, usage)
				if hasLimit {
					ui.Text(c, percentLabel(d.percent())).FontSize(kit.RowFont).FontFeatures("tnum").TextColor(p.Primary).Shrink(0).SingleLine()
				}
			})
		}
		if disclose {
			button := ui.ButtonBase(c.Key("toggle")).Column().FillWidth().MinWidth(0).Gap(5).Radius(p.Radius).
				Role(ui.RoleDisclosure).Label(title).Expanded(*open).Cursor(ui.CursorPointer).OnClick(func() { *open = !*open })
			kit.InspectorLabel(c, button).Children(func() {
				heading()
				if hasLimit {
					contextOverviewTrack(c, d, parts, 5)
				}
			})
			if !*open {
				return
			}
			if left := d.remaining(d.Limit); left != nil {
				ui.Row(c.Key("remaining")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).TextColor(p.SecondaryInk()).Children(func() {
					ui.Text(c, i18n.T(c, "meter_tokens")).FontSize(kit.RowFont).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					text := i18n.T(c, "meter_left", "count", tokenLabel(left, d.Estimated))
					value := ui.Text(c, text).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine().MinWidth(0).Ellipsis("…")
					kit.Tooltip(c, value, text)
				})
			}
		} else {
			heading()
		}
		if open == nil && hasLimit {
			contextOverviewTrack(c, d, parts, 8)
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

// The reported occupancy sets the fill width. Scale category estimates
// together if their sum exceeds it, without changing the legend's counts.
func contextOverviewTrack(c *ui.Context, d *ContextStats, parts []ContextPart, height float32) {
	p := theme.Of(c)
	ui.Row(c.Key("track")).FillWidth().Height(height).Radius(height / 2).Clip().Background(p.Muted).Children(func() {
		if *d.Tokens == 0 {
			return
		}
		used := ui.Row(c.Key("used")).WidthPercent(float32(min(100, d.percent()))).FillHeight().Radius(height / 2).Clip()
		if len(parts) == 0 {
			used.Background(p.Primary)
			return
		}
		var total float64
		for _, part := range parts {
			total += float64(*part.Tokens)
		}
		used.Children(func() {
			for _, part := range parts {
				share := float32(100 * float64(*part.Tokens) / total)
				ui.Box(c.Key(part.Key)).WidthPercent(share).FillHeight().Background(chartColor(p, part.Chart))
			}
		})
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
	other := *d.Tokens
	for _, part := range last.Parts {
		if part.Key != "" && part.Tokens != nil && *part.Tokens > 0 {
			parts = append(parts, part)
			other -= min(other, *part.Tokens)
		}
	}
	if len(parts) > 0 && other > 0 {
		parts = append(parts, ContextPart{Key: "meter_other", Tokens: &other, Chart: 8})
	}
	return parts
}
