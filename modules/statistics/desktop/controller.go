package statisticsdesktop

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type pendingOverviewUpdate struct {
	generation uint64
	overview   viewapi.UsageOverview
	err        error
}

type pendingChoiceUpdate struct {
	generation uint64
	cursor     string
	node       string
	resources  []protocol.UsageKey
}

type pendingHeatUpdate struct {
	request uint64
	cache   *heatmapCache
}

// liveUsageController manages WatchOverview subscriptions, choice/heatmap reads,
// Demo mode switching, and strict cancellation/cleanup for one window's Usage page.
type liveUsageController struct {
	ctx             context.Context
	cancel          context.CancelFunc
	services        viewapi.Services
	visible         func() bool
	projectsEnabled bool
	now             func() time.Time
	unsubChange     func()

	// UI-thread-owned presentation state.
	active          bool
	demoInitialized bool
	demoOn          bool
	demoRev         uint64
	sources         []viewapi.UsageSource
	state           *usagePageState
	inventory       []usageInventorySource
	invRev          uint64
	resources       []scopedResourceKey
	choiceCursor    string
	heat            *heatmapCache
	heatScope       annualHeatmapScope
	heatCursor      string
	heatRequest     uint64
	errorKey        string
	lastToastKey    string
	renderer        *usagePageRenderer

	// Watch and background read ownership.
	watch       viewapi.UsageWatch
	watchCtx    context.Context
	watchCancel context.CancelFunc
	heatCancel  context.CancelFunc

	// Cross-goroutine inbox guarded by mu; drained on UI thread in sync/render.
	mu             sync.Mutex
	closed         bool
	changeDirty    bool
	pendingView    *pendingOverviewUpdate
	pendingChoices []pendingChoiceUpdate
	pendingHeat    *pendingHeatUpdate
	wg             sync.WaitGroup
}

func newLiveUsageController(window shell.WindowContext, services viewapi.Services, now func() time.Time) *liveUsageController {
	if now == nil {
		now = time.Now
	}
	parent := window.Context
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	c := &liveUsageController{
		ctx:             ctx,
		cancel:          cancel,
		services:        services,
		visible:         window.Visible,
		projectsEnabled: window.ProjectsEnabled,
		now:             now,
		unsubChange:     func() {},
		state:           newUsagePageState(services.Node, now),
		renderer:        newUsagePageRenderer(),
	}
	if services.OnChange != nil {
		c.unsubChange = services.OnChange(func() {
			c.mu.Lock()
			if c.closed {
				c.mu.Unlock()
				return
			}
			c.changeDirty = true
			c.mu.Unlock()
			c.wake()
		})
	}
	return c
}

func (c *liveUsageController) ProjectsEnabled() bool { return c.projectsEnabled }

func (c *liveUsageController) wake() {
	if c.services.Wake != nil {
		c.services.Wake()
	}
}

func (c *liveUsageController) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *liveUsageController) isVisible() bool {
	if c.visible == nil {
		return true
	}
	return c.visible()
}

func (c *liveUsageController) sync() {
	if c.isClosed() {
		return
	}
	c.drainPending()

	visible := c.isVisible()
	usageSvc := c.services.Usage
	if usageSvc == nil {
		return
	}

	var (
		sample *viewapi.UsageSample
		isDemo bool
	)
	if usageSvc.Sample != nil {
		sample, isDemo = usageSvc.Sample()
	}
	var sampleRev uint64
	if sample != nil {
		sampleRev = sample.Revision
	}

	demoChanged := !c.demoInitialized || c.demoOn != isDemo || (isDemo && c.demoRev != sampleRev)
	if demoChanged {
		c.demoInitialized = true
		c.demoOn = isDemo
		c.demoRev = sampleRev
		c.stopWatchAndReads()
		c.resetStateForLedgerChange()
		c.refreshSourcesAndInventory()
		if visible {
			c.active = true
			c.observe()
		} else {
			c.active = false
		}
		return
	}

	if !visible {
		if c.active {
			// Page became hidden: unsubscribe WatchOverview and cancel in-flight reads immediately.
			c.active = false
			c.stopWatchAndReads()
		}
		return
	}

	if !c.active {
		c.active = true
		c.refreshSourcesAndInventory()
		c.observe()
		return
	}

	// While active, react to node/peer/inventory changes from OnChange.
	c.mu.Lock()
	dirty := c.changeDirty
	c.changeDirty = false
	c.mu.Unlock()
	if dirty {
		sourcesChanged := c.refreshSourcesAndInventory()
		if sourcesChanged {
			c.observe()
		}
	}
}

