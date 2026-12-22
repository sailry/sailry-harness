package live

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDockedHeaderRetainsNativeOverviewPress(t *testing.T) {
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{5}
	session := protocol.DefaultSession()
	session.ID, session.Revision, session.Activity.Title = protocol.SessionID{1}, 1, "Resource conversation"
	snapshot.Sessions = []protocol.Session{session}
	r, services, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	handle := services.MountConversation(view.ConversationSpec{Session: session.ID})
	defer handle.Close()
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Row().Children(func() { handle.Header(c, "") })
	}, 640, 480, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	button, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "chat_assets_title"))
	if !ok || button.Disabled {
		t.Fatalf("missing overview: %+v", tt.AccessAll())
	}
	point := button.Bounds.Center()
	tt.Press(point, 0)
	before := len(tt.Remakes())
	for range 4 {
		r.App.NotifySession(session.ID.String())
		tt.Frame()
	}
	for _, remake := range tt.Remakes()[before:] {
		if remake.Remade() && strings.Contains(remake.At, "window_docked_conversation_view.go") && remake.Retired > 0 {
			t.Errorf("notification replaced the native overview: %+v", remake)
		}
	}
	tt.Release(point)
	tt.Frame()
	if !r.overviewReadFor(session.ID).open {
		t.Fatal("notification interrupted the overview press")
	}
}

func TestDockedHeaderPublishesLatestOverviewActions(t *testing.T) {
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{5}
	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	published := ui.NewSignal("Initial body")
	opened := ""
	mounted := &windowDockedConversation{runtime: r, spec: view.ConversationSpec{
		Draft: &view.ConversationDraft{}, HideHistory: true, HideNewSession: true,
		Overview: func(*ui.Context) *view.ConversationOverview {
			name := published.Get()
			return &view.ConversationOverview{
				Title:  "Details",
				Render: func(_ *ui.Context, _ func()) { ui.Text(name) },
				OnOpen: func(open bool) {
					if open {
						opened = name
					}
				},
			}
		},
	}}
	defer mounted.close()
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Row().Children(func() { mounted.header(c, "") })
	}, 640, 480, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	button, ok := tt.AccessByRole(ui.RoleButton, "Details")
	if !ok {
		t.Fatal("missing overview")
	}
	point := button.Bounds.Center()
	tt.Press(point, 0)
	published.Set("Second body")
	tt.Frame()
	tt.Release(point)
	tt.Frame()
	if opened != "Second body" || !tt.HasText("Second body") {
		t.Fatalf("outdated overview action or body: %q %q", opened, tt.Texts())
	}
	published.Set("Latest body")
	tt.Frame()
	if !tt.HasText("Latest body") || tt.HasText("Second body") {
		t.Fatalf("stale open overview: %q", tt.Texts())
	}
}
