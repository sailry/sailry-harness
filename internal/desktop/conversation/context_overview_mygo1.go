//go:build mygo1

package conversation

import (
	"github.com/egoist/mygo/style"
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
	expanded := ui.NewSignal(open == nil || *open)
	ui.Dynamic(func() {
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
		ui.Column().Key("context-usage").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8)).Children(func() {
			hasLimit := known && d.Limit > 0
			disclose := open != nil && (hasLimit || len(parts) > 0)
			heading := func() {
				row := ui.Row().Key("heading").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(6), style.Align(style.Center))
				if open != nil {
					row.Style(style.Height(32), style.Gap(8))
				}
				if !disclose {
					row.Style(style.TextColor(p.HeadingInk()))
				}
				row.Children(func() {
					label := func() ui.Element {
						text := ui.Text(title).Style(style.FontSize(kit.RowFont), style.Shrink(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
						kit.Tooltip(c, text, title)
						return text
					}
					if disclose {
						ui.Row().Key("title").Style(style.Grow(1), style.Basis(0), style.MinWidth(20), style.Gap(6), style.Align(style.Center)).Children(func() {
							label()
							arrow := func() *ui.SVG {
								if expanded.Get() {
									return icons.ChevronDown
								}
								return icons.ChevronUp
							}
							ui.Icon(arrow).Style(style.FontSize(14), style.Shrink(0), style.TextColor(p.SecondaryInk()))
						})
					} else {
						label().Style(style.Grow(1))
					}
					value := ui.Text(usage).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.TextColor(p.SecondaryInk()),
						style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
					kit.Tooltip(c, value, usage)
					if hasLimit {
						ui.Text(percentLabel(d.percent())).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"),
							style.TextColor(p.Primary), style.Shrink(0), style.SingleLine(true))
					}
				})
			}
			if disclose {
				button := ui.ButtonBase().Key("toggle").Style(style.Direction(style.Vertical), style.Width(style.Fill),
					style.MinWidth(0), style.Gap(5), style.Radius(p.Radius)).Role(ui.RoleDisclosure).Label(title).Expanded(expanded.Get).Style(style.Cursor(style.CursorPointer)).OnClick(func() {
					*open = !expanded.Peek()
					expanded.Set(*open)
				})
				kit.InspectorLabel(c, button).Children(func() {
					heading()
					if hasLimit {
						contextOverviewTrack(c, d, parts, 5)
					}
				})
			} else {
				heading()
			}
			if open == nil && hasLimit {
				contextOverviewTrack(c, d, parts, 8)
			}
			ui.Show(func() bool { return !disclose || expanded.Get() }, func() {
				if disclose {
					if left := d.remaining(d.Limit); left != nil {
						ui.Row().Key("remaining").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center),
							style.TextColor(p.SecondaryInk())).Children(func() {
							ui.Text(i18n.T(c, "meter_tokens")).Style(style.FontSize(kit.RowFont), style.Grow(1), style.MinWidth(0),
								style.SingleLine(true), style.Ellipsis("…"))
							text := i18n.T(c, "meter_left", "count", tokenLabel(left, d.Estimated))
							value := ui.Text(text).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.SingleLine(true),
								style.MinWidth(0), style.Ellipsis("…"))
							kit.Tooltip(c, value, text)
						})
					}
				}
				for i := 0; i < len(parts); i += 2 {
					ui.Row().Key(i).Style(style.Width(style.Fill), style.Gap(14)).Children(func() {
						for _, part := range parts[i:min(i+2, len(parts))] {
							label := i18n.T(c, part.Key)
							cell := ui.Row().Key(part.Key).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(5), style.Align(style.Center))
							kit.Tooltip(c, cell, label)
							cell.Children(func() {
								ui.Box().Style(style.Size(7), style.Radius(4), style.Shrink(0), style.Background(chartColor(p, part.Chart)))
								ui.Text(label).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.SingleLine(true),
									style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
								ui.Text(tokenLabel(part.Tokens, true)).Style(style.FontSize(kit.RowFont), style.TextColor(p.Foreground),
									style.FontFeatures("tnum"), style.Shrink(0), style.SingleLine(true))
							})
						}
						if i+1 == len(parts) {
							ui.Box().Style(style.Grow(1), style.Basis(0))
						}
					})
				}
			})
		})
	})
}

// The reported occupancy sets the fill width. Scale category estimates
// together if their sum exceeds it, without changing the legend's counts.
func contextOverviewTrack(c *ui.Context, d *ContextStats, parts []ContextPart, height float32) {
	p := theme.Of(c)
	ui.Row().Key("track").Style(style.Width(style.Fill), style.Height(height), style.Radius(height/2),
		style.Overflow(style.Clip), style.Background(p.Muted)).Children(func() {
		if *d.Tokens == 0 {
			return
		}
		used := ui.Row().Key("used").Style(style.Width(style.Percent(float32(min(100, d.percent())))),
			style.Height(style.Fill), style.Radius(height/2), style.Overflow(style.Clip))
		if len(parts) == 0 {
			used.Style(style.Background(p.Primary))
			return
		}
		var total float64
		for _, part := range parts {
			total += float64(*part.Tokens)
		}
		used.Children(func() {
			for _, part := range parts {
				share := float32(100 * float64(*part.Tokens) / total)
				ui.Box().Key(part.Key).Style(style.Width(style.Percent(share)), style.Height(style.Fill), style.Background(chartColor(p, part.Chart)))
			}
		})
	})
}