func (c *liveUsageController) resetStateForLedgerChange() {
	c.state = newUsagePageState(c.services.Node, c.now)
	c.inventory = nil
	c.invRev++
	c.resources = nil
	c.choiceCursor = ""
	c.heat = nil
	c.heatScope = annualHeatmapScope{}
	c.errorKey = ""
	c.lastToastKey = ""
	c.renderer = newUsagePageRenderer()
	c.mu.Lock()
	c.pendingView = nil
	c.pendingChoices = nil
	c.pendingHeat = nil
	c.changeDirty = false
	c.mu.Unlock()
}

func (c *liveUsageController) nodeLabel(id protocol.NodeID) string {
	if c.services.NodeLabel != nil {
		if label := c.services.NodeLabel(id); label != "" {
			return label
		}
	}
	return shortPrefix(nodeHex(id))
}

func (c *liveUsageController) refreshSourcesAndInventory() bool {
	usageSvc := c.services.Usage
	if usageSvc == nil {
		return false
	}
	var nextSources []viewapi.UsageSource
	if usageSvc.Sources != nil {
		nextSources = usageSvc.Sources()
	}
	if len(nextSources) == 0 && c.services.Node != (protocol.NodeID{}) {
		nextSources = []viewapi.UsageSource{{ID: c.services.Node, Label: c.nodeLabel(c.services.Node), Local: true}}
	}

	sourcesChanged := len(nextSources) != len(c.sources)
	if !sourcesChanged {
		for i := range nextSources {
			if nextSources[i].ID != c.sources[i].ID {
				sourcesChanged = true
				break
			}
		}
	}
	c.sources = nextSources

	if sourcesChanged {
		validNodes := make(map[string]bool, len(nextSources))
		for _, s := range nextSources {
			validNodes[nodeHex(s.ID)] = true
		}
		c.resources = slices.DeleteFunc(c.resources, func(rk scopedResourceKey) bool {
			return !validNodes[rk.node]
		})
	}

	if usageSvc.Inventory != nil {
		nextInv := make([]usageInventorySource, 0, len(nextSources))
		for _, src := range nextSources {
			if inv, ok := usageSvc.Inventory(src.ID); ok {
				label := inv.Label
				if label == "" {
					label = src.Label
				}
				if label == "" {
					label = c.nodeLabel(src.ID)
				}
				nextInv = append(nextInv, usageInventorySource{
					node:      nodeHex(src.ID),
					label:     label,
					projects:  inv.Projects,
					providers: inv.Providers,
				})
			}
		}
		if !slices.EqualFunc(c.inventory, nextInv, sameUsageInventory) {
			// The service may edit a previously delivered slice in place.
			// Own only the fields used by filter choices and breakdown names.
			for i := range nextInv {
				src := &nextInv[i]
				projects := make([]protocol.Project, len(src.projects))
				for j, p := range src.projects {
					projects[j] = protocol.Project{ID: p.ID, Name: p.Name}
				}
				providers := make([]protocol.ConversationProvider, len(src.providers))
				for j, p := range src.providers {
					models := make([]protocol.ConversationModel, len(p.Models))
					for k, m := range p.Models {
						models[k].ID = m.ID
					}
					providers[j] = protocol.ConversationProvider{ID: p.ID, Name: p.Name, Models: models}
				}
				src.projects, src.providers = projects, providers
			}
			c.inventory = nextInv
			c.invRev++
		}
	}
	return sourcesChanged
}

// A window change also fires for unrelated provider and project updates.
// These do not change the Usage page's inventory.
func sameUsageInventory(a, b usageInventorySource) bool {
	return a.node == b.node && a.label == b.label &&
		slices.EqualFunc(a.projects, b.projects, func(x, y protocol.Project) bool {
			return x.ID == y.ID && x.Name == y.Name
		}) &&
		slices.EqualFunc(a.providers, b.providers, func(x, y protocol.ConversationProvider) bool {
			return x.ID == y.ID && x.Name == y.Name && slices.EqualFunc(x.Models, y.Models, func(m, n protocol.ConversationModel) bool {
				return m.ID == n.ID
			})
		})
}

func (c *liveUsageController) stopWatchAndReads() {
	c.stopWatch()
	c.stopHeatmapRead()
}

func (c *liveUsageController) stopHeatmapRead() {
	if c.heatCancel != nil {
		c.heatCancel()
		c.heatCancel = nil
		c.heatRequest++
	}
}

