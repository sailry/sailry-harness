//go:build !mygo1

package statisticsdesktop

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

const requestRowHeight float32 = 62

func (r *usagePageRenderer) renderRequestTable(c *ui.Context, host usagePageHost, st *usagePageState, data *usageData, t translateFunc) {
	rows, rowIDs := r.requestsFor(data, st.now(), i18n.Match(c.Locale()), t)
	rev := fmt.Sprintf("%d:%s:%d", st.generation, st.resourceCursor(), st.page)
	table := &r.requestsTbl
	table.syncRevision(rev, rowIDs)
	table.list.Selected = &table.selected
	table.list.Selection = &table.selection

	projects := host.ProjectsEnabled()
	scope := t("usage_column_session")
	if projects {
		scope = t("usage_column_project")
	}
	cols := []ui.TableColumn{
		{ID: "time", Title: t("usage_column_time"), Width: 132, Fixed: true},
		{ID: "model", Title: t("usage_column_model"), MinWidth: 172, Fixed: true},
		{ID: "scope", Title: scope, Width: 106, Fixed: true},
		{ID: "tokens", Title: t("usage_column_tokens"), Width: 226, Fixed: true},
		{ID: "cost", Title: t("usage_column_cost"), Width: 112, Fixed: true, Align: ui.End},
		{ID: "duration", Title: t("usage_column_duration"), Width: 196, Fixed: true},
	}
	rowHeight := requestRowHeight
	// Keep both measurements and their actions visible without horizontal scrolling.
	compact := r.contentWidth > 0 && r.contentWidth < 984
	stacked := compact && r.contentWidth < 488
	if compact {
		cols = []ui.TableColumn{{ID: "request", Title: t("usage_requests"), Fixed: true}}
		rowHeight = 108
		if stacked {
			rowHeight = 154
		}
	}
	headHeight := theme.Neutral(c).Space(8)
	frameH := headHeight + usageRequestsEmptyH
	if len(rows) > 0 {
		frameH = kit.TableHeight(c, len(rows), rowHeight)
	}
	frame := kit.TableFrame(c, ui.Column(c.Key("usage-table")).FillWidth().MinWidth(0).Height(frameH))
	frame.Children(func() {
		area := ui.Themed(c.Key("neutral"), theme.Neutral(c)).Background(ui.Transparent).FillWidth().MinHeight(0)
		if len(rows) > 0 {
			area.Grow(1)
		} else {
			area.Height(headHeight + 1).Shrink(0)
		}
		var tblEl ui.Element
		area.Children(func() {
			tblEl = ui.Table(c, &table.list, cols, len(rows), func(row, col int) {
				cell := kit.TableCell(c, rowHeight, row+1 == len(rows)).Grow(1).MinWidth(0)
				cell.Children(func() {
					if compact {
						renderCompactRequest(c, &rows[row], projects, stacked, t)
					} else {
						renderRequestCell(c, &rows[row], cols[col].ID, projects, t)
					}
				})
			}).Grow(1).FillWidth()
		})
		if len(rows) == 0 {
			ui.Column(c.Key("empty")).Grow(1).FillWidth().MinHeight(0).Center().Children(func() {
				kit.Result(c, kit.ResultProps{Title: t("usage_empty"), Icon: icons.ChartPie})
			})
		} else if tblEl.Shortcut(ui.Cmd, ui.KeyC) {
			selected := slices.Sorted(table.selection.All())
			if len(selected) > 0 {
				tsv := formatRequestsTSV(rows, selected)
				if !host.WriteClipboard(tsv) {
					c.Services().WriteClipboard(tsv)
				}
			}
		}
	})
	renderRequestPagination(c, host, st, data, t)
}

func renderCompactRequest(c *ui.Context, row *requestRowView, projects, stacked bool, t translateFunc) {
	field := func(id string) { renderRequestCell(c.Key(id), row, id, projects, t) }
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Column(c).Basis(0).Grow(1).MinWidth(0).Gap(2).Children(func() {
				field("model")
				field("scope")
			})
			ui.Column(c).AlignItems(ui.End).Gap(2).Children(func() {
				field("cost")
				field("time")
			})
		})
		if stacked {
			field("tokens")
			field("duration")
			return
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(24).Justify(ui.SpaceBetween).Children(func() {
			ui.Column(c).Basis(0).Grow(1).MaxWidth(272).Children(func() { field("tokens") })
			ui.Column(c).Width(184).Shrink(0).Children(func() { field("duration") })
		})
	})
}

func renderRequestCell(c *ui.Context, row *requestRowView, column string, projects bool, t translateFunc) {
	p := theme.Of(c)
	text := func(value string, ink ui.Color) ui.Element {
		return ui.Text(c, value).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine().TextColor(ink)
	}
	switch column {
	case "time":
		text(row.cells[0].text, p.MutedForeground).Tooltip(row.cells[0].tooltip)
	case "model":
		text(row.cells[2].text, p.Foreground).Tooltip(row.cells[2].tooltip)
	case "scope":
		if projects {
			text(row.project, p.Foreground).Tooltip(row.cells[1].tooltip)
		} else {
			text(row.cells[1].text, p.Foreground).Tooltip(row.cells[1].text)
		}
	case "cost":
		if row.cells[8].tone == toneMuted {
			text(t("usage_missing_price"), p.Warning).AlignSelf(ui.End)
		} else {
			text(row.cells[8].text, p.Foreground).AlignSelf(ui.End).Tooltip(row.cells[8].tooltip)
		}
	case "tokens":
		colors := plotColors(c)
		metric := func(icon *ui.SVG, value, label string, iconInk, valueInk ui.Color) {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Tooltip(label).Children(func() {
				ui.Icon(c, icon).FontSize(kit.IconFont).TextColor(iconInk)
				text(value, valueInk)
			})
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					metric(icons.ArrowDown, row.cells[3].text, row.cells[3].tooltip, p.Success, p.Foreground)
					metric(icons.ArrowUp, row.cells[5].text, row.cells[5].tooltip, colors[2], p.Foreground)
				})
				metric(icons.Inbox, row.compactRead, t("usage_detail_read"), colors[1], colors[1])
			})
			requestInfo(c, row, false, t)
		})
	case "duration":
		line := func(label string, value requestCell, ink ui.Color) {
			ui.Row(c).FillWidth().Justify(ui.SpaceBetween).AlignItems(ui.Center).Tooltip(value.tooltip).Children(func() {
				text(label, p.MutedForeground)
				text(value.text, ink)
			})
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Box(c).Size(2, 34).Shrink(0).Radius(1).Gradient(p.Success, p.Warning, 180)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				line(t("usage_detail_elapsed"), row.cells[7], p.Success)
				line(t("usage_detail_first"), row.cells[6], p.Warning)
			})
			requestInfo(c, row, true, t)
		})
	}
}

