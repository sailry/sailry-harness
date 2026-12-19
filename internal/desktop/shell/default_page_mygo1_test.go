//go:build mygo1

package shell

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestAssemblyDefaultPage(t *testing.T) {
	const botPage Page = "page:bots"
	const extraPage Page = "page:extra"
	assembly := Assembly{
		DefaultPage:    botPage,
		EnableProjects: true,
		WorkspacePages: []NativePage{
			{
				Page:    botPage,
				Feature: Feature{ID: string(botPage), Icon: icons.Chat, Label: "bots", DefaultPinned: true},
				Render:  func(c *ui.Context, _ *App) { ui.Box().Style(style.Size(style.Fill)) },
			},
			{
				Page:    extraPage,
				Feature: Feature{ID: string(extraPage), Icon: icons.Grid, Label: "extra", DefaultPinned: true},
				Render:  func(c *ui.Context, _ *App) { ui.Box().Style(style.Size(style.Fill)) },
			},
		},
	}
	a := NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly)
	if a.Page != botPage {
		t.Fatalf("initial Page = %q, want %q", a.Page, botPage)
	}
	if len(a.features) < 2 || a.features[0] != string(botPage) || a.features[1] != string(ConversationPage) {
		t.Fatalf("rail order = %v, want %q then %q first", a.features, botPage, ConversationPage)
	}
	// Saved preferences putting ConversationPage first must still keep the configured default page #1.
	a.SetFeaturePreferences([]string{string(ConversationPage), string(extraPage), string(botPage)}, map[string]bool{string(botPage): false})
	if a.features[0] != string(botPage) || a.unpinned[string(botPage)] {
		t.Fatalf("after SetFeaturePreferences: features=%v unpinned=%v", a.features, a.unpinned[string(botPage)])
	}
	// Closing an independent page returns to the configured default page.
	a.Navigate(extraPage)
	if !a.ClosePage() || a.Page != botPage {
		t.Fatalf("ClosePage returned to %q, want %q", a.Page, botPage)
	}
	if a.ClosePage() {
		t.Fatal("default home page should not be closable")
	}
	// Background ApplyData populating ordinary sessions must not hijack the default home page.
	a.ApplyData(&viewmodel.Data{
		Workspace:  &viewmodel.Workspace{},
		Unassigned: []*viewmodel.Conversation{{ID: "conv-1", Title: "Hello"}},
	})
	a.followSelection()
	if a.Page != botPage {
		t.Fatalf("after ApplyData + followSelection: Page = %q, want %q", a.Page, botPage)
	}
}

func TestProjectsOptInDisabled(t *testing.T) {
	const botPage Page = "page:bots"
	const extraPage Page = "page:extra"
	pages := []NativePage{
		{
			Page:    botPage,
			Feature: Feature{ID: string(botPage), Icon: icons.Chat, Label: "bots", DefaultPinned: true},
			Render:  func(c *ui.Context, _ *App) { ui.Box().Style(style.Size(style.Fill)) },
		},
		{
			Page:    extraPage,
			Feature: Feature{ID: string(extraPage), Icon: icons.Grid, Label: "extra", DefaultPinned: true},
			Render:  func(c *ui.Context, _ *App) { ui.Box().Style(style.Size(style.Fill)) },
		},
	}

	t.Run("falls back to first visible workspace page without DefaultPage", func(t *testing.T) {
		a := NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, Assembly{WorkspacePages: pages})
		if a.ProjectsEnabled() {
			t.Fatal("ProjectsEnabled() = true, want false")
		}
		if a.HomePage() != botPage || a.Page != botPage {
			t.Fatalf("HomePage=%q Page=%q, want %q", a.HomePage(), a.Page, botPage)
		}
		if len(a.features) != 2 || a.features[0] != string(botPage) || a.features[1] != string(extraPage) {
			t.Fatalf("rail features = %v, want [%q %q] (no ConversationPage)", a.features, botPage, extraPage)
		}
	})

	t.Run("falls back to SettingsPage when no workspace pages registered", func(t *testing.T) {
		a := NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, Assembly{})
		if a.HomePage() != SettingsPage || a.Page != SettingsPage {
			t.Fatalf("HomePage=%q Page=%q, want %q", a.HomePage(), a.Page, SettingsPage)
		}
		if len(a.features) != 0 {
			t.Fatalf("rail features = %v, want empty", a.features)
		}
	})

	t.Run("omits project views from navigation, search, menu, and shortcuts", func(t *testing.T) {
		project := &viewmodel.Project{
			ID: "proj-1", Host: "local", Name: "Demo",
			Conversations: []*viewmodel.Conversation{{ID: "s-1", Node: "local", Title: "Session 1"}},
		}
		a := NewLiveWithAssembly(&viewmodel.Data{
			Workspace: &viewmodel.Workspace{},
			Projects:  []*viewmodel.Project{project},
		}, Assembly{DefaultPage: botPage, WorkspacePages: pages})

		// Navigation & OpenConversation skip project views.
		a.Navigate(ConversationPage)
		if a.Page != botPage {
			t.Fatalf("Navigate(ConversationPage) changed Page to %q", a.Page)
		}
		a.Navigate(ProjectPage)
		if a.Page != botPage {
			t.Fatalf("Navigate(ProjectPage) changed Page to %q", a.Page)
		}
		a.OpenConversation("s-1")
		if a.Page != botPage {
			t.Fatalf("OpenConversation changed Page to %q", a.Page)
		}

		// File menu omits conversation.new / project.new / folder.open.
		for _, group := range a.Menu("en", a.Do) {
			for _, item := range group.Submenu {
				switch item.ID {
				case "conversation.new", "project.new", "folder.open", string(ConversationPage):
					t.Errorf("disabled Projects exposed menu item %q", item.ID)
				}
			}
		}

		// Search catalog omits sessions and projects folders; shortcuts are no-ops.
		var rootIDs []string
		var sessionsCount, projectsCount int
		checked := false
		tt := uitest.New(func(c *ui.Context) {
			a.View(c)
			if !checked {
				checked = true
				for _, g := range a.catalog(c, "") {
					for _, ch := range g.Choices {
						rootIDs = append(rootIDs, ch.ID)
					}
				}
				sessionsCount = len(a.catalog(c, "sessions"))
				projectsCount = len(a.catalog(c, "projects"))
				for _, cmd := range []string{"conversation.new", "project.new", "folder.open", "conversation.next", "conversation.previous"} {
					a.run(c, cmd)
				}
			}
		}, 1000, 700, 1, "en", opaque)
		t.Cleanup(tt.Close)
		tt.Frame()
		if sessionsCount != 0 || projectsCount != 0 {
			t.Errorf("search returned sessions=%d projects=%d when Projects disabled", sessionsCount, projectsCount)
		}
		for _, id := range rootIDs {
			if id == "sessions" || id == "projects" {
				t.Errorf("search root included %q when Projects disabled", id)
			}
		}
		if a.Page != botPage || a.Sidebar.Editing() {
			t.Fatalf("project shortcuts affected disabled-Projects app: page=%q editing=%v", a.Page, a.Sidebar.Editing())
		}
	})
}
