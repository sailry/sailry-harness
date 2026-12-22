package remindersdesktop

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
		ctrl.items = append(ctrl.items, ReminderItem{Reminder: protocol.Reminder{ID: id, Title: id}})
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
	ctrl.pushToastLocked(kit.Done, "reminders_page_title")
	check("toast", 12)
	if len(ctrl.toasts) > 0 {
		t.Fatal("toast not delivered")
	}
	ctrl.loading = true
	check("background reload", 0)
	ctrl.items[2].Reminder.Title = "Changed"
	check("one record", 65)
	if !tt.HasText("Changed") {
		t.Fatalf("lost update: %q", tt.Texts())
	}
	ctrl.items[3].Reminder.Completed = true
	check("first completed", 65)
	ctrl.items[3].Reminder.Completed = false
	check("last reopened", 65)
	due := now.Add(30 * time.Second).UnixMilli()
	ctrl.items[4].Reminder.DueMs = &due
	check("new due time", 65)
	now = now.Add(time.Minute)
	check("overdue", 65)
	if !tt.HasText(catalog.In("en", "reminders_overdue")) {
		t.Fatalf("stale overdue badge: %q", tt.Texts())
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
	due := now.Add(time.Hour).UnixMilli()
	ctrl.items = []ReminderItem{{Reminder: protocol.Reminder{ID: "selected", Title: "Original", DueMs: &due}}, {Reminder: protocol.Reminder{ID: "other"}}}
	ctrl.historyID, ctrl.historyLoaded = "selected", true
	for range 20 {
		ctrl.history = append(ctrl.history, protocol.DispatchJob{Handler: "selected", ID: protocol.NewJobID()})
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
			ctrl.items[1].Reminder.Title = fmt.Sprint(i)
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
	ctrl.items[0].Reminder.Title = "Renamed"
	changes.Set(changes.Peek() + 1)
	tt.Frame()
	if !tt.HasText("Renamed") {
		t.Fatalf("stale details: %q", tt.Texts())
	}
}
