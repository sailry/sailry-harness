package statisticsdesktop

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

const requestRowHeight float32 = 62

type requestLayout struct {
	compact, stacked bool
}

func requestLayoutFor(width float32) requestLayout {
	compact := width > 0 && width < 984
	return requestLayout{compact: compact, stacked: compact && width < 488}
}

func (r *usagePageRenderer) renderRequestTable(c *ui.Context, host usagePageHost, st *usagePageState, data *usageData, layout requestLayout, t translateFunc) {
	rows, rowIDs := r.requestsFor(data, st.now(), i18n.Match(c.Locale()), t)
	rev := fmt.Sprintf("%d:%s:%d", st.generation, st.resourceCursor(), st.page)
	table := &r.requestsTbl
	table.syncRevision(rev, rowIDs)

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
		{ID: "cost", Title: t("usage_column_cost"), Width: 112, Fixed: true, Align: style.End},
		{ID: "duration", Title: t("usage_column_duration"), Width: 196, Fixed: true},
	}
	rowHeight := requestRowHeight
	// Keep both measurements and their actions visible without horizontal scrolling.
	compact, stacked := layout.compact, layout.stacked
	if compact {
		cols = []ui.TableColumn{{ID: "request", Title: t("usage_requests"), Fixed: true}}
		rowHeight = 108
		if stacked {
			rowHeight = 154
		}
	}
	headHeight := kit.TableHeight(c, 0, rowHeight) - 3
	frameH := headHeight + usageRequestsEmptyH
	if len(rows) > 0 {
		frameH = kit.TableHeight(c, len(rows), rowHeight)
	}
	frame := kit.TableFrame(c, ui.Column().Key("usage-table").Style(style.Width(style.Fill), style.MinWidth(0), style.Height(frameH)))
	frame.Children(func() {
		area := ui.Themed(theme.Neutral(c)).Key("neutral").Style(style.Background(style.Transparent), style.Width(style.Fill), style.MinHeight(0))
		if len(rows) > 0 {
			area.Style(style.Grow(1))
		} else {
			area.Style(style.Height(headHeight+1), style.Shrink(0))
		}
		var tblEl ui.Element
		area.Children(func() {
			tblEl = table.render(cols, rowHeight, func(row, col int) {
				cell := kit.TableCell(c, rowHeight, row+1 == len(rows)).Style(style.Grow(1), style.MinWidth(0))
				cell.Children(func() {
					if compact {
						renderCompactRequest(c, &rows[row], projects, stacked, t)
					} else {
						renderRequestCell(c, &rows[row], cols[col].ID, projects, t)
					}
				})
			})
		})
		if len(rows) == 0 {
			ui.Column().Key("empty").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				kit.Result(c, kit.ResultProps{Title: t("usage_empty"), Icon: icons.ChartPie})
			})
		} else {
			tblEl.OnShortcut(ui.Cmd, ui.KeyC, func() {
				selected := table.selection.PeekKeys()
				slices.Sort(selected)
				if len(selected) > 0 {
					tsv := formatRequestsTSV(rows, selected)
					if !host.WriteClipboard(tsv) {
						c.WriteClipboardThen(tsv, func(err error) {
							if err != nil {
								kit.Error(c, t("content_copy"), err.Error())
							}
						})
					}
				}
			})
		}
	})
	r.renderRequestPagination(c, host, st, data, t)
}

func renderCompactRequest(c *ui.Context, row *requestRowView, projects, stacked bool, t translateFunc) {
	field := func(id string) { renderRequestCell(c, row, id, projects, t) }
	ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
			ui.Column().Style(style.Basis(0), style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				field("model")
				field("scope")
			})
			ui.Column().Style(style.Align(style.End), style.Gap(2)).Children(func() {
				field("cost")
				field("time")
			})
		})
		if stacked {
			field("tokens")
			field("duration")
			return
		}
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(24), style.Justify(style.SpaceBetween)).Children(func() {
			ui.Column().Style(style.Basis(0), style.Grow(1), style.MaxWidth(272)).Children(func() { field("tokens") })
			ui.Column().Style(style.Width(184), style.Shrink(0)).Children(func() { field("duration") })
		})
	})
}

