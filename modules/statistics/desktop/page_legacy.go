//go:build !mygo1

package statisticsdesktop

import (
	"slices"
	"time"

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
	tab, metric int
	scroll      ui.ScrollState
}

type usageTableState struct {
	list      ui.ListState
	selected  int
	selection ui.Selection[int]
	revision  string
	rowIDs    []string
}

func (s *usageTableState) syncRevision(revision string, rowIDs []string) {
	if s.revision == revision && slices.Equal(s.rowIDs, rowIDs) {
		return
	}
	retained := map[string]struct{}{}
	for idx := range s.selection.All() {
		if idx >= 0 && idx < len(s.rowIDs) {
			retained[s.rowIDs[idx]] = struct{}{}
		}
	}
	s.selected = -1
	s.selection.Clear()
	for idx, id := range rowIDs {
		if _, ok := retained[id]; ok {
			s.selection.Add(idx)
			if s.selected < 0 {
				s.selected = idx
			}
		}
	}
	s.list = ui.ListState{Columns: s.list.Columns}
	s.revision = revision
	s.rowIDs = slices.Clone(rowIDs)
}

func newUsagePageRenderer() *usagePageRenderer {
	return &usagePageRenderer{
		breakdownTbl: usageTableState{selected: -1},
		requestsTbl:  usageTableState{selected: -1},
	}
}

func usageWorkspaceSlots(refreshing func() bool, onRefresh func()) shell.WorkspaceSlots {
	return shell.WorkspaceSlots{
		Title: func(c *ui.Context) {
			ui.Text(c, i18n.T(c, "usage")).FontSize(kit.RowFont).SingleLine().Shrink(1).TextColor(theme.Of(c).Foreground)
		},
		Header: func(c *ui.Context) {
			busy := refreshing != nil && refreshing()
			b := kit.IconButton(c.Key("usage-refresh"), icons.RotateCw, i18n.T(c, "usage_refresh"), shell.HeaderButton, false).Disabled(busy)
			if busy {
				b.Opacity(0.5)
			}
			b.OnClick(func() {
				if onRefresh != nil {
					onRefresh()
				}
			})
		},
	}
}

func (r *usagePageRenderer) render(c *ui.Context, host usagePageHost) {
	t := func(key string, args ...any) string { return i18n.T(c, key, args...) }
	errKey := host.PendingErrorKey()
	if errKey != "" {
		kit.Toast(c, kit.Failed, t(errKey))
		host.ClearErrorKey()
	}

	st := host.State()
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
	kit.SettingsPage(c, "usage-scroll", usagePageContentMaxWidth, t("usage"), usageWindow(st.query), func() {
		r.renderFilters(c, host, t)
		data := st.data()
		if st.view != nil && st.view.partial && !st.view.refreshing {
			ui.Text(c, t("usage_partial_sources")).FontSize(kit.RowFont).TextColor(theme.Of(c).Warning)
		}
		if r.tab == 1 {
			if st.previous != nil {
				data = nil // Never label the previous page as the newly selected one.
			}
			r.renderCard(c, "usage-requests-card", func() { r.renderRequests(c, host, st, data, t) })
			return
		}
		if data == nil {
			r.renderCard(c, "usage-loading", func() { renderUsageStatus(c, host, st, t) })
		} else {
			r.renderCard(c, "usage-summary", func() { r.renderSummary(c, host, data, t) })
			r.renderCharts(c, st, data, t)
			r.renderCard(c, "usage-breakdown-card", func() { r.renderBreakdown(c, host, st, data, t) })
		}
		r.renderCard(c, "usage-activity-card", func() { r.renderActivity(c, host, st, data, t) })
	}).TrackScroll(&r.scroll)
}

func renderUsageStatus(c *ui.Context, host usagePageHost, st *usagePageState, t translateFunc) {
	ui.Row(c).FillWidth().Height(160).Center().Children(func() {
		switch {
		case st.view != nil && st.view.err != nil:
			ui.Text(c, t(errorKeyForFault(st.view.err))).FontSize(kit.RowFont)
		case host.Refreshing() || st.view == nil || st.previous != nil:
			kit.Loader(c, 24)
		default:
			ui.Text(c, t("usage_empty")).FontSize(kit.RowFont)
		}
	})
}

