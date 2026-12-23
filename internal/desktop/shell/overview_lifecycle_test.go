package shell

import (
	"fmt"
	"image"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestSidebarSwitchRetiresOverviewWithoutSecondWindowDelivery(t *testing.T) {
	first := &viewmodel.Conversation{ID: "first", Title: "First chat", Turns: []conversation.Turn{{ID: "one", User: "One"}}}
	second := &viewmodel.Conversation{ID: "second", Title: "Second chat", Turns: []conversation.Turn{{ID: "two", User: "Two"}}}
	project := &viewmodel.Project{ID: "proj", Name: "Project", Conversations: []*viewmodel.Conversation{first, second}}
	a := NewLive(&viewmodel.Data{Projects: []*viewmodel.Project{project}, Workspace: &viewmodel.Workspace{}})
	a.Sidebar.Selected = first.ID
	deliveries := 0
	a.Hooks.BeforeFrame = func(*ui.Context) { deliveries++ }
	tt := uitest.Fast(a.View, 1280, 820, "en")
	defer tt.Close()
	still(tt)
	for _, next := range []*viewmodel.Conversation{second, first} {
		previous := a.Sidebar.Selected
		if entry := a.overviews[previous]; entry == nil || entry.inPanel {
			t.Fatal("expected a published, unopened overview")
		}
		before := deliveries
		tt.ClickAt(sidebarRow(t, tt, next.Title).Bounds.Center())
		still(tt)
		if a.SelectedConversation() != next || a.overviews[previous] != nil || a.overviews[next.ID] == nil {
			t.Fatal("sidebar selection did not replace the overview owner")
		}
		if got := deliveries - before; got != 1 {
			t.Fatalf("one click caused %d window deliveries", got)
		}
	}
}

type overviewLifecycleFixture struct {
	app      *App
	tester   *ui.Tester
	opened   []bool
	loading  bool
	complete bool
}

func newOverviewLifecycleFixture(t *testing.T, width int) *overviewLifecycleFixture {
	t.Helper()
	cv := &viewmodel.Conversation{
		ID: "overview-session", Title: "Overview fixture",
		Turns: []conversation.Turn{{ID: "turn", User: "Fixture input", Reply: conversation.Reply{Status: conversation.Completed}}},
	}
	f := &overviewLifecycleFixture{}
	f.app = NewLive(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{cv}, Workspace: &viewmodel.Workspace{}})
	f.app.Sidebar.Selected = cv.ID
	f.app.NavOpen = false
	f.app.Hooks.Overview = func(*ui.Context, *viewmodel.Conversation) *composer.Overview {
		return &composer.Overview{
			Session: true, Loading: f.loading,
			Opened: func(open bool) {
				f.opened = append(f.opened, open)
				if open && !f.complete {
					f.loading = true
				}
			},
		}
	}
	f.tester = uitest.New(f.app.View, width, 820, 1, "en", opaque)
	t.Cleanup(f.tester.Close)
	f.settle()
	return f
}

func (f *overviewLifecycleFixture) settle() {
	f.app.Notify()
	for range 4 {
		f.tester.Frame()
		f.tester.Advance(200 * time.Millisecond)
	}
	f.tester.Frame()
}