func renderRequestCell(c *ui.Context, row *requestRowView, column string, projects bool, t translateFunc) {
	p := theme.Of(c)
	text := func(value string, ink style.Color) ui.Element {
		return ui.Text(value).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.SingleLine(true), style.TextColor(ink))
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
			text(t("usage_missing_price"), p.Warning).Style(style.AlignSelf(style.End))
		} else {
			text(row.cells[8].text, p.Foreground).Style(style.AlignSelf(style.End)).Tooltip(row.cells[8].tooltip)
		}
	case "tokens":
		colors := plotColors(c)
		metric := func(icon *ui.SVG, value, label string, iconInk, valueInk style.Color) {
			ui.Row().Style(style.Gap(4), style.Align(style.Center)).Tooltip(label).Children(func() {
				ui.Icon(icon).Style(style.FontSize(kit.IconFont), style.TextColor(iconInk))
				text(value, valueInk)
			})
		}
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					metric(icons.ArrowDown, row.cells[3].text, row.cells[3].tooltip, p.Success, p.Foreground)
					metric(icons.ArrowUp, row.cells[5].text, row.cells[5].tooltip, colors[2], p.Foreground)
				})
				metric(icons.Inbox, row.compactRead, t("usage_detail_read"), colors[1], colors[1])
			})
			requestInfo(c, row, false, t)
		})
	case "duration":
		line := func(label string, value requestCell, ink style.Color) {
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.SpaceBetween), style.Align(style.Center)).Tooltip(value.tooltip).Children(func() {
				text(label, p.MutedForeground)
				text(value.text, ink)
			})
		}
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
			ui.Box().Style(style.Size(2, 34), style.Shrink(0), style.Radius(1), ui.GradientFill(ui.LinearGradient{From: p.Success, To: p.Warning, Angle: 180}))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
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
	button := kit.Ghost(c, title, false).Key(struct {
		id     string
		timing bool
	}{row.id, timing}).Style(style.Size(32, 32), style.Shrink(0))
	button.Children(func() { ui.Icon(icons.Info).Style(style.FontSize(kit.IconFont), style.TextColor(p.MutedForeground)) })
	open := ui.NewSignal(false)
	pinned := false
	ui.Watch(open.Get, func(shown, _ bool) {
		if !shown {
			pinned = false
		}
	})
	button.OnHover(func(over bool) { open.Set(over || pinned) }).OnClick(func() { pinned = !pinned; open.Set(pinned) })
	kit.Popover(c, button, open, func(panel ui.Element) {
		panel.Style(style.Width(320))

		ui.Column().Style(style.Width(style.Fill), style.Padding(12), style.Gap(8)).Children(func() {
			ui.Text(title).Style(style.FontSize(kit.RowFont), style.TextColor(p.Foreground))
			pair := func(label, value string, ink style.Color) {
				ui.Row().Style(style.Width(style.Fill), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
					ui.Text(label).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
					ui.Text(value).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.TextColor(ink))
				})
			}
			if timing {
				pair(t("usage_column_first_token"), row.cells[6].text, p.Warning)
				pair(t("usage_detail_elapsed"), row.cells[7].text, p.Success)
				pair(t("usage_detail_reasoning"), row.reasoning, p.Foreground)
				pair(t("usage_detail_post_first"), row.postFirst, p.Foreground)
				pair(t("usage_speed"), row.fullTPS, p.Foreground)
				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.Border))
				pair(t("usage_hit_rate"), row.cells[4].text, colors[1])
			} else {
				pair(t("composer_input_tokens"), row.input, p.Foreground)
				pair(t("composer_uncached_input"), row.cells[3].text, p.Success)
				pair(t("usage_column_output"), row.cells[5].text, colors[2])
				pair(t("usage_detail_read"), row.read, colors[1])
				pair(t("usage_cache_write"), row.write, p.Foreground)
				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.Border))
				pair(t("usage_detail_total"), row.total, p.Foreground)
			}
		})
	}, ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 4})
}

func (r *usagePageRenderer) renderRequestPagination(c *ui.Context, host usagePageHost, st *usagePageState, data *usageData, t translateFunc) {
	ui.Row().Key("usage-pagination").Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(12)).Children(func() {
		ui.Text(t("usage_count", "count", formatGrouped(requestCount(data)))).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground))
		if st.page > 1 || data.requests.HasMore {
			totalPages := max(len(st.cursors), st.page)
			if data.requests.HasMore {
				totalPages = max(totalPages, st.page+1)
			}
			disabled := !st.ready()
			ui.Row().Key("usage-pages").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				kit.IconButton(c, icons.ChevronLeft, t("usage_previous"), 32, false).Key("prev").
					Disabled(disabled || st.page <= 1).
					OnClick(func() { host.TurnPage(max(1, st.page-1)); r.publish() })
				start := max(1, min(st.page-usageMaxVisiblePages/2, totalPages-usageMaxVisiblePages+1))
				for pg := start; pg <= totalPages && pg < start+usageMaxVisiblePages; pg++ {
					kit.Ghost(c, strconv.Itoa(pg), pg == st.page).Key(pg).
						Style(style.Size(32)).Disabled(disabled).
						Children(func() { ui.Text(strconv.Itoa(pg)).Style(style.FontSize(kit.RowFont), style.SingleLine(true)) }).
						OnClick(func() { host.TurnPage(pg); r.publish() })
				}
				kit.IconButton(c, icons.ChevronRight, t("usage_next"), 32, false).Key("next").
					Disabled(disabled || st.page >= totalPages).
					OnClick(func() { host.TurnPage(min(totalPages, st.page+1)); r.publish() })
			})
		}
	})
}
