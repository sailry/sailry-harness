package shell

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func conversationLayoutFixture(t *testing.T, width int) (*App, *ui.Tester) {
	t.Helper()
	cv := &viewmodel.Conversation{
		ID: "layout-session", Title: "Layout fixture",
		Turns: []conversation.Turn{{
			ID: "layout-turn", User: "Describe the layout",
			Reply: conversation.Reply{Status: conversation.Completed, Blocks: []conversation.Block{{
				Kind: conversation.TextBlock,
				Text: strings.Repeat("The transcript and composer share the space beside the activity column. ", 12),
			}}},
		}},
	}
	a := NewLive(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{cv}, Workspace: &viewmodel.Workspace{}})
	a.Sidebar.Selected = cv.ID
	a.Hooks.Overview = func(*ui.Context, *viewmodel.Conversation) *composer.Overview {
		return &composer.Overview{Session: true}
	}
	tt := uitest.New(a.View, width, 820, 1, "en", opaque)
	t.Cleanup(tt.Close)
	tt.Advance(time.Second)
	tt.Frame()
	return a, tt
}

func conversationLayoutRects(t *testing.T, tt *ui.Tester) (list, input ui.Rect) {
	t.Helper()
	count := 0
	for _, item := range tt.AccessAll() {
		if item.Role == ui.RoleLog && item.Bounds.H > 0 {
			list = item.Bounds
			count++
		}
	}
	if count != 1 {
		t.Fatalf("found %d transcript lists, want one", count)
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
	if !ok {
		t.Fatal("the transcript has no composer")
	}
	return list, field.Bounds
}

func layoutNear(first, second float32) bool { return first-second < 0.5 && second-first < 0.5 }

// The navigation can slide while message layout takes its final width once.
// The list and composer move together instead of reflowing every frame.
func TestConversationWidthDuringNavigation(t *testing.T) {
	const width = 1850
	a, tt := conversationLayoutFixture(t, width)
	for _, open := range []bool{false, true} {
		before, _ := conversationLayoutRects(t, tt)
		beforeCenter := before.X + before.W/2
		// Deliver the change at frame start, before any elapsed animation time.
		a.context.After(0, func() {
			a.NavOpen = open
			a.Notify()
		})
		tt.Frame()
		start, startInput := conversationLayoutRects(t, tt)
		wantWidth := float32(width - RailWidth - cardGap - 2)
		wantLeft := float32(RailWidth + 1)
		if open {
			wantWidth -= NavWidth + cardGap
			wantLeft += NavWidth + cardGap
		}
		if !layoutNear(a.mainLayoutWidth, wantWidth) {
			t.Fatalf("navigation open %v starts at main layout width %.1f, want destination %.1f", open, a.mainLayoutWidth, wantWidth)
		}
		if open && !layoutNear(start.W, wantWidth) {
			t.Fatalf("navigation open %v starts at list width %.1f, want destination %.1f", open, start.W, wantWidth)
		}
		if !layoutNear(start.X+start.W/2, beforeCenter) || !layoutNear(startInput.X+startInput.W/2, beforeCenter) {
			t.Fatalf("navigation open %v jumped the content center from %.1f: list %v, composer %v", open, beforeCenter, start, startInput)
		}

		tt.Advance(60 * time.Millisecond)
		middle, middleInput := conversationLayoutRects(t, tt)
		if !layoutNear(a.mainLayoutWidth, wantWidth) || !layoutNear(middleInput.W, startInput.W) {
			t.Fatalf("navigation open %v reflowed while moving: main %.1f, list %v -> %v, composer %v -> %v", open, a.mainLayoutWidth, start, middle, startInput, middleInput)
		}

		tt.Advance(time.Second)
		end, endInput := conversationLayoutRects(t, tt)
		if !layoutNear(end.W, wantWidth) || !layoutNear(end.X, wantLeft) || !layoutNear(end.X+end.W, float32(width-cardGap-1)) || !layoutNear(endInput.W, startInput.W) {
			t.Fatalf("navigation open %v ended at list %v and composer %v", open, end, endInput)
		}
		startCenter, middleCenter, endCenter := start.X+start.W/2, middle.X+middle.W/2, end.X+end.W/2
		if middleCenter <= min(startCenter, endCenter) || middleCenter >= max(startCenter, endCenter) || !layoutNear(middleInput.X+middleInput.W/2, middleCenter) {
			t.Fatalf("navigation open %v did not move list and composer together: centers %.1f -> %.1f -> %.1f; composer %v", open, startCenter, middleCenter, endCenter, middleInput)
		}
	}
}

// Window resizing follows the supplied card width without a trailing animation.
func TestConversationWindowResizeIsImmediate(t *testing.T) {
	a, tt := conversationLayoutFixture(t, 1850)
	for _, width := range []int{1500, 1320, 1700, 1850} {
		tt.Resize(float32(width), 820)
		list, input := conversationLayoutRects(t, tt)
		mainWidth := float32(width - RailWidth - 2 - NavWidth - 2*cardGap)
		wantCenter := float32(RailWidth+1+NavWidth+cardGap) + mainWidth/2
		if !layoutNear(a.mainLayoutWidth, mainWidth) || !layoutNear(list.W, mainWidth) || !layoutNear(list.X+list.W, float32(width-cardGap-1)) || !layoutNear(input.X+input.W/2, wantCenter) {
			t.Fatalf("window width %d did not apply immediately: main %.1f, list %v, composer %v; want full viewport %.1f with content centered %.1f", width, a.mainLayoutWidth, list, input, mainWidth, wantCenter)
		}
		tt.Advance(300 * time.Millisecond)
		after, afterInput := conversationLayoutRects(t, tt)
		if !layoutNear(after.X, list.X) || !layoutNear(after.W, list.W) || !layoutNear(afterInput.X, input.X) || !layoutNear(afterInput.W, input.W) {
			t.Fatalf("window width %d left a trailing resize animation: list %v -> %v, composer %v -> %v", width, list, after, input, afterInput)
		}
	}
}

// The transcript scrollbar stays at the main card's edge with or without a panel.
func TestConversationScrollViewportBesideActivity(t *testing.T) {
	for _, panelOpen := range []bool{false, true} {
		t.Run(fmt.Sprintf("details_%t", panelOpen), func(t *testing.T) {
			const width = 2700
			a, tt := conversationLayoutFixture(t, width)
			cv := a.Data.Find(a.Sidebar.Selected)
			cv.Turns = make([]conversation.Turn, 36)
			for i := range cv.Turns {
				cv.Turns[i] = conversation.Turn{
					ID: fmt.Sprintf("scroll-%d", i), User: "Scroll the transcript",
					Reply: conversation.Reply{Status: conversation.Completed, Blocks: []conversation.Block{{
						Kind: conversation.TextBlock,
						Text: strings.Repeat("The activity stays beside this scrollable conversation. ", 12),
					}}},
				}
			}
			a.PanelOpen = panelOpen
			a.Notify()
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			list, input := conversationLayoutRects(t, tt)
			right := float32(width - cardGap - 1)
			if panelOpen {
				right -= a.PanelWidth + cardGap
			}
			if !layoutNear(list.X+list.W, right) || !layoutNear(list.W, a.mainLayoutWidth) {
				t.Fatalf("activity narrowed the transcript viewport %v; want right edge %.1f and width %.1f", list, right, a.mainLayoutWidth)
			}
			if _, ok := tt.AccessByRole(ui.RoleComplementary, i18n.In("en", "chat_assets_title")); ok {
				t.Fatal("activity must not float over the transcript")
			}
			if !layoutNear(input.X+input.W/2, list.X+list.W/2) {
				t.Fatalf("composer %v is not centered in the full viewport %v", input, list)
			}
			state := a.Messages.List(cv.ID)
			if !state.AtEnd() {
				t.Fatal("the scroll fixture did not start at its end")
			}
			// Reveal the transcript scrollbar and page up on its track.
			x, y := right-5, list.Y+24
			tt.MoveTo(ui.Point{X: x, Y: y})
			tt.Advance(300 * time.Millisecond)
			tt.ClickAt(ui.Point{X: x, Y: y})
			tt.Frame()
			if state.AtEnd() {
				t.Fatal("the transcript scrollbar at the main pane's far right did not page the conversation")
			}
		})
	}
}

func TestSwitchConversationRestoresPanelWithoutSlide(t *testing.T) {
	a, tt := conversationLayoutFixture(t, 1440)
	first := a.Sidebar.Selected
	next := *a.Data.Find(first)
	next.ID, next.Title = "layout-second", "Second conversation"
	a.Data.Unassigned = append(a.Data.Unassigned, &next)
	a.PanelOpen = true
	a.Notify()
	still(tt)
	for _, id := range []string{next.ID, first, next.ID} {
		a.OpenConversation(id)
		a.Notify()
		tt.Frame()
		list, input := conversationLayoutRects(t, tt)
		if a.PanelOpen != (id == first) {
			t.Fatalf("session %s inherited the other panel", id)
		}
		still(tt)
		after, settled := conversationLayoutRects(t, tt)
		if !layoutNear(list.X, after.X) || !layoutNear(input.X, settled.X) || !layoutNear(input.W, settled.W) {
			t.Fatalf("session %s moved after switching: %v -> %v, %v -> %v", id, list, after, input, settled)
		}
	}
}

// Exercise the product title bar, including its supplied logo, on both
// sides of the window. Folding a column must not reset the other one.
func TestProductConversationColumns(t *testing.T) {
	a, tt := newTesterLocale(t, "zh-CN")
	a.Messages.Logo = icons.Logo(nil)
	usage := a.SelectedConversation().Session.Usage
	usage.Window, usage.Context = 272000, 0.14
	first := a.Sidebar.Selected
	a.OpenConversation(themeChat)
	a.OpenConversation(first)
	a.Notify()
	tt.Resize(1440, 900)
	tt.SetTitleBar(ui.TitleBar{Left: 80})
	a.Mode = theme.Dark
	a.Notify()
	still(tt)
	button := func(key string) ui.Rect {
		t.Helper()
		b, ok := headerButton(tt, i18n.In("zh-CN", key))
		if !ok || b.Disabled {
			t.Fatalf("missing header action %q", key)
		}
		return b.Bounds
	}
	press := func(key string) {
		t.Helper()
		b := button(key)
		tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
		still(tt)
	}
	press("details")
	if !a.PanelOpen || a.Panel.Active.Kind != overviewKind || a.Panel.Active.ID != a.Sidebar.Selected {
		t.Fatalf("first open missed the current conversation: %v", a.Panel.Active)
	}
	for _, id := range []string{themeChat, first} {
		if b, ok := headerButton(tt, a.Data.Find(id).Title); !ok || b.Selected != (id == first) {
			t.Fatalf("workspace tab %q lost its place or selection when opening the panel", id)
		}
	}
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	still(tt)
	for _, key := range []string{"sidebar_workspace", "chat_assets_usage"} {
		if !tt.HasText(i18n.In("zh-CN", key)) {
			t.Fatalf("missing %s", key)
		}
	}
	// The same labels also occur in the sidebar and tabs. Check their
	// stacked placement inside the active context panel itself.
	left := 1440 - cardGap - a.PanelWidth
	panelText := func(name string) ui.Rect {
		t.Helper()
		for _, item := range tt.AccessAll() {
			if item.Role == ui.RoleText && item.Name == name && !item.Offscreen && item.Bounds.X >= left && item.Bounds.Y >= HeaderHeight {
				return item.Bounds
			}
		}
		t.Fatalf("missing %q in the context panel", name)
		return ui.Rect{}
	}
	project, title := panelText(a.Data.ProjectOf(first).Name), panelText(a.Data.Find(first).Title)
	if !layoutNear(project.X, title.X) || project.Y+project.H > title.Y {
		t.Fatalf("project and session labels are not stacked: %v, %v", project, title)
	}
	// The context tab shares the window band with the fold button.
	if b := button("reference_group_context"); !inPanelBand(b, left) || !layoutNear(b.Y+b.H/2, HeaderHeight/2) {
		t.Errorf("context tab outside the details header: %v", b)
	}
	// The sidebar and conversation headings share the next centerline.
	wantCenter := float32(HeaderHeight + 1 + kit.PanelHeaderHeight/2)
	for _, key := range []string{"conversation", "chat_search"} {
		found := false
		for _, info := range tt.AccessAll() {
			b := info.Bounds
			if info.Role != ui.RoleButton || info.Name != i18n.In("zh-CN", key) || b.Y < HeaderHeight || b.Y >= HeaderHeight+kit.PanelHeaderHeight || b.X < RailWidth {
				continue
			}
			found = true
			if !layoutNear(b.Y+b.H/2, wantCenter) {
				t.Errorf("header control %s at %v, want center %v", key, b, wantCenter)
			}
		}
		if !found {
			t.Errorf("missing panel header control %s", key)
		}
	}
	snapshot(t, tt, "harness-dark")
	press("chat_assets_fold_all")
	button("chat_assets_unfold_all")
	snapshot(t, tt, "harness-groups-collapsed")
	press("chat_assets_unfold_all")
	button("chat_assets_fold_all")
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	a.Mode = theme.Light
	a.Notify()
	tt.SetTitleBar(ui.TitleBar{Right: 138})
	still(tt)
	for _, info := range tt.AccessAll() {
		if b := info.Bounds; info.Role == ui.RoleButton && b.Y >= 0 && b.Y+b.H <= HeaderHeight && b.X+b.W > 1440-138 {
			t.Fatalf("%q overlaps the system buttons: %v", info.Name, b)
		}
	}
	if b := button("details"); b.X+b.W != 1440-HeaderInsets(ui.TitleBar{Right: 138}) {
		t.Fatalf("the system buttons displaced the details toggle: %v", b)
	}
	snapshot(t, tt, "harness-light")
	press("sidebar_toggle")
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.SetTitleBar(ui.TitleBar{Left: 80})
	still(tt)
	if b := button("sidebar_toggle"); b.X < 80+28 || a.NavOpen || !a.PanelOpen {
		t.Fatalf("collapsed navigation overlaps the product mark or changed the panel: %v", b)
	}
	snapshot(t, tt, "harness-collapsed")
	press("details")
	if a.PanelOpen || a.NavOpen || len(a.Panel.Tabs) != 1 {
		t.Fatal("folding the panel lost its tab or expanded navigation")
	}
}

// The panel may reverse partway through a slide. The conversation and its
// composer should keep moving together without a second layout at each tick.
func TestConversationWidthDuringPreviewToggle(t *testing.T) {
	a, tt := conversationLayoutFixture(t, 1440)
	center := func(r ui.Rect) float32 { return r.X + r.W/2 }
	for _, open := range []bool{true, false, true, false} {
		_, before := conversationLayoutRects(t, tt)
		a.context.After(0, func() {
			a.PanelOpen = open
			a.Notify()
		})
		tt.Frame()
		_, start := conversationLayoutRects(t, tt)
		width := a.mainLayoutWidth
		tt.Advance(50 * time.Millisecond)
		list, input := conversationLayoutRects(t, tt)
		if !layoutNear(width, a.mainLayoutWidth) || !layoutNear(start.W, input.W) {
			t.Fatalf("open %v changed layout during slide: width %g -> %g, field %v -> %v", open, width, a.mainLayoutWidth, start, input)
		}
		if !layoutNear(center(before), center(start)) || !layoutNear(center(list), center(input)) ||
			open && center(input) >= center(start) || !open && center(input) <= center(start) {
			t.Fatalf("open %v moved the transcript and field apart: %v -> %v -> %v, list %v", open, before, start, input, list)
		}
	}
}

func TestWelcomeHeaderFollowsSessionProjection(t *testing.T) {
	cv := &viewmodel.Conversation{ID: "project", Session: conversation.Session{Loading: true}}
	a := NewLive(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{cv}, Workspace: &viewmodel.Workspace{}})
	a.Sidebar.Selected = cv.ID
	a.Hooks.Conversation = func(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State) (*composer.Context, ConversationActions) {
		a.TrackSession(cv.Node, cv.ID, cv)
		// The first projection resolves the session after the header mounts.
		cv.Session.Loading, cv.Session.Connection = false, conversation.Connected
		return &composer.Context{}, &actions{a: a, c: c, cv: cv, comp: comp}
	}
	tt := uitest.Fast(a.View, 1440, 1000, "en")
	defer tt.Close()
	defer checkShellSignals(t, tt)
	field := func() ui.Rect {
		t.Helper()
		still(tt)
		input, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
		if !ok || !tt.HasText(i18n.In("en", "welcome_title")) {
			t.Fatalf("missing welcome composer: %v", tt.Texts())
		}
		return input.Bounds
	}
	first := field()
	a.Notify()
	if next := field(); next != first {
		t.Errorf("the window update moved the welcome composer from %v to %v", first, next)
	}
	before := a.changes.Peek()
	cv.Turns = []conversation.Turn{{ID: "first", User: "Draft", Reply: conversation.Reply{Status: conversation.Completed}}}
	a.NotifySession(cv.ID)
	still(tt)
	button, ok := mainHeaderButton(tt, i18n.In("en", "chat_search"))
	if !ok {
		t.Fatal("the first turn did not restore header actions")
	}
	point := button.Bounds.Center()
	tt.Press(point, 0)
	cv.Title = "Published title"
	a.NotifySession(cv.ID)
	tt.Frame()
	if _, ok := mainHeaderTitle(tt, cv.Title, RailWidth+NavWidth); !ok {
		t.Fatal("the title did not follow a session-only update")
	}
	if a.changes.Peek() != before {
		t.Error("a session update refreshed the entire window")
	}
	tt.Release(point)
	tt.Frame()
	if !a.Messages.SearchOpenIn(cv.ID) {
		t.Fatal("the session title update interrupted the search press")
	}
}
