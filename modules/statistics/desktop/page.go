package statisticsdesktop

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	usagePageContentMaxWidth float32 = 1040
	usageTableRowHeight      float32 = 36
	usageBreakdownEmptyH     float32 = 160
	usageRequestsEmptyH      float32 = 192
	usageMaxVisiblePages             = 7
)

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

// usagePageHost abstracts live vs Demo data backing for the Usage workspace UI.
type usagePageHost interface {
	State() *usagePageState
	Inventory() []usageInventorySource
	InventoryRevision() uint64
	Resources() []scopedResourceKey
	HeatmapCache() *heatmapCache
	Refreshing() bool
	PendingErrorKey() string
	ClearErrorKey()
	SelectFilter(field, value string)
	SelectBreakdown(mode string)
	SelectInterval(start, end int64)
	TurnPage(page int)
	Refresh()
	WriteClipboard(text string) bool
	ProjectsEnabled() bool
}

type cachedSummary struct {
	data  *usageData
	value overviewSummary
}

type cachedTrend struct {
	data   *usageData
	unit   string
	offset int32
	locale string
	value  trendData
}

type cachedHeatmap struct {
	data   *usageData
	heat   *heatmapCache
	locale string
	valid  bool
	value  heatmapGrid
}

type cachedBreakdown struct {
	data   *usageData
	mode   string
	invRev uint64
	locale string
	rows   []breakdownItem
	notes  bool
}

type cachedRequests struct {
	data   *usageData
	locale string
	day    int
	year   int
	rows   []requestRowView
	rowIDs []string
}

