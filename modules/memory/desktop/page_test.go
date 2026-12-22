package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

func TestMemoryEditorUsesLoadedRevisionAndIgnoresRetiredCallbacks(t *testing.T) {
	assembly := shell.Assemble(Register)
	catalog := i18n.New(assembly.Locales...)
	en := func(key string) string { return catalog.In("en", key) }
	s := settings.NewLive()
	s.SetNativePages(assembly.SettingsPages)
	s.Open(settings.Memory)
	entry := settings.MemoryEntryItem{ID: "entry", Revision: 3, Title: "Initial", Kind: "user", Project: "p", Bot: "reviewer"}
	s.MemorySettings = settings.MemorySettingsState{Loaded: true, Connected: true, Entries: []settings.MemoryEntryItem{entry},
		Projects: []settings.MemoryProjectOption{{ID: "p", Name: "Project"}}}
	var loads []func(settings.MemoryEntryItem, string, string)
	var drafts []settings.MemorySaveDraft
	var finish func(bool, bool, string)
	s.MemoryActions = &settings.MemoryActions{
		LoadEntry: func(id string, done func(settings.MemoryEntryItem, string, string)) {
			if id != entry.ID {
				t.Fatalf("loaded the wrong entry: %q", id)
			}
			loads = append(loads, done)
		},
		SaveEntry: func(draft settings.MemorySaveDraft, done func(bool, bool, string)) {
			drafts, finish = append(drafts, draft), done
		},
	}
	view := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, catalog)
		settings.Page(c, s, nil, settings.Look{})
	}, 960, 850, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
	t.Cleanup(view.Close)
	view.SetLocale("en")
	view.Frame()
	click := func(label string) {
		t.Helper()
		x, ok := view.AccessByRole(ui.RoleButton, en(label))
		if !ok || x.Disabled {
			t.Fatalf("no enabled %q button: %q", label, view.Texts())
		}
		view.ClickAt(ui.Point{X: x.Bounds.X + x.Bounds.W/2, Y: x.Bounds.Y + x.Bounds.H/2})
		view.Frame()
	}
	click("settings_edit")
	if len(loads) != 1 {
		t.Fatalf("the editor started %d reads", len(loads))
	}
	click("settings_cancel")
	click("settings_edit")
	if len(loads) != 2 {
		t.Fatalf("reopening the editor started %d reads", len(loads))
	}
	loaded := entry
	loaded.Revision, loaded.Title = 4, "Current"
	loads[1](loaded, "Current body", "")
	loads[0](entry, "Outdated body", "")
	view.Frame()
	s.MemorySettings.Projects[0].Name = "Renamed project"
	s.MemorySettings.Bots = []settings.MemoryBotOption{{ID: "reviewer", Name: "Renamed reviewer"}}
	s.Refresh()
	view.Frame()
	if !view.HasText("Renamed project") || !view.HasText("Renamed reviewer") {
		t.Fatalf("stale owner controls: %q", view.Texts())
	}
	if reads := view.Untracked(); len(reads) > 0 {
		t.Fatalf("untracked editor bindings: %v", reads)
	}
	click("settings_save")
	if len(drafts) != 1 || drafts[0].ID != loaded.ID || drafts[0].ExpectedRevision != loaded.Revision || drafts[0].Project != "p" || drafts[0].Bot != "reviewer" || drafts[0].ClearBot ||
		drafts[0].Title != loaded.Title || drafts[0].Body != "Current body" {
		t.Fatalf("the form saved a stale entry: %+v", drafts)
	}
	finish(false, false, "memory_failed")
	view.Frame()
	click("settings_save")
	if len(drafts) != 2 || drafts[1].Title != drafts[0].Title || drafts[1].Body != drafts[0].Body || drafts[1].Bot != "reviewer" || drafts[1].ExpectedRevision != drafts[0].ExpectedRevision {
		t.Fatalf("a failed save discarded the draft: %+v", drafts)
	}
	finish(false, false, "memory_failed")
	memoryPageFor(s.Model).editingBot = ""
	view.Frame()
	click("settings_save")
	if len(drafts) != 3 || drafts[2].Bot != "" || !drafts[2].ClearBot || drafts[2].Body != "Current body" {
		t.Fatalf("explicitly clearing the saved Bot lost intent or the draft: %+v", drafts)
	}
	finish(true, false, "")
	view.Frame()
	if _, open := view.AccessByRole(ui.RoleButton, en("settings_save")); open {
		t.Fatal("successful save did not close the editor")
	}
}

