package shell

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestActionableNoticeLinkPageRoutingAndRailUnread(t *testing.T) {
	node := protocol.NodeID{4}
	targetPage := Page("page:fixture-assistant")
	payload := json.RawMessage(`{"item":"decision-42"}`)

	var calls int
	var received LinkTarget
	assembly := Assemble(func(a *Assembly) {
		a.WorkspacePages = append(a.WorkspacePages, NativePage{
			Page: targetPage,
			Feature: Feature{
				ID:            "fixture-assistant",
				Icon:          icons.Bell,
				Label:         "notifications",
				DefaultPinned: true,
			},
			Render: func(*ui.Context, *App) {},
		})
		a.RegisterLinkHandler(LinkRoute{Kind: LinkPage, Name: string(targetPage)}, func(_ *ui.Context, target LinkTarget, _ LinkActions) error {
			calls++
			received = target
			return nil
		})
	})

	notice := &viewmodel.Notice{
		ID:      "n-actionable",
		Node:    node.String(),
		Kind:    viewmodel.NoticeInfo,
		Title:   "Decision needed",
		Message: "Review release plan",
		Target:  &protocol.NotificationTarget{Page: string(targetPage), Payload: payload},
	}
	fallbackNotice := &viewmodel.Notice{
		ID:      "n-session",
		Node:    node.String(),
		Kind:    viewmodel.NoticeCompleted,
		Title:   "Task done",
		Session: "s1",
	}
	data := &viewmodel.Data{
		Workspace: &viewmodel.Workspace{
			Notices: []*viewmodel.Notice{notice, fallbackNotice},
		},
	}
	app := NewLiveWithAssembly(data, assembly)
	app.Page = ConversationPage

	// Unread count for the registered target page matches unread targeted notices.
	if got := app.pageUnreadCount(targetPage); got != 1 {
		t.Fatalf("pageUnreadCount(%q) = %d, want 1", targetPage, got)
	}
	if !app.CanOpenNoticeTarget(notice) {
		t.Fatal("CanOpenNoticeTarget returned false for registered target page")
	}
	if app.CanOpenNoticeTarget(fallbackNotice) {
		t.Fatal("CanOpenNoticeTarget returned true for notice without Target")
	}

	// Render a frame with the rail and bell popover to confirm no layout/paint panics with the rail badge.
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		app.changes = ui.NewSignal(uint64(0))
		ui.Dynamic(func() { app.rail(c, RailWidth) })
	}, 200, 600)
	t.Cleanup(tt.Close)
	tt.Frame()

	// OpenNoticeTarget invokes LinkPage handler with Node and Payload and navigates to the target page.
	if !app.OpenNoticeTarget(nil, notice) {
		t.Fatal("OpenNoticeTarget returned false")
	}
	if calls != 1 || received.Node != node || string(received.Payload) != string(payload) {
		t.Fatalf("LinkPage handler mismatch: calls=%d node=%x payload=%s", calls, received.Node, received.Payload)
	}
	if app.Page != targetPage {
		t.Fatalf("expected navigation to %q, got %q", targetPage, app.Page)
	}

	// Fallback navigation when no LinkPage handler is registered for a registered page.
	plainPage := Page("page:plain-target")
	app2 := NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, Assemble(func(a *Assembly) {
		a.WorkspacePages = append(a.WorkspacePages, NativePage{
			Page:    plainPage,
			Feature: Feature{ID: "plain-target", Icon: icons.Info, Label: "notifications"},
			Render:  func(*ui.Context, *App) {},
		})
	}))
	app2.Page = ConversationPage
	if !app2.OpenNoticeTarget(nil, &viewmodel.Notice{Target: &protocol.NotificationTarget{Page: string(plainPage)}}) {
		t.Fatal("OpenNoticeTarget fallback did not handle registered page")
	}
	if app2.Page != plainPage {
		t.Fatalf("fallback did not navigate to %q, got %q", plainPage, app2.Page)
	}

	// Marking notice read clears the rail unread count.
	notice.Read = true
	if got := app.pageUnreadCount(targetPage); got != 0 {
		t.Fatalf("pageUnreadCount after read = %d, want 0", got)
	}
}