func (c *liveUsageController) stopWatch() {
	watch := c.watch
	c.watch = viewapi.UsageWatch{}
	c.watchCtx = nil
	watchCancel := c.watchCancel
	c.watchCancel = nil

	if watchCancel != nil {
		watchCancel()
	}
	if watch.Close != nil {
		watch.Close()
	}
}

func (c *liveUsageController) observe() {
	c.stopWatch()
	c.syncHeatmapScope()
	if c.isClosed() || !c.active || c.services.Usage == nil || c.services.Usage.WatchOverview == nil {
		return
	}

	gen := c.state.nextGeneration()
	c.choiceCursor = ""
	c.resources = nil
	c.errorKey = ""
	c.lastToastKey = ""

	c.mu.Lock()
	c.pendingView = nil
	c.pendingChoices = nil
	c.mu.Unlock()

	readCtx, readCancel := context.WithCancel(c.ctx)
	c.watchCtx = readCtx
	c.watchCancel = readCancel

	c.loadChoices(readCtx, gen, "")

	var target protocol.NodeID
	if !c.state.allNodes() {
		if id, ok := parseNodeHex(c.state.node); ok {
			target = id
		}
	}
	query := cloneUsageQuery(c.state.query)
	watch, err := c.services.Usage.WatchOverview(readCtx, target, query, func(ov viewapi.UsageOverview, err error) {
		c.mu.Lock()
		if c.closed || readCtx.Err() != nil {
			c.mu.Unlock()
			return
		}
		c.pendingView = &pendingOverviewUpdate{
			generation: gen,
			overview:   ov,
			err:        err,
		}
		c.mu.Unlock()
		c.wake()
	})
	if err != nil {
		c.watchFailed(err)
		return
	}
	c.watch = watch
}

func (c *liveUsageController) drainPending() {
	c.mu.Lock()
	pv := c.pendingView
	c.pendingView = nil
	pcs := c.pendingChoices
	c.pendingChoices = nil
	ph := c.pendingHeat
	c.pendingHeat = nil
	c.mu.Unlock()

	if pv != nil {
		c.applyOverviewUpdate(*pv)
	}
	for _, pc := range pcs {
		if pc.generation != c.state.generation || pc.cursor != c.choiceCursor {
			continue
		}
		c.resources = slices.DeleteFunc(c.resources, func(rk scopedResourceKey) bool {
			return rk.node == pc.node
		})
		// A watch can replace the available models without changing their count.
		c.renderer.choiceRevision++
		for _, k := range pc.resources {
			c.resources = append(c.resources, scopedResourceKey{node: pc.node, key: k})
		}
	}
	if ph != nil && ph.request == c.heatRequest {
		c.stopHeatmapRead()
		c.heat = ph.cache
	}
}

func (c *liveUsageController) applyOverviewUpdate(u pendingOverviewUpdate) {
	if u.generation != c.state.generation {
		return
	}
	if u.err != nil {
		if c.ctx.Err() == nil {
			c.watchFailed(u.err)
		}
		return
	}
	viewState := projectOverview(u.overview, c.state)
	if !c.state.accept(viewState, u.generation) {
		return
	}
	if c.state.advance() {
		c.state.resetPagination()
		c.state.view = nil
		c.observe()
		return
	}
	if viewState.err != nil {
		c.reportErrorKey(errorKeyForFault(viewState.err))
	} else {
		c.errorKey = ""
		c.lastToastKey = ""
	}
	cursor := c.state.resourceCursor()
	if viewState.report != nil && c.choiceCursor != cursor {
		c.choiceCursor = cursor
		if c.watchCtx != nil {
			c.loadChoices(c.watchCtx, u.generation, cursor)
		}
	}
	// A fresh watch may first emit an empty snapshot or a subset of the
	// nodes, before any have started refreshing. Neither is a new year.
	revoked := isRevokedFault(viewState.err) || slices.ContainsFunc(u.overview.Sources, func(src viewapi.UsageNodeSource) bool {
		return isRevokedFault(src.View.Error)
	})
	if revoked || viewState.err != nil && !viewState.refreshing {
		c.stopHeatmapRead()
		c.heat = nil
	} else if !viewState.refreshing && !viewState.partial && viewState.report != nil {
		c.loadHeatmap(u.generation)
	}
}

func (c *liveUsageController) watchFailed(err error) {
	fault := usageReadFault(err)
	c.state.accept(usageViewState{err: fault}, c.state.generation)
	if isRevokedFault(fault) {
		c.stopHeatmapRead()
		c.heat = nil
	}
	c.reportErrorKey(errorKeyForFault(fault))
}