func TestMemoryBotFilterAndOwnershipLabels(t *testing.T) {
	assembly := shell.Assemble(Register)
	catalog := i18n.New(assembly.Locales...)
	s := settings.NewLive()
	m := &s.MemorySettings
	m.Loaded, m.Connected, m.View, m.Scope = true, true, "active", "all"
	m.Projects = []settings.MemoryProjectOption{{ID: "project", Name: "Atlas"}}
	m.Bots = []settings.MemoryBotOption{{ID: "bot", Name: "Reviewer"}}
	m.Entries = []settings.MemoryEntryItem{
		{ID: "one", Title: "Shared convention", Kind: "user"},
		{ID: "two", Title: "Checklist", Kind: "reference", Bot: "bot", Project: "project"},
		{ID: "three", Title: "Archived owner", Kind: "feedback", Bot: "deleted"},
	}
	var refreshed string
	view := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, catalog)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			st := memoryPageFor(s.Model)
			renderToolbar(c, s, st, m)
			renderCatalog(c, s, st, m)
		})
	}, 1350, 800, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	t.Cleanup(view.Close)
	view.SetLocale("en")
	view.Frame()
	for _, label := range []string{"Global", "Atlas", "Reviewer", "Bot deleted"} {
		if _, ok := view.Find(label); !ok {
			t.Fatalf("missing ownership %q among %q", label, view.Texts())
		}
	}
	// A retained toolbar can mount before the live page binds its actions.
	s.MemoryActions = &settings.MemoryActions{Refresh: func() { refreshed = m.Bot }}
	s.Refresh()
	view.Frame()
	trigger, ok := view.AccessByRole(ui.RoleMenuButton, "Bot")
	if !ok {
		t.Fatal("missing Bot filter")
	}
	at := trigger.Bounds.Center()
	view.Press(at, 0)
	m.Entries[0].Title = "Updated title"
	s.Refresh()
	view.Frame()
	view.Release(at)
	view.Advance(250 * time.Millisecond)
	menuRow := func(label string) ui.AccessInfo {
		t.Helper()
		for _, item := range view.AccessAll() {
			if item.Name == label && (item.Role == ui.RoleMenuItem || item.Role == ui.RoleMenuItemCheckBox) {
				return item
			}
		}
		t.Fatalf("missing filter %q: %q", label, view.Texts())
		return ui.AccessInfo{}
	}
	menuRow("All Bots")
	menuRow("Bot deleted (deleted)")
	bot := menuRow("Reviewer")
	view.ClickAt(ui.Point{X: bot.Bounds.X + bot.Bounds.W/2, Y: bot.Bounds.Y + bot.Bounds.H/2})
	view.Frame()
	if m.Bot != "bot" || refreshed != "bot" {
		t.Fatalf("filter selection %q sent %q", m.Bot, refreshed)
	}
}

func TestMemoryDestinationsPrefillAndRetainTheRequestedEntry(t *testing.T) {
	RegisterScope("project")
	t.Cleanup(resetRegistryForTest)
	m := settings.NewLive().Model
	m.MemorySettings.Scope, m.MemorySettings.Bot = "project", "reviewer"
	m.MemorySettings.Bots = []settings.MemoryBotOption{{ID: "reviewer", Name: "Reviewer"}}
	var reads []func(settings.MemoryEntryItem, string, string)
	m.MemoryActions = &settings.MemoryActions{LoadEntry: func(id string, done func(settings.MemoryEntryItem, string, string)) {
		if id != "entry" {
			t.Fatal(id)
		}
		reads = append(reads, done)
	}}
	open := Page().OpenEditor
	if !open(m, "new", "") {
		t.Fatal("new draft did not open")
	}
	st := memoryPageFor(m)
	if !st.editorOpen || st.editingID != "" || st.editingBot != "reviewer" || st.editingProject != "project" {
		t.Fatalf("initial draft %+v", st)
	}
	if !open(m, "entry", "entry") || !st.editorLoading || len(reads) != 1 {
		t.Fatal("direct entry did not start its own read")
	}
	reads[0](settings.MemoryEntryItem{ID: "entry", Bot: "other", Project: "project"}, "Foreign text", "")
	if !st.loadFailed || st.body != "" {
		t.Fatal("entry changed owners during the read")
	}
	open(m, "entry", "entry")
	reads[1](settings.MemoryEntryItem{ID: "entry", Revision: 7, Bot: "reviewer", Project: "project", Kind: "reference", Title: "Updated"}, "Original body", "")
	if !st.editorOpen || st.editingRev != 7 || st.editingBot != "reviewer" || st.editingProject != "project" || st.body != "Original body" {
		t.Fatalf("loaded draft %+v", st)
	}
	open(m, "catalog", "")
	if st.editorOpen || st.body != "" || st.title != "" || st.originalBot != "" {
		t.Fatal("opening the catalog retained the previous entry")
	}
}
