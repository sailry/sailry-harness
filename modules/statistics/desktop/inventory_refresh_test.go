package statisticsdesktop

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestUsageMenuAcrossInventoryUpdates(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC) }
	ledger := preview.DemoUsage(preview.Demo("en", "local"), "en", now)
	catalog := i18n.New(Locales)
	inventory := viewapi.UsageInventory{
		Node:      protocol.NodeID{1},
		Projects:  []protocol.Project{{ID: protocol.ProjectID{1}, Name: "First project"}},
		Providers: []protocol.ConversationProvider{{ID: protocol.ProviderID{1}, Name: "Provider", Models: []protocol.ConversationModel{{ID: "model-one"}}}},
	}
	var changed func()
	services := viewapi.Services{
		Node:     inventory.Node,
		OnChange: func(cb func()) func() { changed = cb; return func() { changed = nil } },
		Usage: &viewapi.UsageServices{
			Inventory: func(protocol.NodeID) (viewapi.UsageInventory, bool) { return inventory, true },
			WatchOverview: func(context.Context, protocol.NodeID, protocol.UsageQuery, func(viewapi.UsageOverview, error)) (viewapi.UsageWatch, error) {
				return viewapi.UsageWatch{Close: func() {}}, nil
			},
		},
	}
	ctrl := newLiveUsageController(shell.WindowContext{Context: t.Context(), ProjectsEnabled: true}, services, now)
	defer ctrl.Close()
	ctrl.sync()
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		ctrl.state.view = demoControllerFor(c, ledger, now).state.view
		ctrl.render(c)
	}, 1280, 900, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	press := func(label string) {
		t.Helper()
		button, ok := tt.AccessByRole(ui.RoleMenuButton, catalog.In("en", label))
		if !ok {
			t.Fatal(tt.Texts())
		}
		tt.ClickAt(button.Bounds.Center())
		tt.Frame()
	}
	press("usage_range")
	row, ok := tt.AccessByRole(ui.RoleMenuItem, "7 days")
	if !ok || !tt.HasText("Breakdown") {
		t.Fatal(tt.Texts())
	}
	point := row.Bounds.Center()
	tt.Press(point, 0)
	publish := func() {
		changed()
		ctrl.sync()
		ctrl.renderer.publish()
		tt.Frame()
	}
	before := len(tt.Remakes())
	for range 6 {
		inventory.Providers[0].Revision++
		publish()
	}
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && strings.Contains(r.At, "statistics/desktop/page_view.go") {
			t.Errorf("unrelated provider update replaced UI: %+v", r)
		}
	}
	inventory.Projects[0].Name = "Renamed project"
	inventory.Providers[0].Models[0].ID = "model-two"
	publish()
	tt.Release(point)
	tt.Frame()
	if ctrl.state.rangeKey != "7d" {
		t.Fatalf("lost range selection: %q", ctrl.state.rangeKey)
	}
	press("usage_all_projects")
	if !tt.HasText("Renamed project") || tt.HasText("First project") {
		t.Fatal("stale project name")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	press("usage_all_models")
	if !tt.HasText("model-two") || tt.HasText("model-one") {
		t.Fatal("stale model choice")
	}
}