func TestOverviewLifecycle(t *testing.T) {
	t.Run("first click stays open while an empty inventory loads", func(t *testing.T) {
		f := newOverviewLifecycleFixture(t, 1000)
		entry := f.app.overviews["overview-session"]
		if entry == nil || !entry.state.Docked || len(f.opened) != 0 {
			t.Fatalf("unexpected initial state: %v, inventory notifications %v", entry, f.opened)
		}
		clickOverviewHeader(t, f.tester)
		if f.app.overviews["overview-session"] != entry || !entry.inPanel || entry.state.Open() || len(f.opened) != 1 || !f.opened[0] {
			t.Fatalf("first click lost its tab: entry %+v, notifications %v", entry, f.opened)
		}
		f.loading, f.complete = false, true
		f.settle()
		if !entry.inPanel || entry.state.Open() || len(f.opened) != 1 {
			t.Fatalf("empty inventory changed the presentation: entry %+v, visibility notifications %v", entry, f.opened)
		}
		if !f.tester.HasText(i18n.In("en", "chat_assets_usage")) || f.tester.HasText(i18n.In("en", "chat_assets_output")) || f.tester.HasText(i18n.In("en", "chat_assets_sources")) {
			t.Fatal("the empty panel lost its meter or showed unpopulated sections")
		}
	})

	t.Run("empty inventory keeps its card and layout while loading", func(t *testing.T) {
		f := newOverviewLifecycleFixture(t, 1800)
		clickOverviewHeader(t, f.tester)
		entry := f.app.overviews["overview-session"]
		if entry == nil || !entry.state.Docked || len(f.opened) != 1 || !f.opened[0] {
			t.Fatalf("initial card state = %+v, visibility notifications %v", entry, f.opened)
		}
		before, ok := f.tester.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
		if !ok {
			t.Fatal("the conversation has no composer")
		}
		f.loading, f.complete = false, true
		f.settle()
		after, ok := f.tester.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
		if !ok || before.Bounds.X != after.Bounds.X || before.Bounds.W != after.Bounds.W || !entry.state.Docked || len(f.opened) != 1 {
			t.Fatalf("empty inventory moved the composer from %v to %v; visibility notifications %v", before.Bounds, after.Bounds, f.opened)
		}
		if _, ok := f.tester.AccessByRole(ui.RoleComplementary, i18n.In("en", "chat_assets_title")); !ok {
			t.Fatal("the empty inventory lost its docked card")
		}
	})

	t.Run("folding the panel releases its read once", func(t *testing.T) {
		f := newOverviewLifecycleFixture(t, 1280)
		f.complete = true
		for range 2 {
			f.app.togglePanel()
			f.settle()
			f.app.togglePanel()
			f.settle()
		}
		if !slices.Equal(f.opened, []bool{true, false, true, false}) {
			t.Fatalf("folding the panel restarted the inventory: %v", f.opened)
		}
	})

	t.Run("leaving a visible overview closes its owner", func(t *testing.T) {
		f := newOverviewLifecycleFixture(t, 1800)
		clickOverviewHeader(t, f.tester)
		f.app.Page = SettingsPage
		f.settle()
		if _, exists := f.app.overviews["overview-session"]; exists {
			t.Fatal("the hidden conversation kept its overview presentation")
		}
		if len(f.opened) != 2 || !f.opened[0] || f.opened[1] {
			t.Fatalf("leaving the conversation did not close its overview owner: %v", f.opened)
		}
	})

	t.Run("sweeping a removed owner uses the callback that opened it", func(t *testing.T) {
		f := newOverviewLifecycleFixture(t, 1800)
		clickOverviewHeader(t, f.tester)
		f.app.Hooks.Overview = func(*ui.Context, *viewmodel.Conversation) *composer.Overview {
			return &composer.Overview{}
		}
		f.settle()
		f.app.Page = SettingsPage
		f.settle()
		if len(f.opened) != 2 || !f.opened[0] || f.opened[1] {
			t.Fatalf("removing the source lost its visibility callback: %v", f.opened)
		}
	})

	t.Run("shared overview values keep their original callback", func(t *testing.T) {
		app := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})
		entry := app.overviewEntry("shared-session")
		var opened []bool
		value := &composer.Overview{Session: true, Opened: func(open bool) { opened = append(opened, open) }}
		first := entry.observe(value)
		second := entry.observe(value)
		first.Opened(true)
		second.Opened(true)
		second.Opened(false)
		entry.close()
		value.Opened(true)
		if len(opened) != 3 || !opened[0] || opened[1] || !opened[2] {
			t.Fatalf("observing a shared value wrapped or duplicated its callback: %v", opened)
		}
	})
}

func TestOverviewGalleryReleasesReadersOnRepeatedClose(t *testing.T) {
	f := newOverviewLifecycleFixture(t, 1280)
	f.complete = true
	var output []composer.OverviewAsset
	for i := range 41 {
		name := fmt.Sprintf("file-%02d.png", i)
		output = append(output, composer.OverviewAsset{ID: name, Name: name, Picture: true})
	}
	readers := 0
	hook := f.app.Hooks.Overview
	f.app.Hooks.Overview = func(c *ui.Context, cv *viewmodel.Conversation) *composer.Overview {
		o := hook(c, cv)
		o.Output = output
		o.ResolveThumbnail = func(id string, detail bool) *conversation.Image {
			readers++
			ui.OnCleanup(func() { readers-- })
			return &conversation.Image{ID: id, Source: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 256, 171)))}
		}
		return o
	}
	f.settle()
	for i := range 30 {
		clickOverviewHeader(t, f.tester)
		f.settle()
		if readers == 0 || readers >= len(output) {
			t.Fatalf("open %d has %d active gallery readers", i, readers)
		}
		f.app.togglePanel()
		f.settle()
		if readers != 0 {
			t.Fatalf("close %d retained %d gallery readers", i, readers)
		}
	}
}
