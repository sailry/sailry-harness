package shell

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func overviewLayoutFixture(t *testing.T, width int) (*App, *ui.Tester) {
	t.Helper()
	cv := &viewmodel.Conversation{
		ID: "overview-layout", Title: "Overview layout",
		Turns: []conversation.Turn{{ID: "turn", User: "Fixture input", Reply: conversation.Reply{Status: conversation.Completed}}},
	}
	a := NewLive(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{cv}, Workspace: &viewmodel.Workspace{}})
	a.Sidebar.Selected = cv.ID
	a.NavOpen = false
	a.Hooks.Overview = func(*ui.Context, *viewmodel.Conversation) *composer.Overview {
		return &composer.Overview{Session: true, Output: []composer.OverviewAsset{{ID: "output", Name: "Fixture output"}}}
	}
	tt := ui.NewTesterWith(a.View, width, 820, opaque)
	tt.SetLocale("en")
	settleOverviewLayout(t, tt)
	return a, tt
}

func TestOverviewUsesSharedPanel(t *testing.T) {
	for _, width := range []int{1000, 1700, 2100} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			a, tt := overviewLayoutFixture(t, width)
			before, _ := overviewLayout(t, tt)
			overviewHasToggle(t, tt)
			if a.PanelOpen || tt.HasText("Fixture output") {
				t.Fatal("the overview appeared without opening the right panel")
			}
			clickOverviewHeader(t, tt)
			log, input := overviewLayout(t, tt)
			card := overviewLayoutCard(t, tt)
			if !a.PanelOpen || a.Panel.Active.Kind != overviewKind || a.Panel.Active.ID != "overview-layout" || a.overviews["overview-layout"].state.Open() {
				t.Fatalf("the header failed to open only the selected session's panel tab: %+v", a.Panel.Active)
			}
			if !layoutNear(log.W, a.mainLayoutWidth) || !layoutNear(input.X+input.W/2, log.X+log.W/2) || log.X+log.W >= card.X || card.X+card.W > float32(width) || card.H < log.H/2 {
				t.Fatalf("layout mismatch: transcript %v, input %v, overview %v", log, input, card)
			}
			if !tt.HasText("Fixture output") || tt.HasText(i18n.In("en", "chat_assets_waiting")) {
				t.Fatalf("missing inventory: %q", tt.Texts())
			}
			snapshot(t, tt, "overview-column-"+strconv.Itoa(width))
			clickOverviewHeader(t, tt)
			after, _ := overviewLayout(t, tt)
			if a.PanelOpen || before != after || tt.HasText("Fixture output") {
				t.Fatalf("closing the overview did not restore the viewport: %v -> %v", before, after)
			}
			clickOverviewHeader(t, tt)
			if !a.PanelOpen || len(a.Panel.Tabs) != 1 || !tt.HasText("Fixture output") {
				t.Fatal("reopening the overview lost the panel or duplicated the tab")
			}
		})
	}
}

func TestOverviewUsesCompactFallbackOnlyWhenPanelCannotFit(t *testing.T) {
	f := newOverviewLifecycleFixture(t, 700)
	f.complete = true
	clickOverviewHeader(t, f.tester)
	if f.app.PanelOpen || !f.app.overviews["overview-session"].state.Open() || !f.tester.HasText(i18n.In("en", "chat_assets_waiting")) {
		t.Fatal("a window too narrow for the panel lost access to its activity")
	}
	f.tester.SetSize(1380, 820)
	f.settle()
	if f.app.overviews["overview-session"].state.Open() || !slices.Equal(f.opened, []bool{true, false}) {
		t.Fatalf("the compact presentation did not release its owner: %v", f.opened)
	}
	clickOverviewHeader(t, f.tester)
	for _, width := range []int{1800, 1300, 700, 1800} {
		f.tester.SetSize(width, 820)
		f.settle()
		log, input := overviewLayout(t, f.tester)
		_, visible := f.tester.AccessByRole(ui.RoleComplementary, i18n.In("en", "chat_assets_title"))
		if visible != f.app.overviewFits || !layoutNear(input.X+input.W/2, log.X+log.W/2) || !layoutNear(f.app.mainLayoutWidth, log.W) {
			t.Fatalf("width %d: incorrect placement, overview %v, log %v, input %v", width, visible, log, input)
		}
	}
	if !slices.Equal(f.opened, []bool{true, false, true, false, true}) {
		t.Fatalf("resizing leaked or restarted the visible read: %v", f.opened)
	}
}

func TestOverviewResumesInOwnSession(t *testing.T) {
	a, tt := newTester(t)
	tt.Advance(time.Second)
	clickOverviewHeader(t, tt)
	if a.Panel.Active.ID != preview.Big {
		t.Fatalf("unexpected overview owner: %v", a.Panel.Active)
	}
	a.OpenConversation(themeChat)
	settle(tt)
	if a.PanelOpen || overviewOpen(a, preview.Big) {
		t.Fatal("activity leaked to a different session")
	}
	clickOverviewHeader(t, tt)
	if a.Panel.Active.ID != themeChat {
		t.Fatalf("second owner = %v", a.Panel.Active)
	}
	a.OpenConversation(preview.Big)
	settle(tt)
	if a.Panel.Active.ID != preview.Big || !overviewOpen(a, preview.Big) || overviewOpen(a, themeChat) {
		t.Fatal("the parked tab failed to resolve the remounted session")
	}
}

func settleOverviewLayout(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for range 4 {
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
	}
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("the settled overview keeps requesting frames")
	}
}

func overviewLayout(t *testing.T, tt *ui.Tester) (ui.Rect, ui.Rect) {
	t.Helper()
	log, found := tt.AccessByRole(ui.RoleLog, "")
	if !found || log.Bounds.W <= 0 {
		t.Fatalf("the conversation has no transcript: %q", tt.Texts())
	}
	input, found := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
	if !found || input.Bounds.W <= 0 {
		t.Fatalf("the conversation has no composer: %q", tt.Texts())
	}
	return log.Bounds, input.Bounds
}

func overviewLayoutCard(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	card, found := tt.AccessByRole(ui.RoleComplementary, i18n.In("en", "chat_assets_title"))
	if !found {
		t.Fatalf("the conversation has no overview card: %q", tt.Texts())
	}
	return card.Bounds
}

func overviewHasToggle(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if _, found := mainHeaderButton(tt, i18n.In("en", "chat_assets_title")); !found {
		t.Fatal("the wide conversation has no activity toggle in the header")
	}
	for _, entry := range tt.AccessAll() {
		if entry.Name == i18n.In("en", "chat_assets_fold") || entry.Name == i18n.In("en", "chat_assets_unfold") {
			t.Fatalf("the width-adapted overview has a manual collapse control: %+v", entry)
		}
	}
}

func clickOverviewHeader(t *testing.T, tt *ui.Tester) {
	t.Helper()
	button, found := mainHeaderButton(tt, i18n.In("en", "chat_assets_title"))
	if !found {
		t.Fatalf("the header has no overview button: %q", tt.Texts())
	}
	tt.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
	settle(tt)
	settle(tt)
}
