package statisticsdesktop

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

type usagePresentation struct {
	tab, metric *ui.Signal[int]
	revision    *ui.Signal[struct{}]
	scroll      *ui.ScrollState
}

func newUsagePageRenderer() *usagePageRenderer {
	return &usagePageRenderer{usagePresentation: usagePresentation{
		tab: ui.NewSignal(0), metric: ui.NewSignal(0),
		revision: ui.NewSignal(struct{}{}), scroll: ui.NewScrollState(),
	}}
}

func (r *usagePageRenderer) publish() { r.revision.Notify() }

func (r *usagePageRenderer) showTab(tab int) {
	r.tab.Set(tab)
	r.scroll.ScrollTo(0, 0)
	r.publish()
}

func bindUsagePage(window shell.WindowContext) shell.WindowBinding {
	services, ok := viewapi.WindowServices(window.Context)
	if !ok {
		return shell.WindowBinding{}
	}
	ctrl := newLiveUsageController(window, services, time.Now)
	// A ledger change owns a new renderer. Ordinary watch deliveries update
	// only the subscribed cards, never the workspace or the window.
	mounted := ui.NewSignal(ctrl.renderer)
	headerKey := fmt.Sprintf("usage/%p", ctrl)
	return shell.WindowBinding{
		Render: func(c *ui.Context) { ui.DynamicOn(mounted.Get, func(*usagePageRenderer) { ctrl.render(c) }) },
		Slots: func() shell.WorkspaceSlots {
			slots := usageWorkspaceSlots(func() bool {
				mounted.Get().revision.Get()
				return ctrl.Refreshing()
			}, func() {
				ctrl.Refresh()
				ctrl.renderer.publish()
			})
			slots.HeaderKey = headerKey
			return slots
		},
		Sync: func() {
			ctrl.sync()
			mounted.Set(ctrl.renderer)
			ctrl.renderer.publish()
		},
		Close: ctrl.Close,
	}
}

func usageWorkspaceSlots(refreshing func() bool, onRefresh func()) shell.WorkspaceSlots {
	return shell.WorkspaceSlots{
		Title: func(c *ui.Context) {
			ui.Text(i18n.T(c, "usage")).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.TextColor(func() style.Color { return theme.Of(c).Foreground }))
		},
		Header: func(c *ui.Context) {
			busy := func() bool { return refreshing != nil && refreshing() }
			b := kit.IconButton(c, icons.RotateCw, i18n.T(c, "usage_refresh"), shell.HeaderButton, false).Key("usage-refresh").Disabled(busy).Style(style.Disabled(style.Opacity(0.5)))
			if onRefresh != nil {
				b.OnClick(onRefresh)
			}
		},
	}
}

// DynamicOn tracks only its key. Give each card its own binding for the
// theme and locale reads made while building its contents, not for raw size.
func usageDynamicOn[K comparable](key func() K, render func(K)) {
	ui.DynamicOn(key, func(k K) {
		ui.Dynamic(func() { render(k) })
	})
}

func (r *usagePageRenderer) render(c *ui.Context, host usagePageHost) {
	t := func(key string, args ...any) string { return i18n.T(c, key, args...) }
	st := host.State()
	// The same model or provider may appear under another project. A
	// selection belongs to the report scope, even while its tab is hidden.
	type scope struct {
		node, project, mode string
		loaded              bool
	}
	ui.Watch(func() scope {
		r.revision.Get()
		return scope{st.node, st.project, st.breakdown, st.data() != nil}
	}, func(current, old scope) {
		if tbl := &r.breakdownTbl; tbl.selected != nil && (!current.loaded || old.loaded) {
			tbl.selected.Set("")
			tbl.selection.Clear()
		}
	})
	ui.WatchFunc(r.revision.Get, func(_, _ struct{}) {
		if key := host.PendingErrorKey(); key != "" {
			kit.Toast(c, kit.Failed, t(key))
			host.ClearErrorKey()
		}
	}, nil)
	r.openInterval = func(start, end int64) {
		if st.previous != nil {
			return
		}
		host.SelectInterval(start, end)
		if st.interval {
			r.showTab(1)
		}
	}
	r.openGroup = func(field, value string) {
		if st.previous != nil {
			return
		}
		host.SelectFilter(field, value)
		r.showTab(1)
	}
	ui.Dynamic(func() {
		window := func() string { r.revision.Get(); return usageWindow(st.query) }
		kit.SettingsPage(c, "usage-scroll", usagePageContentMaxWidth, t("usage"), window, func() {
			toolbar := ui.Row().Key("usage-filters").Style(style.Width(style.Fill), style.Wrap(true), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(12))
			toolbar.Children(func() { r.renderFilters(c, host, t) })
			partial := t("usage_partial_sources")
			ui.Show(func() bool { r.revision.Get(); return st.view != nil && st.view.partial && !st.view.refreshing }, func() {
				ui.Text(partial).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).Warning }))
			})
			size := toolbar.Size()
			ui.Dynamic(func() {
				if r.tab.Get() == 1 {
					r.mountRequests(c, host, st, size, t)
					return
				}
				r.mountOverview(c, host, st, size, t)
			})
		}).TrackScroll(r.scroll)
	})
}

