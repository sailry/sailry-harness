package statisticsdesktop

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func distributionColumns(name string, t translateFunc) []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "name", Title: name, MinWidth: breakdownNameWidth, Fixed: true, Align: ui.Start},
		{ID: "requests", Title: t("usage_column_responses"), Width: 100, Fixed: true, Align: ui.End},
		{ID: "ordinary", Title: t("usage_uncached_input"), Width: 136, Fixed: true, Align: ui.End},
		{ID: "cache", Title: t("usage_column_cached"), Width: 110, Fixed: true, Align: ui.End},
		{ID: "output", Title: t("usage_column_output"), Width: 88, Fixed: true, Align: ui.End},
		{ID: "coverage", Title: t("usage_pricing_coverage"), Width: 148, Fixed: true, Align: ui.End},
		{ID: "cost", Title: t("usage_column_cost"), Width: 168, Fixed: true, Align: ui.End},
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
	ui.Row(c.Key("header")).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Text(c, t("usage_breakdown")).FontSize(kit.RowFont).SingleLine().Grow(1)
		if len(rows) > breakdownVisible {
			moreLabel := t("usage_show_all")
			if st.expanded {
				moreLabel = t("usage_collapse")
			}
			kit.TextAction(c.Key("usage-breakdown-more"), moreLabel, false).OnClick(func() {
				st.expanded = !st.expanded
			})
		}
		selected := idx
		if kit.Segmented(c, "usage-breakdown-tabs", &selected, labels, kit.SegmentedProps{}).Label(t("usage_breakdown")).Changed() && selected >= 0 && selected < len(modes) {
			host.SelectBreakdown(modes[selected])
		}
	})
	if pending {
		ui.Row(c.Key("pending")).FillWidth().Height(usageBreakdownEmptyH).Center().Children(func() {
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
	tbl.list.Selected, tbl.list.Selection = &tbl.selected, &tbl.selection
	if len(shown) == 0 {
		ui.Column(c.Key("empty")).FillWidth().Height(usageBreakdownEmptyH).Center().Children(func() {
			kit.Result(c, kit.ResultProps{Title: t("usage_empty"), Icon: icons.ChartPie})
		})
		return
	}

	cols := distributionColumns(labels[idx], t)
	frameH := kit.TableHeight(c, len(shown), usageTableRowHeight)
	frame := kit.TableFrame(c, ui.Column(c.Key("usage-breakdown-table")).FillWidth().MinWidth(0).Height(frameH))
	frame.Children(func() {
		ui.Themed(c.Key("neutral"), theme.Neutral(c)).Background(ui.Transparent).Fill().MinHeight(0).Children(func() {
			ui.Table(c, &tbl.list, cols, len(shown), func(row, col int) {
				item := shown[row]
				cell := kit.TableCell(c, usageTableRowHeight, row+1 == len(shown))
				if col == 0 {
					r.distributionName(c, cell, item, mode, item.filterValue(st, mode), showNotes)
					return
				}
				distributionMetric(c, cell.AlignItems(ui.End), item, col, t)
			}).Grow(1).FillWidth()
		})
	})
}

func (r *usagePageRenderer) distributionName(c *ui.Context, cell ui.Element, item breakdownItem, mode, value string, showNotes bool) {
	p := theme.Of(c)
	tip := item.name
	if item.note != "" {
		tip += "\n" + item.note
	}
	cell.MinWidth(0).Tooltip(tip).Children(func() {
		ui.Row(c).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
			if value != "" {
				kit.Ghost(c.Key("drill"), item.name, false).MinWidth(0).Shrink(1).OnClick(func() {
					r.openGroup(mode, value)
				}).Children(func() {
					ui.Text(c, item.name).FontSize(kit.RowFont).SingleLine().Shrink(1).TextColor(p.LinkInk())
				})
			} else {
				ui.Text(c, item.name).FontSize(kit.RowFont).SingleLine().Shrink(1).TextColor(p.Foreground)
			}
			if showNotes && item.note != "" {
				ui.Text(c, item.note).FontSize(kit.RowFont).SingleLine().TextColor(p.MutedForeground)
			}
		})
	})
}

// Input includes cache reads, and output already includes reasoning. A missing
// cache count leaves both input columns unknown, not an all-ordinary input.
func (item breakdownItem) distributionTokens(col int) (uint64, bool) {
	if item.tokens == nil {
		return 0, false
	}
	if col == 4 {
		return item.tokens.Output, true
	}
	if item.missingCache {
		return 0, false
	}
	if col == 2 {
		return item.tokens.Input - item.tokens.CachedInput, true
	}
	return item.tokens.CachedInput, true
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
			text = plotUSD(item.usdMicros, true)
			tip = "$" + formatExactUSD(item.usdMicros)
		}
	}
	if tip == "" {
		tip = text
	}
	cell.Tooltip(tip).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if col == 6 && item.hasCostShare {
				share, _ := formatPercentOneDecimal(item.costShare, true)
				ui.Progress(c, item.costShare/100).Width(52).Height(4).Label(share)
			}
			ui.Text(c, text).FontSize(kit.RowFont).SingleLine().FontFeatures("tnum").TextColor(ink)
		})
	})
}