// Hover previews the panel. A click pins it until a second click, Escape or
// an outside press. Keying the trigger by request prevents a recycled table
// row from keeping another request's panel open after a filter/page change.
func requestInfo(c *ui.Context, row *requestRowView, timing bool, t translateFunc) {
	title := t("usage_detail_tokens")
	if timing {
		title = t("usage_detail_latency")
	}
	p := theme.Of(c)
	colors := plotColors(c)
	button := kit.Ghost(c.Key(row.id).Key(timing), title, false).Size(32, 32).Shrink(0)
	button.Children(func() { ui.Icon(c, icons.Info).FontSize(kit.IconFont).TextColor(p.MutedForeground) })
	type panelState struct{ open, pinned, hovered bool }
	s := ui.Local(button, "details", func() panelState { return panelState{} })
	if !s.open {
		s.pinned = false
	}
	if hover := button.Hovered(); hover != s.hovered {
		s.hovered = hover
		s.open = hover || s.pinned
	}
	button.OnClick(func() {
		s.pinned = !s.pinned
		s.open = s.pinned
	})
	panel := kit.Popover(c, button, &s.open, func() {
		ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() {
			ui.Text(c, title).FontSize(kit.RowFont).TextColor(p.Foreground)
			pair := func(label, value string, ink ui.Color) {
				ui.Row(c).FillWidth().Justify(ui.SpaceBetween).Gap(8).Children(func() {
					ui.Text(c, label).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					ui.Text(c, value).FontSize(kit.RowFont).FontFeatures("tnum").TextColor(ink)
				})
			}
			if timing {
				pair(t("usage_column_first_token"), row.cells[6].text, p.Warning)
				pair(t("usage_detail_elapsed"), row.cells[7].text, p.Success)
				pair(t("usage_detail_reasoning"), row.reasoning, p.Foreground)
				pair(t("usage_detail_post_first"), row.postFirst, p.Foreground)
				pair(t("usage_speed"), row.fullTPS, p.Foreground)
				ui.Box(c).FillWidth().Height(1).Background(p.Border)
				pair(t("usage_hit_rate"), row.cells[4].text, colors[1])
			} else {
				pair(t("composer_input_tokens"), row.input, p.Foreground)
				pair(t("composer_uncached_input"), row.cells[3].text, p.Success)
				pair(t("usage_column_output"), row.cells[5].text, colors[2])
				pair(t("usage_detail_read"), row.read, colors[1])
				pair(t("usage_cache_write"), row.write, p.Foreground)
				ui.Box(c).FillWidth().Height(1).Background(p.Border)
				pair(t("usage_detail_total"), row.total, p.Foreground)
			}
		})
	})
	if s.open {
		panel.AttachTo(button, ui.AnchorBottomEnd, ui.AnchorTopEnd).Width(320)
	}
}

func renderRequestPagination(c *ui.Context, host usagePageHost, st *usagePageState, data *usageData, t translateFunc) {
	ui.Row(c.Key("usage-pagination")).FillWidth().Wrap().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
		ui.Text(c, t("usage_count", "count", formatGrouped(requestCount(data)))).FontSize(kit.RowFont).TextColor(theme.Of(c).MutedForeground)
		if st.page > 1 || data.requests.HasMore {
			totalPages := max(len(st.cursors), st.page)
			if data.requests.HasMore {
				totalPages = max(totalPages, st.page+1)
			}
			disabled := !st.ready()
			ui.Row(c.Key("usage-pages")).Gap(4).AlignItems(ui.Center).Children(func() {
				kit.IconButton(c.Key("prev"), icons.ChevronLeft, t("usage_previous"), 32, false).
					Disabled(disabled || st.page <= 1).
					OnClick(func() { host.TurnPage(max(1, st.page-1)) })
				start := max(1, min(st.page-usageMaxVisiblePages/2, totalPages-usageMaxVisiblePages+1))
				for pg := start; pg <= totalPages && pg < start+usageMaxVisiblePages; pg++ {
					kit.Ghost(c.Key(pg), strconv.Itoa(pg), pg == st.page).
						Size(32, 32).Disabled(disabled).
						Children(func() { ui.Text(c, strconv.Itoa(pg)).FontSize(kit.RowFont).SingleLine() }).
						OnClick(func() { host.TurnPage(pg) })
				}
				kit.IconButton(c.Key("next"), icons.ChevronRight, t("usage_next"), 32, false).
					Disabled(disabled || st.page >= totalPages).
					OnClick(func() { host.TurnPage(min(totalPages, st.page+1)) })
			})
		}
	})
}