func (c *liveUsageController) reportErrorKey(key string) {
	if key == "" {
		return
	}
	if c.lastToastKey != key {
		c.errorKey = key
		c.lastToastKey = key
	}
}

func (c *liveUsageController) loadChoices(parent context.Context, gen uint64, cursor string) {
	usageSvc := c.services.Usage
	if usageSvc == nil || usageSvc.ReadUsage == nil || len(c.sources) == 0 {
		return
	}
	choiceQuery := cloneUsageQuery(c.state.query)
	choiceQuery.Providers = []protocol.ProviderID{}
	choiceQuery.Models = []string{}
	choiceQuery.Before = nil
	choiceQuery.RequestPricing = ""
	all := c.state.allNodes()
	selectedNode := c.state.node

	for _, src := range c.sources {
		nodeStr := nodeHex(src.ID)
		if !all && nodeStr != selectedNode {
			continue
		}
		target := src.ID
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			report, err := usageSvc.ReadUsage(parent, target, choiceQuery)
			if err != nil || parent.Err() != nil {
				return
			}
			c.mu.Lock()
			if c.closed {
				c.mu.Unlock()
				return
			}
			c.pendingChoices = append(c.pendingChoices, pendingChoiceUpdate{
				generation: gen,
				cursor:     cursor,
				node:       nodeStr,
				resources:  report.Resources,
			})
			c.mu.Unlock()
			c.wake()
		}()
	}
}

func (c *liveUsageController) syncHeatmapScope() {
	next := annualHeatmapScope{query: c.state.annualHeatmapQuery()}
	for _, src := range c.sources {
		if c.state.allNodes() || nodeHex(src.ID) == c.state.node {
			next.nodes = append(next.nodes, src.ID)
		}
	}
	if !c.heatScope.equal(next) {
		c.stopHeatmapRead()
		c.heatScope = next
		c.heat = nil
	}
}

func (c *liveUsageController) loadHeatmap(gen uint64) {
	if gen != c.state.generation || c.state.view == nil || c.state.view.report == nil || !c.active {
		return
	}
	cursor := c.state.resourceCursor()
	heatQuery, nodes := c.heatScope.query, c.heatScope.nodes
	if c.heatCancel != nil && c.heatCursor != cursor {
		c.stopHeatmapRead()
	}
	if c.heat != nil && c.heat.cursor == cursor {
		return
	}
	// The 1y overview already supplies the daily buckets, including per-model
	// values. Keep it available when the user switches to a shorter range.
	if c.state.query.StartMs == heatQuery.StartMs && c.state.query.EndMs == heatQuery.EndMs {
		c.stopHeatmapRead()
		c.heat = newAnnualHeatmapCache(heatQuery, cursor, c.state.view.report.days)
		return
	}
	usageSvc := c.services.Usage
	if c.heatCancel != nil || len(nodes) == 0 || usageSvc == nil || usageSvc.ReadUsage == nil {
		return
	}

	// The watch is replaced on range/page changes, but an in-flight year read
	// is still valid. Its own lifetime ends on scope or cursor change, hide or close.
	hCtx, hCancel := context.WithCancel(c.ctx)
	c.heatCancel = hCancel
	c.heatCursor = cursor
	c.heatRequest++
	reqID := c.heatRequest

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		var wg sync.WaitGroup
		lists := make([][]protocol.UsagePoint, len(nodes))
		errs := make([]error, len(nodes))
		for i, target := range nodes {
			wg.Go(func() {
				report, err := usageSvc.ReadUsage(hCtx, target, heatQuery)
				lists[i], errs[i] = report.Days, err
			})
		}
		wg.Wait()
		if hCtx.Err() != nil {
			return
		}
		// Never present an incomplete set of Nodes as an annual total.
		var cache *heatmapCache
		if !slices.ContainsFunc(errs, func(err error) bool { return err != nil }) {
			cache = newAnnualHeatmapCache(heatQuery, cursor, mergeDays(lists))
		}
		c.mu.Lock()
		if c.closed || hCtx.Err() != nil {
			c.mu.Unlock()
			return
		}
		c.pendingHeat = &pendingHeatUpdate{request: reqID, cache: cache}
		c.mu.Unlock()
		c.wake()
	}()
}

func (c *liveUsageController) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()

	c.active = false
	if c.unsubChange != nil {
		c.unsubChange()
		c.unsubChange = nil
	}
	c.stopWatchAndReads()
	c.cancel()
}

func (c *liveUsageController) wait() {
	c.wg.Wait()
}

