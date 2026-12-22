package scheduledtasksdesktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestControllerUpdateScope(t *testing.T) {
	now := time.Date(2026, 4, 6, 10, 0, 0, 0, time.UTC)
	ctrl := newController(t.Context(), viewapi.Services{}, nil)
	defer ctrl.close()
	ctrl.nowFn = func() time.Time { return now }
	ctrl.loc = time.UTC
	ctrl.loaded = true
	for i := range 18 {
		id := fmt.Sprintf("row-%02d", i)
		ctrl.items = append(ctrl.items, TaskItem{Task: protocol.ScheduledTask{ID: id, Name: id}})
	}
	catalog := i18n.New(Locales)
	changes := ui.NewSignal(uint64(0))
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		i18n.Bind(c, catalog)
		ctrl.render(c, changes)
	}, 1024, 820, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	check := func(label string, limit int) {
		t.Helper()
		start := len(tt.Remakes())
		changes.Set(changes.Peek() + 1)
		tt.Frame()
		total := 0
		for _, rec := range tt.Remakes()[start:] {
			total += rec.Made
		}
		if total > limit {
			t.Errorf("%s rebuilt %d nodes, limit %d", label, total, limit)
		}
	}
	ctrl.pushToastLocked(kit.Done, "scheduled_tasks_title")
	check("toast", 12)
	if len(ctrl.toasts) > 0 {
		t.Fatal("toast not delivered")
	}
	ctrl.loading = true
	check("background reload", 0)
	ctrl.items[2].Task.Name = "Changed"
	check("one record", 65)
	if !tt.HasText("Changed") {
		t.Fatalf("lost update: %q", tt.Texts())
	}
	started := now.UnixMilli()
	ctrl.items[3].Status = protocol.DispatchStatusRunning
	ctrl.items[3].StartedMs = &started
	check("running", 65)
	now = now.Add(time.Minute)
	check("elapsed time", 0)
	if !tt.HasText(catalog.In("en", "scheduled_tasks_running_for", "minutes", 1)) {
		t.Fatalf("stale elapsed time: %q", tt.Texts())
	}
	ctrl.busy = true
	check("busy", 6)
	ctrl.busy = false
	check("settled", 6)
	items := ctrl.items
	ctrl.items = nil
	changes.Set(changes.Peek() + 1)
	tt.Frame()
	check("empty", 0)
	ctrl.items = items
	ctrl.openEditor(nil)
	changes.Set(changes.Peek() + 1)
	tt.Frame()
	now = now.Add(30 * time.Second)
	check("editor open during clock tick", 0)
}

// A selected item's history can contain hundreds of controls. Background
// reloads and ticks must leave its header and content mounted.
func TestDetailPanelUpdateScope(t *testing.T) {
	now := time.Date(2026, 4, 6, 10, 0, 0, 0, time.UTC)
	ctrl := newController(t.Context(), viewapi.Services{}, nil)
	defer ctrl.close()
	ctrl.nowFn = func() time.Time { return now }
	ctrl.loc = time.UTC
	ctrl.panel = &panelState{"selected", "details"}
	next := now.Add(time.Hour).UnixMilli()
	ctrl.items = []TaskItem{{Task: protocol.ScheduledTask{ID: "selected", Name: "Original", Enabled: true, Timing: protocol.DispatchTiming{Kind: "every", Data: protocol.DispatchTimingEveryPayload{AnchorMs: next, IntervalMs: HourMs}}}, NextMs: &next}, {Task: protocol.ScheduledTask{ID: "other"}}}
	ctrl.historyTaskID, ctrl.historyLoaded = "selected", true
	for range 20 {
		ctrl.history = append(ctrl.history, protocol.ScheduledTaskHistoryEntry{Job: protocol.DispatchJob{Handler: "selected", ID: protocol.NewJobID()}})
	}
	changes := ui.NewSignal(uint64(0))
	slots := ctrl.slots(changes)
	catalog := i18n.New(Locales)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		i18n.Bind(c, catalog)
		slots.DetailsHeader(c)
		slots.Details(c)
	}, 600, 900, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for _, tab := range []string{"details", "records"} {
		ctrl.panel.tab = tab
		changes.Set(changes.Peek() + 1)
		tt.Frame()
		for i := range 4 {
			start := len(tt.Remakes())
			ctrl.loading = i%2 == 1
			ctrl.items[1].Task.Name = fmt.Sprint(i)
			now = now.Add(30 * time.Second)
			changes.Set(changes.Peek() + 1)
			tt.Frame()
			for _, rec := range tt.Remakes()[start:] {
				if rec.Made > 10 {
					t.Fatalf("%s remounted on notification: %+v", tab, rec)
				}
			}
		}
	}
	ctrl.items[0].Task.Name = "Renamed"
	changes.Set(changes.Peek() + 1)
	tt.Frame()
	if !tt.HasText("Renamed") {
		t.Fatalf("stale details: %q", tt.Texts())
	}
}
