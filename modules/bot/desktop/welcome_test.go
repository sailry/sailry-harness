package botdesktop

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestBotLandingPageAndWelcomeDestinations(t *testing.T) {
	for _, tc := range []struct {
		name            string
		projects, embed bool
		home            shell.Page
	}{
		{"standalone", false, false, PageID},
		{"embedded without host", false, true, PageID},
		{"standalone with projects", true, false, PageID},
		{"embedded with host", true, true, shell.ConversationPage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opts []Option
			if tc.embed {
				opts = append(opts, WithSidebarEmbed(5))
			}
			assembly := shell.Assemble(Register(opts...))
			assembly.EnableProjects = tc.projects
			assembly.DefaultPage = PageID
			app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly)
			if app.Page != tc.home || app.HomePage() != tc.home {
				t.Fatalf("home = %q, page = %q, want %q", app.HomePage(), app.Page, tc.home)
			}
			var w shell.WelcomeContext
			app.PopulateWelcomeTargets(nil, &w)
			if (w.OpenProject != nil) != tc.projects || (w.PageAction(string(shell.ConversationPage)) != nil) != tc.projects {
				t.Fatal("project availability does not match the assembly")
			}
			if w.PageAction("missing") != nil {
				t.Fatal("unregistered page was available")
			}
			app.Navigate(shell.SettingsPage)
			w.PageAction(string(PageID))()
			if app.Page != PageID {
				t.Fatal("Bot is not reachable")
			}
		})
	}
}

func TestIndependentSidebarAndWelcomeRegistration(t *testing.T) {
	for _, tc := range []struct {
		name             string
		options          []Option
		section, targets bool
	}{
		{"standalone", nil, false, false},
		{"section", []Option{WithSidebarSection(3)}, true, false},
		{"targets", []Option{WithWelcomeTargets(true)}, false, true},
		{"legacy", []Option{WithSidebarEmbed(3)}, true, true},
		{"opt out", []Option{WithWelcomeTargets(false), WithSidebarEmbed(3)}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node := protocol.NodeID{1}
			snapshot := &protocol.Snapshot{Node: node, Roles: []protocol.RoleProfile{{ID: protocol.NewRoleID(), Name: "Alpha"}}}
			var mounted viewapi.ConversationSpec
			var drafts int
			ctx := viewapi.WithServices(t.Context(), viewapi.Services{Node: node,
				Connected: func() bool { return true },
				Snapshot:  func(protocol.NodeID) (*protocol.Snapshot, bool) { return snapshot, true },
				MountConversation: func(spec viewapi.ConversationSpec) viewapi.Conversation {
					mounted = spec
					return viewapi.Conversation{StartNewSession: func() { drafts++ }, Close: func() {}}
				},
			})
			assembly := shell.Assemble(Register(tc.options...))
			b := assembly.WorkspacePages[0].BindWindow(shell.WindowContext{Context: ctx, Visible: func() bool { return true }})
			defer b.Close()
			if (b.SidebarSections != nil) != tc.section || (b.WelcomeTargets != nil) != tc.targets {
				t.Fatal("unexpected sidebar or welcome binding")
			}
			if !tc.targets {
				return
			}
			b.Sync()
			var targets *ui.Memo[[]shell.WelcomeTarget]
			cat := i18n.New(Locales)
			tt := ui.NewTester(func() {
				c := ui.Current()
				i18n.Bind(c, cat)
				targets = ui.NewMemoFunc(func() []shell.WelcomeTarget {
					if len(b.WelcomeTargets(c, "other")) != 0 {
						t.Fatal("contact leaked across nodes")
					}
					return b.WelcomeTargets(c, node.String())
				}, nil)
			}, 400, 300)
			t.Cleanup(tt.Close)
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			items := targets.Peek()
			idx := slices.IndexFunc(items, func(target shell.WelcomeTarget) bool { return target.Label == "Alpha" })
			if idx < 0 || drafts != 0 {
				t.Fatalf("targets = %d, drafts = %d", len(items), drafts)
			}
			items[idx].Open()
			if drafts != 1 || mounted.WelcomeTargetID != items[idx].ID || mounted.HideNewSession || mounted.HideHistory {
				t.Fatal("standalone draft did not retain its identity or navigation")
			}
		})
	}
}

func TestBotWithoutModelLeavesSelectionToComposer(t *testing.T) {
	ct := ContactView{Kind: "bot", ID: "a", Key: "role:a"}
	p := &controller{roleDetails: map[string]roleMeta{ct.Key: {}}}
	p.services.OpenRosterEditor = func(protocol.NodeID, string, string) bool {
		t.Fatal("selecting a model should not edit the Bot")
		return false
	}
	if ready, _, _, _ := p.contactReadiness(ct); ready {
		t.Fatal("an unconfigured Bot must still block sending")
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		if n := p.contactComposerNotice(c, ct); n != nil {
			t.Fatal("Bot notice would replace the composer's model picker or provider setup")
		}
	}, 800, 600)
	defer tt.Close()
	tt.Frame()
}
