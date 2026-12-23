package statisticsdesktop

import (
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

type distributionSelection struct {
	selected  *ui.Signal[string]
	selection *ui.Set[string]
}

func (r *usagePageRenderer) renderBreakdown(c *ui.Context, host usagePageHost, st *usagePageState, data func() *usageData, t translateFunc) {
	modes := breakdownModes
	labels := []string{t("usage_column_model"), t("usage_column_provider"), t("usage_column_project")}
	if !host.ProjectsEnabled() {
		modes, labels = modes[:2], labels[:2]
	}
	idx := max(slices.Index(modes, st.breakdown), 0)
	mode := modes[idx]
	// A new report can reorder rows as well as update their values.
	// Keep the table, selection and drill targets keyed by group identity.
	type projection struct {
		rows                 map[string]breakdownItem
		ids                  []string
		notes, pending, more bool
	}
	type reportKey struct {
		data          *usageData
		inventory     uint64
		node, project string
		expanded      bool
	}
	report := ui.NewMemo(func() reportKey {
		r.revision.Get()
		return reportKey{data(), host.InventoryRevision(), st.node, st.project, st.expanded}
	})
	view := ui.NewMemoFunc(func() projection {
		source := report.Get()
		d := source.data
		if d == nil || d.query.Dimension != queryDimensionForBreakdown(mode) {
			return projection{pending: true}
		}
		rows, notes := r.breakdownFor(d, mode, host.Inventory(), source.inventory, i18n.Match(c.Locale()), t)
		more := len(rows) > breakdownVisible
		if more && !source.expanded {
			rows = rows[:breakdownVisible]
		}
		v := projection{ids: make([]string, len(rows)), rows: make(map[string]breakdownItem, len(rows)), notes: notes, more: more}
		for i, item := range rows {
			v.ids[i], v.rows[item.id] = item.id, item
		}
		return v
	}, nil)
	ids := ui.NewMemoFunc(func() []string { return view.Get().ids }, slices.Equal[[]string])
	type layout struct{ more, pending, empty bool }
	grid := ui.NewMemo(func() layout { v := view.Get(); return layout{v.more, v.pending, len(v.ids) == 0} }).Get()
	ui.Row().Key("header").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
		ui.Text(t("usage_breakdown")).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1))
		if grid.more {
			usageDynamicOn(func() bool { return report.Get().expanded }, func(expanded bool) {
				moreLabel := t("usage_show_all")
				if expanded {
					moreLabel = t("usage_collapse")
				}
				kit.TextAction(c, moreLabel, false).Key("usage-breakdown-more").OnClick(func() {
					st.expanded = !st.expanded
					r.publish()
				})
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
	if grid.pending {
		ui.Row().Key("pending").Style(style.Width(style.Fill), style.Height(usageBreakdownEmptyH), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			kit.Loader(c, 24)
		})
		return
	}

	tbl := &r.breakdownTbl
	if tbl.selected == nil {
		tbl.selected, tbl.selection = ui.NewSignal(""), ui.NewSet[string]()
	}
	ui.WatchFunc(ids.Get, func(_, _ []string) {
		rows := view.Peek().rows
		for _, id := range tbl.selection.PeekKeys() {
			if _, ok := rows[id]; !ok {
				tbl.selection.Delete(id)
			}
		}
		if active := tbl.selected.Peek(); active != "" {
			if _, ok := rows[active]; !ok {
				tbl.selected.Set("")
			}
		}
	}, slices.Equal[[]string])
	if grid.empty {
		ui.Column().Key("empty").Style(style.Width(style.Fill), style.Height(usageBreakdownEmptyH), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			kit.Result(c, kit.ResultProps{Title: t("usage_empty"), Icon: icons.ChartPie})
		})
		return
	}
	cols := distributionColumns(labels[idx], t)
	frameH := func() float32 { return kit.TableHeight(c, len(ids.Get()), usageTableRowHeight) }
	frame := kit.TableFrame(c, ui.Column().Key("usage-breakdown-table").Style(style.Width(style.Fill), style.MinWidth(0), style.Height(frameH)))
	frame.Children(func() {
		ui.Themed(theme.Neutral(c)).Key("neutral").Style(style.Background(style.Transparent), style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Children(func() {
			table := ui.Table(ids.Get, func(id string) string { return id }, cols, func(id string, col int) {
				last := func() bool { order := ids.Get(); return len(order) > 0 && order[len(order)-1] == id }
				if col == 0 {
					type name struct {
						item        breakdownIdentity
						filter      string
						notes, last bool
					}
					usageDynamicOn(func() name {
						v := view.Get()
						item := v.rows[id]
						return name{item.breakdownIdentity, item.filterValue(st, mode), v.notes, last()}
					}, func(n name) {
						r.distributionName(c, kit.TableCell(c, usageTableRowHeight, n.last), n.item, mode, n.filter, n.notes)
					})
					return
				}
				usageDynamicOn(func() metricCell {
					value := distributionMetric(c, view.Get().rows[id], col, t)
					value.last = last()
					return value
				}, func(value metricCell) {
					value.render(kit.TableCell(c, usageTableRowHeight, value.last).Style(style.Align(style.End)))
				})
			}).Select(tbl.selected).SelectMany(tbl.selection).RowHeight(usageTableRowHeight)
			table.Element.Style(style.Grow(1), style.Width(style.Fill))
		})
	})
}

func (r *usagePageRenderer) distributionName(c *ui.Context, cell ui.Element, item breakdownIdentity, mode, value string, showNotes bool) {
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

type metricCell struct {
	last      bool
	text, tip string
	ink       style.Color
	share     float64
	hasShare  bool
}

func distributionMetric(c *ui.Context, item breakdownItem, col int, t translateFunc) metricCell {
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
	value := metricCell{text: text, tip: tip, ink: ink}
	if col == 6 && item.hasCostShare {
		value.hasShare, value.share = true, item.costShare
	}
	return value
}

func (v metricCell) render(cell ui.Element) {
	cell.Tooltip(v.tip).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			if v.hasShare {
				share, _ := formatPercentOneDecimal(v.share, true)
				ui.ProgressBar(v.share/100).Style(style.Width(52), style.Height(4)).Label(share)
			}
			ui.Text(v.text).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.FontFeatures("tnum"), style.TextColor(v.ink))
		})
	})
}
