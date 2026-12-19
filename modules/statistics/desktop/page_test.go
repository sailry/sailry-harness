package statisticsdesktop

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type stubHost struct {
	st        *usagePageState
	inv       []usageInventorySource
	invRev    uint64
	resources []scopedResourceKey
	heat      *heatmapCache
	copied    string
}

func (h *stubHost) State() *usagePageState            { return h.st }
func (h *stubHost) Inventory() []usageInventorySource { return h.inv }
func (h *stubHost) InventoryRevision() uint64         { return h.invRev }
func (h *stubHost) Resources() []scopedResourceKey    { return h.resources }
func (h *stubHost) HeatmapCache() *heatmapCache       { return h.heat }
func (h *stubHost) Refreshing() bool                  { return false }
func (h *stubHost) PendingErrorKey() string           { return "" }
func (h *stubHost) ClearErrorKey()                    {}
func (h *stubHost) SelectFilter(string, string)       {}
func (h *stubHost) SelectInterval(start, end int64)   { h.st.setInterval(start, end) }
func (h *stubHost) SelectBreakdown(string)            {}
func (h *stubHost) TurnPage(int)                      {}
func (h *stubHost) Refresh()                          {}
func (h *stubHost) WriteClipboard(s string) bool      { h.copied = s; return true }
func (h *stubHost) ProjectsEnabled() bool             { return true }

func TestRegisterStatisticsModuleContracts(t *testing.T) {
	var assembly shell.Assembly
	Register(&assembly)

	if len(assembly.Locales) != 1 || len(assembly.WorkspacePages) != 1 || len(assembly.MetricContributions) != 1 || len(assembly.PluginControlReplacements) != 5 {
		t.Fatalf("unexpected assembly: locales=%d pages=%d metrics=%d replacements=%d",
			len(assembly.Locales), len(assembly.WorkspacePages), len(assembly.MetricContributions), len(assembly.PluginControlReplacements))
	}
	pg := assembly.WorkspacePages[0]
	if pg.Page != UsagePage || pg.Feature.ID != "page:usage" || pg.Feature.Icon != icons.ChartBarNav || !pg.Feature.DefaultPinned || pg.Feature.LegacyPackage != "statistics" || !pg.ReplacesLegacyViews || !pg.SupportsDemo {
		t.Fatalf("unexpected Usage NativePage registration: %+v", pg)
	}
}

func TestLiveUsageControllerWatchLifecycleFilterHideDemoAndClose(t *testing.T) {
	var node protocol.NodeID
	node[0] = 0x11
	clock := time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC)

	var (
		mu              sync.Mutex
		watchesOpened   int
		watchesClosed   int
		readCalls       atomic.Int32
		activeDemo      bool
		demoRev         uint64
		demoLedger      = preview.DemoUsage(preview.Demo("en", "local"), "en", func() time.Time { return clock })
		lastOnUpdate    func(viewapi.UsageOverview, error)
		onChangeNotify  func()
		visible         = false
		refreshStarted  = make(chan struct{}, 4)
		refreshCanceled = make(chan struct{}, 4)
	)

	woke := make(chan struct{}, 32)
	services := viewapi.Services{
		Node: node,
		Wake: func() { woke <- struct{}{} },
		OnChange: func(cb func()) func() {
			mu.Lock()
			onChangeNotify = cb
			mu.Unlock()
			return func() {
				mu.Lock()
				onChangeNotify = nil
				mu.Unlock()
			}
		},
		Usage: &viewapi.UsageServices{
			Sources: func() []viewapi.UsageSource {
				return []viewapi.UsageSource{{ID: node, Label: "local", Local: true}}
			},
			Inventory: func(id protocol.NodeID) (viewapi.UsageInventory, bool) {
				return viewapi.UsageInventory{Node: id, Label: "local"}, true
			},
			Sample: func() (*viewapi.UsageSample, bool) {
				mu.Lock()
				defer mu.Unlock()
				if !activeDemo {
					return nil, false
				}
				return &viewapi.UsageSample{
					Revision:  demoRev,
					Report:    demoLedger.Report,
					Inventory: demoLedger.Inventory,
				}, true
			},
			ReadUsage: func(_ context.Context, target protocol.NodeID, q protocol.UsageQuery) (protocol.UsageReport, error) {
				readCalls.Add(1)
				mu.Lock()
				demo := activeDemo
				mu.Unlock()
				if demo {
					return demoLedger.Report(target, q)
				}
				r := protocol.DefaultUsageReport()
				r.Node, r.Query = target, q
				return r, nil
			},
			WatchOverview: func(ctx context.Context, _ protocol.NodeID, q protocol.UsageQuery, onUpdate func(viewapi.UsageOverview, error)) (viewapi.UsageWatch, error) {
				mu.Lock()
				watchesOpened++
				lastOnUpdate = onUpdate
				demo := activeDemo
				mu.Unlock()
				if demo {
					rep, err := demoLedger.Report(node, q)
					if err == nil {
						onUpdate(viewapi.UsageOverview{
							Sources:  []viewapi.UsageNodeSource{{Node: node, View: viewapi.UsageNodeView{Report: &rep, Connected: true}}},
							Summary:  &viewapi.UsageSummary{Totals: rep.Totals, Days: rep.Days, Recent: rep.Recent},
							Complete: true,
						}, nil)
					}
				}
				var closeOnce sync.Once
				return viewapi.UsageWatch{
					Refresh: func(rctx context.Context) error {
						refreshStarted <- struct{}{}
						<-rctx.Done()
						refreshCanceled <- struct{}{}
						return rctx.Err()
					},
					Close: func() {
						closeOnce.Do(func() {
							mu.Lock()
							watchesClosed++
							mu.Unlock()
						})
					},
				}, nil
			},
		},
	}

	ctrl := newLiveUsageController(shell.WindowContext{
		Context: viewapi.WithServices(t.Context(), services),
		Visible: func() bool { return visible },
	}, services, func() time.Time { return clock })

	// While hidden, sync must NOT open any WatchOverview.
	ctrl.sync()
	mu.Lock()
	if watchesOpened != 0 {
		t.Fatalf("hidden page opened %d watches, want 0", watchesOpened)
	}
	mu.Unlock()

	// Showing page opens watch #1.
	visible = true
	ctrl.sync()
	mu.Lock()
	if watchesOpened != 1 || watchesClosed != 0 {
		t.Fatalf("expected 1 open watch, got opened=%d closed=%d", watchesOpened, watchesClosed)
	}
	staleCallback := lastOnUpdate
	mu.Unlock()

	// Changing filter closes watch #1 and opens watch #2; stale reply from watch #1 is ignored.
	ctrl.SelectFilter("range", "7d")
	mu.Lock()
	if watchesOpened != 2 || watchesClosed != 1 {
		t.Fatalf("filter change should close old watch and open new one: opened=%d closed=%d", watchesOpened, watchesClosed)
	}
	mu.Unlock()
	staleCallback(viewapi.UsageOverview{
		Summary:  &viewapi.UsageSummary{Totals: protocol.UsageMetrics{Responses: 999}},
		Complete: true,
	}, nil)
	ctrl.sync()
	if ctrl.state.view != nil {
		t.Fatalf("stale watch reply should be discarded, got %+v", ctrl.state.view)
	}

	// Start an in-flight Refresh, then hide the page: both the watch AND the refresh context must cancel immediately.
	ctrl.Refresh()
	<-refreshStarted
	visible = false
	ctrl.sync()
	<-refreshCanceled
	mu.Lock()
	if watchesClosed != 2 {
		t.Fatalf("hiding page should close active watch, closed=%d", watchesClosed)
	}
	mu.Unlock()

	// Toggling Demo mode resets filters back to 30d and re-opens watch when visible.
	visible = true
	mu.Lock()
	activeDemo = true
	demoRev = 1
	notify := onChangeNotify
	mu.Unlock()
	if notify != nil {
		notify()
	}
	ctrl.sync()
	if ctrl.state.rangeKey != "30d" {
		t.Fatalf("Demo toggle should reset range back to 30d, got %q", ctrl.state.rangeKey)
	}

	// Close must release subscriptions, watches, and all goroutines cleanly.
	ctrl.Close()
	ctrl.wait()
	mu.Lock()
	if watchesClosed != watchesOpened || onChangeNotify != nil {
		t.Fatalf("Close leaked resources: opened=%d closed=%d sub=%v", watchesOpened, watchesClosed, onChangeNotify != nil)
	}
	mu.Unlock()
}