func TestOpenConversationOnRoutesToNativePageSessionHandler(t *testing.T) {
	botPage := Page("page:bot-fixture")
	var openedNode, openedSession string
	assembly := Assemble(func(a *Assembly) {
		a.EnableProjects = true
		a.WorkspacePages = append(a.WorkspacePages, NativePage{
			Page:    botPage,
			Feature: Feature{ID: string(botPage), Icon: icons.Info, Label: "notifications"},
			BindWindow: func(WindowContext) WindowBinding {
				return WindowBinding{
					OpenSession: func(node, sessionID string) bool {
						if sessionID == "bot-session-1" {
							openedNode, openedSession = node, sessionID
							return true
						}
						return false
					},
				}
			},
			Render: func(*ui.Context, *App) {},
		})
	})
	data := &viewmodel.Data{
		Workspace: &viewmodel.Workspace{},
		Unassigned: []*viewmodel.Conversation{
			{ID: "project-session-1", Title: "Project Task"},
		},
	}
	app := NewLiveWithAssembly(data, assembly)
	app.BindWindow(t.Context())
	app.Page = HostPage

	// Claimed Bot session routes to the native page handler instead of ConversationPage.
	app.OpenConversationOn("node-a", "bot-session-1")
	if openedNode != "node-a" || openedSession != "bot-session-1" {
		t.Fatalf("OpenSession handler got (%q, %q), want (node-a, bot-session-1)", openedNode, openedSession)
	}
	if app.Page == ConversationPage {
		t.Fatalf("claimed session should not switch App.Page to ConversationPage")
	}

	// Unclaimed project session falls back to ConversationPage and selects the conversation.
	app.OpenConversationOn("", "project-session-1")
	if app.Page != ConversationPage || app.Sidebar.Selected != "project-session-1" {
		t.Fatalf("unclaimed session: Page=%q Selected=%q, want (%q, project-session-1)", app.Page, app.Sidebar.Selected, ConversationPage)
	}
}

func TestUniversalRailUnreadHooks(t *testing.T) {
	botPage := Page("page:bot-rail-fixture")
	botUnread := 0
	assembly := Assemble(func(a *Assembly) {
		a.EnableProjects = true
		a.WorkspacePages = append(a.WorkspacePages, NativePage{
			Page: botPage,
			Feature: Feature{
				ID:            string(botPage),
				Icon:          icons.Bot,
				Label:         "bots",
				DefaultPinned: true,
			},
			BindWindow: func(WindowContext) WindowBinding {
				return WindowBinding{
					RailUnread: func(*ui.Context) int { return botUnread },
					Render:     func(*ui.Context) {},
				}
			},
		})
	})

	conv := &viewmodel.Conversation{ID: "c1", Title: "Project Chat", Status: viewmodel.Unread}
	archived := &viewmodel.Conversation{ID: "c2", Title: "Archived", Status: viewmodel.Unread, Archived: true}
	hiddenOwned := &viewmodel.Conversation{ID: "c-hidden", Title: "Hidden Module Chat", Status: viewmodel.Unread}
	unassigned := &viewmodel.Conversation{ID: "c-unassigned", Title: "Unassigned Chat", Status: viewmodel.Unread}
	staleNotice := &viewmodel.Notice{
		ID:     "n-stale-bot",
		Title:  "Stale bot notice",
		Target: &protocol.NotificationTarget{Page: string(botPage)},
	}
	data := &viewmodel.Data{
		Projects:   []*viewmodel.Project{{ID: "p1", Name: "P1", Conversations: []*viewmodel.Conversation{conv, archived, hiddenOwned}}},
		Unassigned: []*viewmodel.Conversation{unassigned},
		Workspace:  &viewmodel.Workspace{Notices: []*viewmodel.Notice{staleNotice}},
	}
	app := NewLiveWithAssembly(data, assembly)
	app.BindWindow(t.Context())
	// Simulate listSidebar() filtering module-owned sessions out of Sidebar.Data.
	app.Sidebar.Data = &viewmodel.Data{
		Projects:  []*viewmodel.Project{{ID: "p1", Name: "P1", Conversations: []*viewmodel.Conversation{conv, archived}}},
		Workspace: data.Workspace,
	}

	// Projects rail item uses icons.Chat.
	if f, ok := app.lookupFeature(string(ConversationPage)); !ok || f.Icon != icons.Chat {
		t.Fatalf("ConversationPage feature icon = %v (ok=%v), want icons.Chat", f.Icon, ok)
	}

	// Bot WindowBinding.RailUnread is authoritative: 0 suppresses stale-notice ghost dot.
	if got := app.pageRailUnread(nil, botPage); got != 0 {
		t.Fatalf("bot pageRailUnread with RailUnread=0 and stale notice = %d, want 0", got)
	}
	botUnread = 2
	if got := app.pageRailUnread(nil, botPage); got != 2 {
		t.Fatalf("bot pageRailUnread with RailUnread=2 = %d, want 2", got)
	}

	// Unpinned feature with unread propagates to the More button.
	app.unpinned[string(botPage)] = true
	if !app.moreHasUnread(nil) {
		t.Fatal("moreHasUnread = false for unpinned page with RailUnread=2, want true")
	}
	botUnread = 0
	if app.moreHasUnread(nil) {
		t.Fatal("moreHasUnread = true after RailUnread cleared, want false")
	}

	// ConversationPage counts non-archived Unread/Waiting conversations and clears when Idle.
	if got := app.pageRailUnread(nil, ConversationPage); got != 1 {
		t.Fatalf("ConversationPage pageRailUnread = %d, want 1", got)
	}
	conv.Status = viewmodel.Waiting
	if got := app.pageRailUnread(nil, ConversationPage); got != 1 {
		t.Fatalf("ConversationPage pageRailUnread (Waiting) = %d, want 1", got)
	}
	conv.Status = viewmodel.Idle
	if got := app.pageRailUnread(nil, ConversationPage); got != 0 {
		t.Fatalf("ConversationPage pageRailUnread (Idle) = %d, want 0", got)
	}
}
