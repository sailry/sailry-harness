package statisticsdesktop

import (
	"fmt"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	usagePageContentMaxWidth float32 = 1040
	usageTableRowHeight      float32 = 36
	usageBreakdownEmptyH     float32 = 160
	usageRequestsEmptyH      float32 = 192
	usageMaxVisiblePages             = 7
)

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
	changed          func()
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
	if d.changed != nil {
		defer d.changed()
	}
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

type usagePageRenderer struct {
	usagePresentation
	choiceRevision uint64
	openInterval   func(startMs, endMs int64)
	openGroup      func(field, value string)

	breakdownTbl usageTableState
	requestsTbl  usageTableState
	contentWidth float32
	summaryCache cachedSummary
	trendCache   cachedTrend
	heatCache    cachedHeatmap
	breakCache   cachedBreakdown
	reqCache     cachedRequests
}