func TestLiveUsageControllerCanonicalHostLabelFallbacks(t *testing.T) {
	var node protocol.NodeID
	node[0] = 0xab
	node[1] = 0xcd
	clock := time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC)

	label := "Local"
	var onChange func()
	services := viewapi.Services{
		Node:      node,
		NodeLabel: func(id protocol.NodeID) string { return label },
		OnChange: func(cb func()) func() {
			onChange = cb
			return func() { onChange = nil }
		},
		Usage: &viewapi.UsageServices{
			Sources: func() []viewapi.UsageSource { return nil }, // exercises fallback path
			Inventory: func(id protocol.NodeID) (viewapi.UsageInventory, bool) {
				return viewapi.UsageInventory{Node: id}, true // empty label exercises NodeLabel fallback
			},
			WatchOverview: func(context.Context, protocol.NodeID, protocol.UsageQuery, func(viewapi.UsageOverview, error)) (viewapi.UsageWatch, error) {
				return viewapi.UsageWatch{Close: func() {}}, nil
			},
		},
	}

	ctrl := newLiveUsageController(shell.WindowContext{
		Context: viewapi.WithServices(t.Context(), services),
		Visible: func() bool { return true },
	}, services, func() time.Time { return clock })
	defer ctrl.Close()

	ctrl.sync()
	if len(ctrl.sources) != 1 || ctrl.sources[0].Label != "Local" {
		t.Fatalf("expected canonical NodeLabel fallback, got %+v", ctrl.sources)
	}
	if len(ctrl.inventory) != 1 || ctrl.inventory[0].label != "Local" {
		t.Fatalf("expected canonical inventory label, got %+v", ctrl.inventory)
	}

	// Dynamic locale switch updates canonical host label via OnChange.
	label = "本地"
	onChange()
	ctrl.sync()
	if ctrl.inventory[0].label != "本地" {
		t.Fatalf("expected updated localized label %q, got %q", "本地", ctrl.inventory[0].label)
	}

	// Without NodeLabel, fallback uses 8-char short ID, never raw 64-char hex.
	ctrlNoLabel := newLiveUsageController(shell.WindowContext{
		Context: t.Context(),
		Visible: func() bool { return true },
	}, viewapi.Services{Node: node}, func() time.Time { return clock })
	defer ctrlNoLabel.Close()
	if got := ctrlNoLabel.nodeLabel(node); len(got) != 8 || got != "abcd0000" {
		t.Fatalf("expected 8-char short ID fallback, got %q", got)
	}
}
