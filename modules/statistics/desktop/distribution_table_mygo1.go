//go:build mygo1

package statisticsdesktop

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func distributionColumns(name string, t translateFunc) []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "name", Title: name, MinWidth: breakdownNameWidth, Fixed: true, Align: style.Start},
		{ID: "requests", Title: t("usage_column_responses"), Width: 100, Fixed: true, Align: style.End},
		{ID: "ordinary", Title: t("usage_uncached_input"), Width: 136, Fixed: true, Align: style.End},
		{ID: "cache", Title: t("usage_column_cached"), Width: 110, Fixed: true, Align: style.End},
		{ID: "output", Title: t("usage_column_output"), Width: 88, Fixed: true, Align: style.End},
		{ID: "coverage", Title: t("usage_pricing_coverage"), Width: 148, Fixed: true, Align: style.End},
		{ID: "cost", Title: t("usage_column_cost"), Width: 168, Fixed: true, Align: style.End},
	}
}

func (r *usagePageRenderer) renderBreakdown(c *ui.Context, host usagePageHost, st *usagePageState, data *usageData, t translateFunc) {
	modes := breakdownModes
	labels := []string{t("usage_column_model"), t("usage_column_provider"), t("usage_column_project")}
	if !host.ProjectsEnabled() {
		modes, labels = modes[:2], labels[:2]
	}
	idx := max(slices.Index(modes, st.breakdown), 0)
	mode := modes[idx]
	pending := data.query.Dimension != queryDimensionForBreakdown(mode)
	var rows []breakdownItem
	var showNotes bool
	if !pending {
		rows, showNotes = r.breakdownFor(data, mode, host.Inventory(), host.InventoryRevision(), i18n.Match(c.Locale()), t)
	}
	ui.Row().Key("header").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
		ui.Text(t("usage_breakdown")).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1))
		if len(rows) > breakdownVisible {
			moreLabel := t("usage_show_all")
			if st.expanded {
				moreLabel = t("usage_collapse")
			}
			kit.TextAction(c, moreLabel, false).Key("usage-breakdown-more").OnClick(func() {
				st.expanded = !st.expanded
				r.publish()
			})
		}
		selected := ui.NewSignal(idx)
		kit.Segmented(c, "usage-breakdown-tabs", selected, labels, kit.SegmentedProps{}).Label(t("usage_breakdown")).OnChange(func() {
			if index := selected.Peek(); index >= 0 && index < len(modes) {
				host.SelectBreakdown(modes[index])
				r.publish()
			}
		})

	})
	if pending {
		ui.Row().Key("pending").Style(style.Width(style.Fill), style.Height(usageBreakdownEmptyH), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			kit.Loader(c, 24)
		})
		return
	}

	shown := rows
	if !st.expanded && len(shown) > breakdownVisible {
		shown = shown[:breakdownVisible]
	}
	rowIDs := make([]string, len(shown))
	for i, item := range shown {
		rowIDs[i] = item.id
	}
	tbl := &r.breakdownTbl
	tbl.syncRevision(fmt.Sprintf("%d:%s:%t", st.generation, mode, st.expanded), rowIDs)
	if len(shown) == 0 {
		ui.Column().Key("empty").Style(style.Width(style.Fill), style.Height(usageBreakdownEmptyH), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			kit.Result(c, kit.ResultProps{Title: t("usage_empty"), Icon: icons.ChartPie})
		})
		return
	}

	cols := distributionColumns(labels[idx], t)
	frameH := kit.TableHeight(c, len(shown), usageTableRowHeight)
	frame := kit.TableFrame(c, ui.Column().Key("usage-breakdown-table").Style(style.Width(style.Fill), style.MinWidth(0), style.Height(frameH)))
	frame.Children(func() {
		ui.Themed(theme.Neutral(c)).Key("neutral").Style(style.Background(style.Transparent), style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Children(func() {
			tbl.render(cols, usageTableRowHeight, func(row, col int) {
				item := shown[row]
				cell := kit.TableCell(c, usageTableRowHeight, row+1 == len(shown))
				if col == 0 {
					r.distributionName(c, cell, item, mode, item.filterValue(st, mode), showNotes)
					return
				}
				distributionMetric(c, cell.Style(style.Align(style.End)), item, col, t)
			})
		})
	})
}

func (r *usagePageRenderer) distributionName(c *ui.Context, cell ui.Element, item breakdownItem, mode, value string, showNotes bool) {
	p := theme.Of(c)
	tip := item.name
	if item.note != "" {
		tip += "\n" + item.note
	}
	cell.Style(style.MinWidth(0)).Tooltip(tip).Children(func() {
		ui.Row().Style(style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
			if value != "" {
				kit.Ghost(c, item.name, false).Key("drill").Style(style.MinWidth(0), style.Shrink(1)).OnClick(func() {
					r.openGroup(mode, value)
				}).Children(func() {
					ui.Text(item.name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.TextColor(p.LinkInk()))
				})
			} else {
				ui.Text(item.name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.TextColor(p.Foreground))
			}
			if showNotes && item.note != "" {
				ui.Text(item.note).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
			}
		})
	})
}

func distributionMetric(c *ui.Context, cell ui.Element, item breakdownItem, col int, t translateFunc) {
	p := theme.Of(c)
	ink := p.Foreground
	var text, tip string
	switch col {
	case 1:
		text = formatGrouped(item.responses)
	case 2, 3, 4:
		if value, known := item.distributionTokens(col); known {
			text, tip = formatCompact(value), formatGrouped(value)
			if item.reported < item.responses {
				text += "+"
				tip = t("usage_token_subtotal", "value", tip) + "\n" + t("usage_token_coverage", "reported", formatGrouped(item.reported), "responses", formatGrouped(item.responses))
			}
		} else {
			text, ink = t("composer_metric_unknown"), p.MutedForeground
		}
	case 5:
		priced, total := formatGrouped(item.priced), formatGrouped(item.responses)
		text = priced + "/" + total
		tip = t("usage_cost_priced", "priced", priced, "responses", total)
		if item.priced < item.responses {
			ink = p.Warning
		}
	case 6:
		if item.priced == 0 {
			text, ink = t("usage_missing_price"), p.Warning
		} else {
			text = displayUSD(item.usdMicros)
		}
	}
	if tip == "" {
		tip = text
	}
	cell.Tooltip(tip).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			if col == 6 && item.hasCostShare {
				share, _ := formatPercentOneDecimal(item.costShare, true)
				ui.ProgressBar(item.costShare/100).Style(style.Width(52), style.Height(4)).Label(share)
			}
			ui.Text(text).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.FontFeatures("tnum"), style.TextColor(ink))
		})
	})
}
