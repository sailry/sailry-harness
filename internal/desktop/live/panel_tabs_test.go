package live

import (
	"context"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/testassembly"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// panelTabs drives the right panel of the whole desktop against a real Node,
// in Chinese and dark as the report was made: on an unsent draft and on a
// real session every kind of tab closes by its close button and by ⌘W, a
// closed tab stays closed across frames, navigation and a relaunch, the
// launcher lists what the conversation has, and no tab shows a blank body.
// It runs as a step of TestPanelProjection. SAILRY_SNAPSHOTS names a folder
// that takes the frames.
func panelTabs(t *testing.T) {
	// The Node belongs to the whole fixture; individual interactions keep
	// their own waits, and the test runner bounds the complete walkthrough.
	ctx := t.Context()
	profile := filepath.Join(t.TempDir(), "profile")
	owner, err := node.StartWithOptions(ctx, profile, node.Options{
		Assembly: panelProjectionHost(),
		Model:    func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return panelReplyModel{}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Stop(context.Background())
	controller := client.New(link.NewLocal(owner.ID(), owner.ID(), owner))
	if err := controller.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	r, err := NewWithAssembly(ctx, controller, preferences.ForStartup(profile), gitFixtureAssembly(testassembly.Full()))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	// The window's browser, as SetWebViewWindow makes it, without a native
	// window: a tab has no page until an address is entered.
	r.browser = &browserState{available: true, tabs: map[string]*browserTab{}, serving: map[*Runtime]context.CancelFunc{r: func() {}},
		documents: map[string]*documentView{}, sources: map[string]documentSource{}}
	r.App.Panel.BrowserActions = &panel.BrowserActions{View: r.browserView, Page: r.browserPage, Navigate: r.browserNavigate,
		Back: func(id string) { r.browserStep(id, -1) }, Forward: func(id string) { r.browserStep(id, 1) }, Reload: func(id string) { r.browserStep(id, 0) }}
	r.App.Mode = theme.Dark
	const width, height = 1280, 820
	const stripTop, stripBottom = 0, shell.HeaderHeight
	// Opaque surfaces: the software renderer spends the test's time on the
	// translucent ones otherwise.
	options := ui.TesterOptions{Dark: true, Preferences: ui.Preferences{ReduceTransparency: true}}
	tester := mountRuntimeTest(t, r.App.View, width, height, 1, "zh-CN", options)
	liveTesterScale(tester, "SAILRY_SNAPSHOTS")
	text := func(key string) string { return i18n.In("zh-CN", key) }
	app := r.App
	settle := func() {
		t.Helper()
		notifyWindow(app)
		for range 2 {
			r.workers.Wait()
			tester.Advance(200 * time.Millisecond)
			tester.Frame()
		}
	}
	wait := func(what string, done func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
			settle()
			if done() {
				return
			}
		}
		t.Fatalf("timed out waiting for %s; tabs %v; visible text: %q", what, app.Panel.Tabs, tester.Texts())
	}
	shot := func(name string) {
		t.Helper()
		dir := os.Getenv("SAILRY_SNAPSHOTS")
		if dir == "" {
			return
		}
		file, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := png.Encode(file, tester.Image()); err != nil {
			t.Fatal(err)
		}
	}
	// left is the panel's left edge; body is the middle of the active tab's
	// body, under the header and any toolbar.
	left := func() float32 { return width - 10 - app.PanelWidth }
	inPanel := func(info ui.AccessInfo) bool { return info.Bounds.X >= left() }
	// row is a launcher row, a button of the panel 40 DIPs high.
	row := func(key string) (ui.AccessInfo, bool) {
		for _, info := range tester.AccessAll() {
			if info.Role == ui.RoleButton && info.Name == text(key) && inPanel(info) && info.Bounds.H == 40 {
				return info, true
			}
		}
		return ui.AccessInfo{}, false
	}
	// The tab strip shares the shell header with the panel toggle.
	inStrip := func(b ui.Rect) bool { return b.Y >= stripTop && b.Y+b.H <= stripBottom }
	strip := func(title string) (ui.AccessInfo, bool) {
		for _, info := range tester.AccessAll() {
			if info.Role == ui.RoleButton && info.Name == title && inPanel(info) && info.Bounds.H == 28 && inStrip(info.Bounds) {
				return info, true
			}
		}
		return ui.AccessInfo{}, false
	}
	// title is a tab's title in the strip.
	title := func(tab panel.Tab) string {
		switch {
		case tab.Kind == panel.Artifact:
			return "note.txt"
		case tab.Kind == panel.Subagent:
			return "Child"
		case tab.ID != "" && (tab.Kind == panel.Files || tab.Kind == panel.Changes):
			return filepath.Base(tab.ID)
		}
		return text(panel.ResourceOf(tab.Kind).Label)
	}
	has := func(tab panel.Tab) bool { return slices.Contains(app.Panel.Tabs, tab) }
	// shown reports whether the panel's body shows want.
	shown := func(want string) bool {
		for _, info := range tester.AccessAll() {
			if inPanel(info) && info.Bounds.Y >= stripBottom && strings.Contains(info.Name, want) {
				return true
			}
		}
		return false
	}
	// stays checks that a closed tab does not come back: over frames, in
	// the tabs a relaunch would restore and, when away is set, over the
	// settings page and back.
	stays := func(name string, tab panel.Tab, away bool) {
		t.Helper()
		settle()
		if has(tab) {
			t.Fatalf("%s: the closed tab came back after more frames: %v", name, app.Panel.Tabs)
		}
		if saved := app.Prefs(); slices.Contains(saved.PanelTabs, tab) || saved.PanelTab == tab {
			t.Fatalf("%s: the saved window state keeps the closed tab: %v, active %v", name, saved.PanelTabs, saved.PanelTab)
		}
		if !away {
			return
		}
		selected := app.Sidebar.Selected
		app.Navigate(shell.SettingsPage)
		settle()
		app.Navigate(shell.ConversationPage)
		if app.Data.Find(selected) != nil {
			app.Sidebar.Selected = selected
		}
		settle()
		if has(tab) {
			t.Fatalf("%s: the closed tab came back after navigating away and back: %v", name, app.Panel.Tabs)
		}
	}
	// closes opens a tab, checks that its body shows want and closes it by
	// its close button; then again by ⌘W with the focus in the panel. The
	// tab is the only one, so each close shows the launcher.
	closes := func(name string, want string, open func() panel.Tab) {
		t.Helper()
		for _, by := range []string{"close button", "⌘W"} {
			app.PanelOpen = true
			tab := open()
			settle()
			if !has(tab) || app.Panel.Active != tab {
				t.Fatalf("%s: the tab did not open: %v, active %v; visible text: %q", name, app.Panel.Tabs, app.Panel.Active, tester.Texts())
			}
			if want != "" && !shown(want) {
				t.Fatalf("%s: the tab's body does not show %q: %q", name, want, tester.Texts())
			}
			button, found := strip(title(tab))
			if !found {
				t.Fatalf("%s: no tab titled %q in the strip: %q", name, title(tab), tester.Texts())
			}
			if by == "⌘W" {
				// The focus goes into the panel as its tab is chosen.
				runtimeTestClick(tester, button.Bounds.X+12, button.Bounds.Y+button.Bounds.H/2)
				settle()
				if !has(tab) {
					t.Fatalf("%s: choosing the tab closed it", name)
				}
				tester.Key(ui.Cmd, ui.KeyW)
			} else {
				// The close button floats at the tab's end.
				x, y := button.Bounds.X+button.Bounds.W-14, button.Bounds.Y+button.Bounds.H/2
				runtimeTestMove(tester, x, y)
				tester.Frame()
				runtimeTestClick(tester, x, y)
			}
			settle()
			if has(tab) || len(app.Panel.Tabs) != 0 {
				t.Fatalf("%s: the %s left the tab open: %v", name, by, app.Panel.Tabs)
			}
			// Every kind leaves and comes back once per conversation state.
			stays(name+" by "+by, tab, by == "close button")
			// The last tab closed: the panel is back at the launcher, which
			// ⌘W closes with it.
			app.PanelOpen = true
			settle()
			if _, listed := row(panel.ResourceOf(panel.Files).Label); !listed {
				t.Fatalf("%s: closing the last tab by %s did not return to the launcher: %q", name, by, tester.Texts())
			}
		}
	}
	// launcherLists checks the launcher's rows and the "+" menu against the
	// kinds the conversation offers.
	// offered is what a conversation lists: the reference's four kinds,
	// never History or Documents, and a terminal needs a worktree.
	offered := func(kind panel.Kind, session, terminal bool) bool {
		if kind == panel.Browser {
			return browserToolsCompiled
		}
		if kind == panel.Terminal {
			return terminal
		}
		return kind != panel.History && kind != panel.Documents
	}
	launcherLists := func(state string, session, terminal bool) {
		t.Helper()
		app.PanelOpen = true
		settle()
		for _, resource := range panel.Resources {
			want := offered(resource.Kind, session, terminal)
			if _, listed := row(resource.Label); listed != want {
				t.Fatalf("%s: the launcher lists %q: %v, want %v; visible text: %q", state, resource.Label, listed, want, tester.Texts())
			}
		}
		// The "+" menu shows over a tab.
		app.Panel.Show(panel.Tab{Kind: panel.Files})
		settle()
		add, found := ui.AccessInfo{}, false
		for _, info := range tester.AccessAll() {
			// The header's details toggle has the same name and is a plain button.
			if info.Role == ui.RoleMenuButton && info.Name == text("details") && inPanel(info) && inStrip(info.Bounds) {
				add, found = info, true
			}
		}
		if !found {
			t.Fatalf("%s: no + button in the strip: %q", state, tester.Texts())
		}
		runtimeTestClick(tester, add.Bounds.X+add.Bounds.W/2, add.Bounds.Y+add.Bounds.H/2)
		settle()
		items := map[string]bool{}
		for _, info := range tester.AccessAll() {
			if info.Role == ui.RoleMenuItem || info.Role == ui.RoleMenuItemCheckBox || info.Role == ui.RoleMenuItemRadio {
				items[info.Name] = true
			}
		}
		for _, resource := range panel.Resources {
			want := offered(resource.Kind, session, terminal)
			if items[text(resource.Label)] != want {
				t.Fatalf("%s: the + menu lists %q: %v, want %v; items %v", state, resource.Label, items[text(resource.Label)], want, items)
			}
		}
		tester.Key(0, ui.KeyEscape)
		settle()
		app.Panel.Close(panel.Tab{Kind: panel.Files})
		settle()
	}
	artifact := func() panel.Tab {
		app.Panel.ShowArtifact(conversation.File{ID: "note", Path: "note.txt", Kind: conversation.TextFile, Text: "panel artifact body"})
		return panel.Tab{Kind: panel.Artifact, ID: "note"}
	}
	child := func() panel.Tab {
		app.Panel.ShowChild("child", "Child")
		return panel.Tab{Kind: panel.Subagent, ID: "child"}
	}
	browser := func() panel.Tab {
		app.Panel.New(panel.Browser)
		return app.Panel.Active
	}
	show := func(tab panel.Tab) func() panel.Tab {
		return func() panel.Tab {
			app.Panel.Show(tab)
			return tab
		}
	}
	openKind := func(kind panel.Kind) func() panel.Tab {
		return func() panel.Tab {
			app.Panel.Open(kind)
			return app.Panel.Active
		}
	}

	settle()

	// An unsent draft: no session and no project.
	draft := app.Sidebar.Selected
	if !strings.HasPrefix(draft, "draft/") || len(controller.Snapshot().Sessions) != 0 {
		t.Fatalf("a new profile did not open on a draft: %q", draft)
	}
	tester.Key(ui.Cmd, ui.KeyD)
	tester.Advance(time.Second)
	settle()
	if !app.PanelOpen || !app.Panel.Live || app.Panel.Session {
		t.Fatalf("the draft's panel: open %v, live %v, session %v", app.PanelOpen, app.Panel.Live, app.Panel.Session)
	}
	launcherLists("draft", false, false)
	shot("panel-launcher-draft")
	// The reported case: History opened on the draft, then its close button.
	closes("draft History", text("panel_history_empty"), show(panel.Tab{Kind: panel.History}))
	closes("draft Documents", text("panel_documents_empty"), show(panel.Tab{Kind: panel.Documents}))
	if browserToolsCompiled {
		closes("draft Browser", text("browser_empty"), browser)
	}
	closes("draft Files", text("resource_project_empty"), openKind(panel.Files))
	closes("draft Git", text("resource_project_empty"), openKind(panel.Changes))
	closes("draft Artifact", "Code editor", artifact)
	closes("draft Subagent", text("chat_child_unavailable"), child)
	// The reported failure: Terminal on a new chat without a project. The
	// chat has no worktree, the window refused the creation itself and
	// reported its fault as the generic "operation failed". Terminal is not
	// offered there now (launcherLists above): neither Open nor its
	// shortcut opens a tab, asks the Node or toasts.
	if app.Panel.Worktree || app.Panel.Offers(panel.Terminal) {
		t.Fatal("a draft without a project is offered a terminal")
	}
	app.Panel.Open(panel.Terminal)
	tester.Key(ui.Ctrl, ui.KeyBackquote)
	settle()
	if len(app.Panel.Tabs) != 0 || len(controller.Snapshot().Terminals) != 0 {
		t.Fatalf("a draft without a project opened a terminal: tabs %v, Node terminals %d", app.Panel.Tabs, len(controller.Snapshot().Terminals))
	}
	for _, key := range []string{"chat_action_failed", "terminal_unavailable"} {
		if tester.HasText(text(key)) {
			t.Fatalf("Terminal on a draft without a project toasts %q", text(key))
		}
	}

	// A real session in a project with a changed file.
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(arguments ...string) {
		t.Helper()
		command := exec.Command("git", append([]string{"-C", folder, "-c", "user.name=Panel", "-c", "user.email=panel@example.invalid", "-c", "commit.gpgsign=false"}, arguments...)...)
		command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", arguments, err, output)
		}
	}
	if err := os.WriteFile(filepath.Join(folder, "README.md"), []byte("# Panel\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("init", "-q")
	git("add", "README.md")
	git("commit", "-q", "-m", "Add the readme")
	if err := os.WriteFile(filepath.Join(folder, "README.md"), []byte("# Panel\n\nchanged line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	do := func(command protocol.Command) protocol.Output {
		t.Helper()
		output, err := controller.Do(ctx, command)
		if err != nil {
			t.Fatalf("%s: %v", command.Kind, err)
		}
		return output
	}
	project, valid := detail[protocol.Project](do(protocol.Command{Kind: "create_project", Data: protocol.ProjectsDraft{
		Name: "Panel workspace", Path: folder, Appearance: protocol.DefaultProjectsAppearance(), Source: protocol.ProjectsSource{Kind: "local"},
	}}).Data)
	if !valid {
		t.Fatal("the registered project was not returned")
	}
	// The scripted model supplies the reply without contacting this endpoint.
	provider := protocol.DefaultConversationProvider()
	provider.ID = protocol.NewProviderID()
	provider.Name, provider.Api = "Panel fixture", protocol.ConversationModelApiChatCompletions
	provider.Authentication, provider.Endpoint = protocol.AuthenticationApiKey, "http://127.0.0.1:9/v1"
	provider.Enabled, provider.DefaultModel = true, "fixture"
	model := protocol.DefaultConversationModel()
	model.ID, model.Context, model.Output = "fixture", 200000, 8192
	model.Reasoning, model.DefaultEffort = true, protocol.Effort{Kind: "none"}
	model.Efforts = []protocol.Effort{model.DefaultEffort}
	provider.Models = []protocol.ConversationModel{model}
	secret := protocol.NewSecret("fixture-key")
	do(protocol.Command{Kind: "save_provider", Data: protocol.CommandSaveProviderPayload{Provider: provider, Secret: &secret}})
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model, config.Effort = provider.ID, model.ID, model.DefaultEffort
	config.Mode, config.Permission = protocol.WorkModeCode, protocol.PermissionFull
	session, valid := detail[protocol.Session](do(protocol.Command{Kind: "create_session", Data: protocol.CommandCreateSessionPayload{Project: &project.ID, Config: &config}}).Data)
	if !valid {
		t.Fatal("the created session was not returned")
	}
	wait("the session in the sidebar", func() bool {
		r.OpenSession(session.ID.String())
		return app.Sidebar.Selected == session.ID.String() && r.workspace != nil && r.workspace.selected == session.Worktree && app.Panel.Session
	})
	wait("the worktree's changes", func() bool {
		pr := r.workspaceProject()
		return pr != nil && len(pr.Data.Changes) == 1
	})
	// Reading the worktree opened no tab by itself.
	if len(app.Panel.Tabs) != 0 {
		t.Fatalf("selecting the session opened tabs: %v", app.Panel.Tabs)
	}
	launcherLists("session", true, false)
	shot("panel-launcher-session")

	// History and Documents are not launcher rows. Their tabs, which a
	// turn's Undo and a document's card open, show their empty state; each
	// closes.
	for _, resource := range []struct {
		kind  panel.Kind
		empty string
		frame string
	}{{panel.History, "panel_history_empty", "panel-history-empty"}, {panel.Documents, "panel_documents_empty", "panel-documents-empty"}} {
		label := panel.ResourceOf(resource.kind).Label
		closes("session "+label, text(resource.empty), func() panel.Tab {
			app.PanelOpen = true
			app.Panel.Show(panel.Tab{Kind: resource.kind})
			settle()
			wait("the empty "+label+" tab", func() bool { return shown(text(resource.empty)) })
			shot(resource.frame)
			return app.Panel.Active
		})
	}
	if browserToolsCompiled {
		closes("session Browser", text("browser_empty"), browser)
	}
	closes("session Files", filepath.Base(folder), openKind(panel.Files))
	closes("session file", "README.md", show(panel.Tab{Kind: panel.Files, ID: "README.md"}))
	workspace := r.workspace.projects[session.Worktree]
	diff := panel.Tab{Kind: panel.Changes, ID: "README.md"}
	closes("session Git", diff.ID, func() panel.Tab {
		// Closing the diff clears its selection. A status read picks the first change without opening it.
		workspace.inspectGit()
		wait("the first Git change to be selected", func() bool { return workspace.panel.Git.Change() == diff.ID })
		if len(app.Panel.Tabs) != 0 {
			t.Fatalf("reading Git status opened tabs: %v", app.Panel.Tabs)
		}
		app.Panel.Open(panel.Changes)
		return diff
	})
	closes("session diff", diff.ID, show(diff))
	closes("session Artifact", "Code editor", artifact)
	closes("session Subagent", text("chat_child_unavailable"), child)
	// A changed worktree reported again does not reopen the closed diff.
	if err := os.WriteFile(filepath.Join(folder, "README.md"), []byte("# Panel\n\nchanged again\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	workspace.refresh()
	wait("the refreshed Git status", func() bool {
		return workspace.statusKnown && workspace.panel.Git.Change() == diff.ID
	})
	if len(app.Panel.Tabs) != 0 {
		t.Fatalf("a Git refresh reopened a closed tab: %v", app.Panel.Tabs)
	}

	// Terminal tab lifecycle moved to sailry-code's terminal desktop module.
	_ = config

	// Several tabs: closing one that is not shown keeps the shown one, and
	// closing the shown one moves to the first left.
	first, second, third := panel.Tab{Kind: panel.History}, panel.Tab{Kind: panel.Documents}, panel.Tab{Kind: panel.Files, ID: "README.md"}
	for _, tab := range []panel.Tab{first, second, third} {
		app.Panel.Show(tab)
	}
	app.PanelWidth = 480
	app.PanelOpen = true
	settle()
	button, found := strip(title(first))
	if !found {
		t.Fatalf("no History tab among three: %q", tester.Texts())
	}
	x, y := button.Bounds.X+button.Bounds.W-14, button.Bounds.Y+button.Bounds.H/2
	runtimeTestMove(tester, x, y)
	tester.Frame()
	runtimeTestClick(tester, x, y)
	settle()
	if !slices.Equal(app.Panel.Tabs, []panel.Tab{second, third}) || app.Panel.Active != third {
		t.Fatalf("closing a tab behind the shown one: %v, active %v", app.Panel.Tabs, app.Panel.Active)
	}
	tester.Key(ui.Cmd, ui.KeyW)
	settle()
	if !slices.Equal(app.Panel.Tabs, []panel.Tab{second}) || app.Panel.Active != second || !app.PanelOpen {
		t.Fatalf("⌘W on the shown tab of two: %v, active %v, open %v", app.Panel.Tabs, app.Panel.Active, app.PanelOpen)
	}

	// A relaunch restores the open tab and none of the closed ones.
	dir := t.TempDir()
	if err := shell.SavePrefs(dir, app.Prefs()); err != nil {
		t.Fatal(err)
	}
	again, err := NewWithAssembly(ctx, controller, preferences.ForStartup(profile), gitFixtureAssembly(testassembly.Full()))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	again.App.SetPrefs(shell.LoadPrefs(dir))
	again.OpenSession(session.ID.String())
	notifyWindow(again.App)
	relaunched := mountRuntimeTest(t, again.App.View, width, height, 1, "zh-CN", options)
	liveTesterScale(relaunched, "SAILRY_SNAPSHOTS")
	for range 8 {
		again.workers.Wait()
		relaunched.Advance(200 * time.Millisecond)
		relaunched.Frame()
	}
	if !slices.Equal(again.App.Panel.Tabs, []panel.Tab{second}) {
		t.Fatalf("the relaunched window's tabs: %v, want %v", again.App.Panel.Tabs, []panel.Tab{second})
	}
}

type panelReplyModel struct{ fantasy.LanguageModel }

func (panelReplyModel) Stream(context.Context, fantasy.Call) (fantasy.StreamResponse, error) {
	return func(yield func(fantasy.StreamPart) bool) {
		if yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, ID: "answer", Delta: "Kept the panel tabs."}) {
			yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop})
		}
	}, nil
}