func (r *usagePageRenderer) renderCard(c *ui.Context, key string, body func()) {
	kit.Card(c.Key(key), func() {
		ui.Column(c).FillWidth().MinWidth(0).Padding(16, 0).Gap(12).Children(body)
	})
}

func (r *usagePageRenderer) showTab(tab int) {
	r.tab = tab
	r.scroll.X, r.scroll.Y = 0, 0
}

func (r *usagePageRenderer) renderFilters(c *ui.Context, host usagePageHost, t translateFunc) {
	st := host.State()
	opts := buildFilterChoices(st, host.Inventory(), host.Resources(), t)
	toolbar := ui.Row(c.Key("usage-filters")).FillWidth().Wrap().Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(12)
	if width := toolbar.LayoutBounds().W; width > 0 {
		r.contentWidth = width
	} else if w, _ := c.Size(); w > 48 {
		r.contentWidth = min(w, usagePageContentMaxWidth) - 48
	}
	toolbar.Children(func() {
		idx := r.tab
		if kit.Segmented(c, "usage-tabs", &idx, []string{t("usage_overview"), t("usage_requests")}, kit.SegmentedProps{}).Label(t("usage")).Changed() {
			r.showTab(idx)
			if st.interval {
				host.SelectFilter("range", st.rangeKey)
			} else if st.query.RequestPricing != "" {
				host.SelectFilter("pricing", "")
			}
		}
		ui.Row(c.Key("usage-filter-selects")).Wrap().Gap(8).MinWidth(0).MaxWidthPercent(100).Children(func() {
			selectField := func(field, label, value string, items []filterChoice, width float32) {
				options := make([]kit.SelectOption, len(items))
				for i, item := range items {
					options[i] = kit.SelectOption{Value: item.id, Label: item.label}
				}
				el, changed := kit.SelectField(c.Key(field), "usage-filter-"+field, &value, kit.SelectProps{Label: t(label), Options: options})
				el.Width(width).MinWidth(0)
				if changed {
					host.SelectFilter(field, value)
				}
			}
			ranges := make([]filterChoice, len(usageRanges))
			for i, spec := range usageRanges {
				ranges[i] = filterChoice{id: spec.key, label: t("usage_range_" + spec.key)}
			}
			selectField("range", "usage_range", st.rangeKey, ranges, 116)
			if host.ProjectsEnabled() {
				selectField("project", "usage_all_projects", st.project, opts.projects, 152)
			}
			selectField("provider", "usage_all_providers", st.provider, opts.providers, 156)
			selectField("model", "usage_all_models", st.selectedValue("model"), opts.models, 168)
		})
	})
}

type demoControllerKey struct{}

func demoControllerFor(c *ui.Context, ledger *preview.Usage, now func() time.Time) *demoUsageController {
	ptr := ui.Local(c.Root(), demoControllerKey{}, func() *demoUsageController {
		return &demoUsageController{renderer: newUsagePageRenderer()}
	})
	ctrl := *ptr
	locale := i18n.Match(c.Locale())
	if ctrl.ledger != ledger || ctrl.locale != locale {
		ctrl.reset(ledger, locale, now)
	}
	return ctrl
}

func renderDemoUsagePage(c *ui.Context, app *shell.App) {
	ledger := app.DemoUsage()
	if ledger == nil {
		kit.Result(c, kit.ResultProps{
			Icon:  icons.ChartPie,
			Title: i18n.T(c, "usage_empty"),
		}).Grow(1).Justify(ui.Center)
		return
	}
	ctrl := demoControllerFor(c, ledger, time.Now)
	ctrl.projectsDisabled = app != nil && !app.ProjectsEnabled()
	ctrl.renderer.render(c, ctrl)
}

func bindUsagePage(window shell.WindowContext) shell.WindowBinding {
	services, ok := viewapi.WindowServices(window.Context)
	if !ok {
		return shell.WindowBinding{}
	}
	ctrl := newLiveUsageController(window, services, time.Now)
	return shell.WindowBinding{
		Render: ctrl.render,
		Slots: func() shell.WorkspaceSlots {
			return usageWorkspaceSlots(ctrl.Refreshing, ctrl.Refresh)
		},
		Sync:  ctrl.sync,
		Close: ctrl.Close,
	}
}