type usagePageRenderer struct {
	tab, metric  int
	openInterval func(startMs, endMs int64)
	openGroup    func(field, value string)
	scroll       ui.ScrollState
	breakdownTbl usageTableState
	requestsTbl  usageTableState
	contentWidth float32
	summaryCache cachedSummary
	trendCache   cachedTrend
	heatCache    cachedHeatmap
	breakCache   cachedBreakdown
	reqCache     cachedRequests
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

func usageWindow(q protocol.UsageQuery) string {
	start, end := shiftedUTC(q.StartMs, q.UtcOffsetMinutes), shiftedUTC(q.EndMs, q.UtcOffsetMinutes)
	var dates string
	if start.Hour() == 0 && start.Minute() == 0 && end.Hour() == 0 && end.Minute() == 0 {
		dates = start.Format("2006/01/02") + " — " + end.Add(-time.Millisecond).Format("2006/01/02")
	} else {
		dates = start.Format("01/02 15:04") + " — " + end.Format("01/02 15:04")
	}
	offset, sign := q.UtcOffsetMinutes, "+"
	if offset < 0 {
		offset, sign = -offset, "-"
	}
	return fmt.Sprintf("%s   UTC%s%02d:%02d", dates, sign, offset/60, offset%60)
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

func tokenLabelText(t translateFunc, value string, ok bool, partial bool) string {
	if !ok {
		return t("composer_metric_unknown")
	}
	if partial {
		return t("usage_token_subtotal", "value", value)
	}
	return value
}

func (r *usagePageRenderer) summaryFor(data *usageData) overviewSummary {
	if r.summaryCache.data == data {
		return r.summaryCache.value
	}
	v := computeOverview(data.totals)
	r.summaryCache = cachedSummary{data: data, value: v}
	return v
}

func (r *usagePageRenderer) trendFor(data *usageData, unit, locale string, t translateFunc) trendData {
	offset := data.query.UtcOffsetMinutes
	if r.trendCache.data == data && r.trendCache.unit == unit && r.trendCache.offset == offset && r.trendCache.locale == locale {
		return r.trendCache.value
	}
	v := buildTrend(data.days, data.recent, unit, offset, t)
	r.trendCache = cachedTrend{data: data, unit: unit, offset: offset, locale: locale, value: v}
	return v
}

func (r *usagePageRenderer) breakdownFor(data *usageData, mode string, inv []usageInventorySource, invRev uint64, locale string, t translateFunc) ([]breakdownItem, bool) {
	if r.breakCache.data == data && r.breakCache.mode == mode && r.breakCache.invRev == invRev && r.breakCache.locale == locale {
		return r.breakCache.rows, r.breakCache.notes
	}
	names := buildCatalogNames(inv, data.node)
	rows := buildBreakdown(data.groups, mode, names, t)
	notes := breakdownAnnotated(rows)
	r.breakCache = cachedBreakdown{data: data, mode: mode, invRev: invRev, locale: locale, rows: rows, notes: notes}
	return rows, notes
}

func (r *usagePageRenderer) requestsFor(data *usageData, now time.Time, locale string, t translateFunc) ([]requestRowView, []string) {
	localNow := now.In(time.Local)
	if r.reqCache.data == data && r.reqCache.locale == locale && r.reqCache.year == localNow.Year() && r.reqCache.day == localNow.YearDay() {
		return r.reqCache.rows, r.reqCache.rowIDs
	}
	rows := formatRequestRows(data.requests.Items, t, now, time.Local)
	rowIDs := make([]string, len(rows))
	for i, rv := range rows {
		rowIDs[i] = rv.id
	}
	r.reqCache = cachedRequests{data: data, locale: locale, year: localNow.Year(), day: localNow.YearDay(), rows: rows, rowIDs: rowIDs}
	return rows, rowIDs
}

// demoUsageController serves DemoUsage in memory without contacting any Node,
// resetting cleanly whenever the Demo ledger or locale changes.
type demoUsageController struct {
	ledger           *preview.Usage
	locale           string
	node             protocol.NodeID
	state            *usagePageState
	inventory        []usageInventorySource
	resources        []scopedResourceKey
	heat             *heatmapCache
	errorKey         string
	projectsDisabled bool
	renderer         *usagePageRenderer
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

func (d *demoUsageController) reset(ledger *preview.Usage, locale string, now func() time.Time) {
	d.ledger = ledger
	d.locale = locale
	d.heat = nil
	d.errorKey = ""
	d.renderer = newUsagePageRenderer()
	var node protocol.NodeID
	node[0] = 0xde
	d.node = node
	d.state = newUsagePageState(node, now)
	if ledger == nil {
		d.inventory = nil
		d.resources = nil
		return
	}
	projects, providers := ledger.Inventory()
	d.inventory = []usageInventorySource{{
		node:      nodeHex(node),
		label:     i18n.In(locale, "local_host_name"),
		projects:  projects,
		providers: providers,
	}}
	d.reload()
}

func (d *demoUsageController) reload() {
	if d.ledger == nil {
		return
	}
	gen := d.state.nextGeneration()
	d.heat = nil
	report, err := d.ledger.Report(d.node, d.state.query)
	if err != nil {
		fault := usageReadFault(err)
		d.state.accept(usageViewState{err: fault}, gen)
		d.errorKey = errorKeyForFault(fault)
		return
	}
	d.errorKey = ""
	d.state.accept(usageViewState{
		report:         reportToUsageData(report),
		connected:      true,
		resourceCursor: singleReportCursor(report),
	}, gen)

	// Load filter choice resources over the same window without provider/model filters.
	choiceQuery := d.state.query
	choiceQuery.Providers = []protocol.ProviderID{}
	choiceQuery.Models = []string{}
	choiceQuery.Before = nil
	choiceQuery.RequestPricing = ""
	if resReport, rerr := d.ledger.Report(d.node, choiceQuery); rerr == nil {
		d.resources = make([]scopedResourceKey, len(resReport.Resources))
		for i, k := range resReport.Resources {
			d.resources[i] = scopedResourceKey{node: nodeHex(d.node), key: k}
		}
	}
	d.loadHeatmap()
}

func (d *demoUsageController) loadHeatmap() {
	if d.ledger == nil || d.state.view == nil || d.state.view.report == nil {
		return
	}
	q := d.state.annualHeatmapQuery()
	if q.StartMs == d.state.query.StartMs && q.EndMs == d.state.query.EndMs {
		d.heat = newAnnualHeatmapCache(q, d.state.resourceCursor(), d.state.view.report.days)
		return
	}
	report, err := d.ledger.Report(d.node, q)
	if err != nil {
		return
	}
	d.heat = newAnnualHeatmapCache(q, d.state.resourceCursor(), report.Days)
}

func (d *demoUsageController) State() *usagePageState            { return d.state }
func (d *demoUsageController) Inventory() []usageInventorySource { return d.inventory }
func (d *demoUsageController) InventoryRevision() uint64         { return 1 }
func (d *demoUsageController) Resources() []scopedResourceKey    { return d.resources }
func (d *demoUsageController) HeatmapCache() *heatmapCache       { return d.heat }
func (d *demoUsageController) Refreshing() bool                  { return false }
func (d *demoUsageController) PendingErrorKey() string           { return d.errorKey }
func (d *demoUsageController) ClearErrorKey()                    { d.errorKey = "" }
func (d *demoUsageController) WriteClipboard(string) bool        { return false }
func (d *demoUsageController) ProjectsEnabled() bool             { return !d.projectsDisabled }

func (d *demoUsageController) SelectFilter(field, value string) {
	if d.state.selectFilter(field, value) {
		d.reload()
	}
}

func (d *demoUsageController) SelectInterval(start, end int64) {
	if d.state.setInterval(start, end) {
		d.reload()
	}
}

func (c *liveUsageController) SelectInterval(start, end int64) {
	if c.state.setInterval(start, end) {
		c.observe()
	}
}

func (d *demoUsageController) SelectBreakdown(mode string) {
	if d.state.selectBreakdown(mode) {
		d.reload()
	}
}

func (d *demoUsageController) TurnPage(page int) {
	if d.state.turnPage(page) {
		d.reload()
	}
}

func (d *demoUsageController) Refresh() {
	d.state.advance()
	d.state.resetPagination()
	d.reload()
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