func (r *usagePageRenderer) mountRequests(c *ui.Context, host usagePageHost, st *usagePageState, size ui.Reader[ui.Size], t translateFunc) {
	r.renderCard(c, "usage-requests-card", func() {
		type requestKey struct {
			view               *usageViewState
			generation         uint64
			page               int
			pricing            string
			interval, projects bool
			layout             requestLayout
			day                int
		}
		usageDynamicOn(func() requestKey {
			r.revision.Get()
			layout := requestLayoutFor(size.Get().Width)
			return requestKey{st.view, st.generation, st.page, st.query.RequestPricing, st.interval, host.ProjectsEnabled(), layout, st.now().In(time.Local).YearDay()}
		}, func(k requestKey) {
			data := st.data()
			if st.previous != nil {
				data = nil
			}
			r.renderRequests(c, host, st, data, k.layout, t)
		})
	})
}

func (r *usagePageRenderer) mountOverview(c *ui.Context, host usagePageHost, st *usagePageState, size ui.Reader[ui.Size], t translateFunc) {
	usageDynamicOn(func() bool { r.revision.Get(); return st.data() != nil }, func(loaded bool) {
		if !loaded {
			r.renderCard(c, "usage-loading", func() {
				usageDynamicOn(func() *usageViewState { r.revision.Get(); return st.view }, func(*usageViewState) { renderUsageStatus(c, host, st, t) })
			})
			return
		}
		// The watch delivers a single immutable report. A change of grouping
		// does not invalidate the time series, or vice versa.
		report := func() *usageData { r.revision.Get(); return st.data() }
		series := ui.NewMemoFunc(report, sameSeries)
		groups := ui.NewMemoFunc(report, sameGroups)
		r.renderCard(c, "usage-summary", func() {
			type summaryKey struct {
				data     *usageData
				previous bool
				columns  int
				spark    bool
			}
			usageDynamicOn(func() summaryKey {
				r.revision.Get()
				width := size.Get().Width
				cols := summaryColumns(width)
				return summaryKey{series.Get(), st.previous != nil, cols, width/float32(cols) > 218}
			}, func(k summaryKey) {
				if k.data != nil {
					r.renderSummary(c, host, k.data, k.columns, k.spark, t)
				}
			})
		})
		usageDynamicOn(func() chartLayout {
			return chartLayoutFor(size.Get().Width)
		}, func(layout chartLayout) {
			r.renderCharts(c, st, series.Get, layout, t)
		})
		r.renderCard(c, "usage-breakdown-card", func() {
			type breakdownKey struct {
				mode     string
				projects bool
			}
			usageDynamicOn(func() breakdownKey {
				r.revision.Get()
				return breakdownKey{st.breakdown, host.ProjectsEnabled()}
			}, func(breakdownKey) {
				r.renderBreakdown(c, host, st, groups.Get, t)
			})
		})
	})
	r.renderCard(c, "usage-activity-card", func() {
		source := ui.NewMemoFunc(func() heatmapCache {
			r.revision.Get()
			return st.calendarSource(host.HeatmapCache())
		}, sameCalendar)
		ui.Dynamic(func() { r.renderActivity(c, source.Get(), t) })
	})
}

func renderUsageStatus(c *ui.Context, host usagePageHost, st *usagePageState, t translateFunc) {
	ui.Row().Style(style.Width(style.Fill), style.Height(160), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		switch {
		case st.view != nil && st.view.err != nil:
			ui.Text(t(errorKeyForFault(st.view.err))).Style(style.FontSize(kit.RowFont))
		case host.Refreshing() || st.view == nil || st.previous != nil:
			kit.Loader(c, 24)
		default:
			ui.Text(t("usage_empty")).Style(style.FontSize(kit.RowFont))
		}
	})
}

func (r *usagePageRenderer) renderCard(c *ui.Context, key string, body func()) {
	kit.Card(c, func() {
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(16, 0), style.Gap(12)).Children(body)
	}).Key(key)
}