// usagePageHost implementation.
func (c *liveUsageController) State() *usagePageState            { return c.state }
func (c *liveUsageController) Inventory() []usageInventorySource { return c.inventory }
func (c *liveUsageController) InventoryRevision() uint64         { return c.invRev }
func (c *liveUsageController) Resources() []scopedResourceKey    { return c.resources }
func (c *liveUsageController) HeatmapCache() *heatmapCache       { return c.heat }
func (c *liveUsageController) PendingErrorKey() string           { return c.errorKey }
func (c *liveUsageController) ClearErrorKey()                    { c.errorKey = "" }

func (c *liveUsageController) Refreshing() bool {
	return c.state.view != nil && c.state.view.refreshing
}

func (c *liveUsageController) SelectFilter(field, value string) {
	if c.state.selectFilter(field, value) {
		c.observe()
	}
}

func (c *liveUsageController) SelectBreakdown(mode string) {
	if c.state.selectBreakdown(mode) {
		c.observe()
	}
}

func (c *liveUsageController) TurnPage(page int) {
	if c.state.turnPage(page) {
		c.observe()
	}
}

func (c *liveUsageController) Refresh() {
	moved := c.state.advance()
	if moved || c.state.page != 1 || c.lastToastKey != "" || c.watch.Refresh == nil {
		c.state.resetPagination()
		c.state.view = nil
		c.observe()
		return
	}
	refresh := c.watch.Refresh
	watchCtx := c.watchCtx
	if watchCtx == nil {
		watchCtx = c.ctx
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		_ = refresh(watchCtx)
	}()
}

func (c *liveUsageController) WriteClipboard(text string) bool {
	if c.services.WriteClipboard != nil {
		return c.services.WriteClipboard(text) == nil
	}
	return false
}

func (c *liveUsageController) render(uiCtx *ui.Context) {
	c.drainPending()
	c.renderer.render(uiCtx, c)
}

func projectOverview(ov viewapi.UsageOverview, st *usagePageState) usageViewState {
	var (
		connected   bool
		refreshing  bool
		firstErr    *protocol.Fault
		cursorParts = make([]string, 0, len(ov.Sources))
	)
	for _, src := range ov.Sources {
		if src.View.Connected {
			connected = true
		}
		if src.View.Refreshing {
			refreshing = true
		}
		if firstErr == nil && src.View.Error != nil {
			firstErr = src.View.Error
		}
		cur := ""
		if src.View.Report != nil {
			cur = strconv.FormatUint(src.View.Report.Cursor, 10)
		}
		cursorParts = append(cursorParts, nodeHex(src.Node)+":"+cur)
	}

	failure := ov.Error
	if failure == nil && ov.Summary == nil && !refreshing {
		failure = firstErr
	}

	var report *usageData
	if ov.Summary != nil {
		groups := make([]scopedUsageGroup, len(ov.Summary.Groups))
		for i, g := range ov.Summary.Groups {
			groups[i] = scopedUsageGroup{Node: nodeHex(g.Node), Group: g.Group}
		}
		items := make([]protocol.UsageRequest, len(ov.Summary.Requests.Items))
		for i, item := range ov.Summary.Requests.Items {
			items[i] = item.Request
		}
		report = &usageData{
			node:   st.node,
			query:  cloneUsageQuery(st.query),
			totals: ov.Summary.Totals,
			days:   ov.Summary.Days,
			recent: ov.Summary.Recent,
			groups: groups,
			requests: protocol.UsagePage{
				Items:   items,
				HasMore: ov.Summary.Requests.HasMore,
			},
		}
	}

	return usageViewState{
		report:         report,
		connected:      connected,
		refreshing:     refreshing,
		partial:        ov.Summary != nil && !ov.Complete,
		err:            failure,
		resourceCursor: strings.Join(cursorParts, "|"),
	}
}

func cloneUsageQuery(q protocol.UsageQuery) protocol.UsageQuery {
	cp := q
	cp.Projects = slices.Clone(q.Projects)
	cp.Worktrees = slices.Clone(q.Worktrees)
	cp.Providers = slices.Clone(q.Providers)
	cp.Models = slices.Clone(q.Models)
	if q.Before != nil {
		b := *q.Before
		cp.Before = &b
	}
	return cp
}

func errorKeyForFault(f *protocol.Fault) string {
	if f == nil {
		return ""
	}
	if f.Code == protocol.ErrorCodeInvalidRequest {
		return "usage_query_failed"
	}
	return "usage_read_failed"
}

func usageReadFault(err error) *protocol.Fault {
	if f, ok := err.(*protocol.Fault); ok {
		return f
	}
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable}
}
