package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestAssemblyDefaultPage(t *testing.T) {
	const botPage Page = "page:bots"
	const extraPage Page = "page:extra"
	assembly := Assembly{
		DefaultPage: botPage,
		WorkspacePages: []NativePage{
			{
				Page:    botPage,
				Feature: Feature{ID: string(botPage), Icon: icons.Chat, Label: "bots", DefaultPinned: true},
				Render:  func(c *ui.Context, _ *App) { ui.Box(c).Fill() },
			},
			{
				Page:    extraPage,
				Feature: Feature{ID: string(extraPage), Icon: icons.Grid, Label: "extra", DefaultPinned: true},
				Render:  func(c *ui.Context, _ *App) { ui.Box(c).Fill() },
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