func (r *usagePageRenderer) renderFilters(c *ui.Context, host usagePageHost, t translateFunc) {
	st := host.State()
	kit.Segmented(c, "usage-tabs", r.tab, []string{t("usage_overview"), t("usage_requests")}, kit.SegmentedProps{}).Label(t("usage")).OnChange(func() {
		if st.interval {
			host.SelectFilter("range", st.rangeKey)
		} else if st.query.RequestPricing != "" {
			host.SelectFilter("pricing", "")
		}
		r.showTab(r.tab.Peek())
	})
	ui.Row().Key("usage-filter-selects").Style(style.Wrap(true), style.Gap(8), style.MinWidth(0), style.MaxWidth(style.Fill)).Children(func() {
		// Inventory and asynchronous resource lists can change separately.
		// Resolve the choices once, then retain each field whose own names
		// and selection stayed the same, including an active menu press.
		type filterKey struct {
			inventory, choices             uint64
			resources                      int
			node, project, provider, model string
		}
		key := ui.NewMemo(func() filterKey {
			r.revision.Get()
			return filterKey{host.InventoryRevision(), r.choiceRevision, len(host.Resources()), st.node, st.project, st.provider, st.selectedValue("model")}
		})
		options := ui.NewMemoFunc(func() filterChoices {
			key.Get()
			return buildFilterChoices(st, host.Inventory(), host.Resources(), t)
		}, nil)
		selectField := func(field, label string, width float32, list func() []filterChoice) {
			items := ui.NewMemoFunc(list, slices.Equal)
			selected := ui.NewMemo(func() string {
				r.revision.Get()
				if field == "range" {
					return st.rangeKey
				}
				return st.selectedValue(field)
			})
			ui.Dynamic(func() {
				value, rows := selected.Get(), items.Get()
				opts := make([]kit.SelectOption, len(rows))
				for i, item := range rows {
					opts[i] = kit.SelectOption{Value: item.id, Label: item.label}
				}
				chosen := ui.NewSignal(value)
				kit.SelectField(c, "usage-filter-"+field, chosen, kit.SelectProps{Label: t(label), Options: opts}).Key(field).Style(style.Width(width), style.MinWidth(0))
				ui.Watch(chosen.Get, func(next, _ string) {
					// Watch also runs on mount. Reapplying the current range
					// would cancel a chart's drill-down interval.
					if next != value {
						host.SelectFilter(field, next)
						r.publish()
					}
				})
			})
		}
		selectField("range", "usage_range", 116, func() []filterChoice {
			ranges := make([]filterChoice, len(usageRanges))
			for i, spec := range usageRanges {
				ranges[i] = filterChoice{id: spec.key, label: t("usage_range_" + spec.key)}
			}
			return ranges
		})
		ui.Show(func() bool { r.revision.Get(); return host.ProjectsEnabled() }, func() {
			selectField("project", "usage_all_projects", 152, func() []filterChoice { return options.Get().projects })
		})
		selectField("provider", "usage_all_providers", 156, func() []filterChoice { return options.Get().providers })
		selectField("model", "usage_all_models", 168, func() []filterChoice { return options.Get().models })
	})
}

func demoControllerFor(c *ui.Context, ledger *preview.Usage, now func() time.Time) *demoUsageController {
	ctrl := &demoUsageController{}
	ctrl.reset(ledger, i18n.Match(c.Locale()), now)
	ctrl.changed = ctrl.renderer.publish
	return ctrl
}

func renderDemoUsagePage(c *ui.Context, app *shell.App) {
	type demoKey struct {
		ledger   *preview.Usage
		locale   string
		projects bool
	}
	usageDynamicOn(func() demoKey {
		if app == nil {
			return demoKey{}
		}
		app.Observe()
		return demoKey{app.DemoUsage(), i18n.Match(c.Locale()), app.ProjectsEnabled()}
	}, func(k demoKey) {
		if k.ledger == nil {
			kit.Result(c, kit.ResultProps{Icon: icons.ChartPie, Title: i18n.T(c, "usage_empty")}).Style(style.Grow(1), style.Justify(style.Center))
			return
		}
		ctrl := demoControllerFor(c, k.ledger, time.Now)
		ctrl.projectsDisabled = !k.projects
		ctrl.renderer.render(c, ctrl)
	})
}

// Keep selection attached to request identities rather than row positions.
type usageTableState struct {
	selected  *ui.Signal[int]
	selection *ui.Set[int]
	revision  string
	rowIDs    []string
}

func (s *usageTableState) syncRevision(revision string, rowIDs []string) {
	if s.selection != nil && s.revision == revision && slices.Equal(s.rowIDs, rowIDs) {
		return
	}
	retained := map[string]bool{}
	if s.selection != nil {
		for _, idx := range s.selection.PeekKeys() {
			if idx >= 0 && idx < len(s.rowIDs) {
				retained[s.rowIDs[idx]] = true
			}
		}
	}
	var indices []int
	for idx, id := range rowIDs {
		if retained[id] {
			indices = append(indices, idx)
		}
	}
	first := -1
	if len(indices) > 0 {
		first = indices[0]
	}
	s.selected = ui.NewSignal(first)
	s.selection = ui.NewSet(indices...)
	s.revision = revision
	s.rowIDs = slices.Clone(rowIDs)
}

func (s *usageTableState) render(cols []ui.TableColumn, height float32, cell func(int, int)) ui.Element {
	indices := make([]int, len(s.rowIDs))
	for i := range indices {
		indices[i] = i
	}
	// Table cells can be built later, outside the card's dynamic scope.
	grid := ui.Table(indices, func(i int) int { return i }, cols, func(row, col int) {
		ui.Dynamic(func() { cell(row, col) })
	}).Select(s.selected).SelectMany(s.selection).RowHeight(height)
	return grid.Element.Style(style.Grow(1), style.Width(style.Fill))
}
