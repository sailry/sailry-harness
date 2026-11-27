package live

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWelcomeCardProductOverrideAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	product := []preferences.WelcomeCard{{Title: "Studio", Navigate: string(shell.SettingsPage)}}
	custom := preferences.WelcomeCard{Title: "My shortcut", FillPrompt: "Sketch the chapter"}
	r, window := welcomeMarkWindow(t, path)
	r.App.Messages.DefaultCards = product
	window.Frame()
	click(t, window, ui.RoleButton, "Studio")
	if r.App.Page != shell.SettingsPage {
		t.Fatal("navigation did not open settings")
	}
	r.App.Navigate(shell.ConversationPage)
	r.App.Messages.WelcomeCards = map[int]preferences.WelcomeCard{0: custom}
	window.Frame()
	click(t, window, ui.RoleButton, custom.Title)
	comp := r.App.Composer(r.App.Sidebar.Selected)
	if comp.Draft != custom.FillPrompt || r.App.Page != shell.ConversationPage {
		t.Fatalf("filled draft %q on %v", comp.Draft, r.App.Page)
	}
	if !window.HasText(i18n.In("en", "welcome_build")) {
		t.Fatal("an unconfigured slot lost its default")
	}
	r.workers.Wait()
	if got := preferences.Open(path).Data.WelcomeCards; len(got) != 1 || got[0] != custom {
		t.Fatalf("persisted slots: %+v", got)
	}
	_ = r.Close()
	r, window = welcomeMarkWindow(t, path)
	r.App.Messages.DefaultCards = product
	window.Frame()
	if !window.HasText(custom.Title) {
		t.Fatal("reopened window lost user override")
	}
	delete(r.App.Messages.WelcomeCards, 0)
	window.Frame()
	r.workers.Wait()
	if !window.HasText("Studio") || len(preferences.Open(path).Data.WelcomeCards) != 0 {
		t.Fatal("reset should reveal the product and remove the override from disk")
	}
}

func TestMountedComposerPresentationAndAssociation(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	project := protocol.ProjectID{3}
	snapshot.Projects = []protocol.Project{{ID: project, Name: "Studio", Path: "/studio"}}
	tree := protocol.WorktreeID{9}
	snapshot.Worktrees = []protocol.Worktree{{ID: protocol.WorktreeID{7}, Main: true}, {ID: tree, Project: &project, Main: true, Path: "/studio"}}
	snapshot.Providers[1].Models[0].Tools = true
	source := &conversationTestTransport{snapshot: snapshot}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), shell.Assembly{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })
	host := &windowViewHost{runtime: r}
	key := view.ConversationAssociation{Namespace: "studio", Kind: "document", ID: "first"}
	mount := host.mountConversation(view.ConversationSpec{Association: &key, Project: project.String(), Profile: &view.ComposerProfile{RequireTools: true, HideDevelopment: true},
		ComposerTop:     func(c *ui.Context) { ui.Text(c, "Document context") },
		ComposerToolbar: func(c *ui.Context) { ui.Text(c, "Studio controls") },
	})
	if mount.FillPrompt == nil || !mount.FillPrompt("Draft 文本") {
		t.Fatal("could not fill the native draft")
	}
	window := ui.NewTester(mount.RenderComposer, 430, 720)
	window.SetLocale("en")
	window.Frame()
	window.Frame()
	if !window.HasText("Document context") || !window.HasText("Studio controls") {
		t.Fatalf("missing composer slots: %q", window.Texts())
	}
	if window.HasText(i18n.In("en", "chat_sidebar_empty")) || window.HasText(i18n.In("en", "composer_permission_ask")) {
		t.Fatal("composer-only surface rendered transcript or development controls")
	}
	field, ok := window.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
	if !ok || !field.Focused {
		t.Fatal("native composer did not receive focus")
	}
	if len(r.conversationCreations) != 0 {
		t.Fatal("fill submitted a conversation")
	}
	// A product can reuse the caller-owned spec for another panel. This
	// mounted draft must retain its original binding on the real first send.
	expected := key
	key.ID = "next panel"
	window.Key(0, ui.KeyEnter)
	window.Frame()
	r.workers.Wait()
	source.mu.Lock()
	var first *protocol.ConversationStart
	for _, request := range source.requests {
		if request.Command.Kind == "start_session" {
			input, valid := detail[protocol.ConversationStart](request.Command.Data)
			if valid {
				first = &input
			}
		}
	}
	source.mu.Unlock()
	if first == nil || first.Association == nil || *first.Association != expected || first.Message.Text != "Draft 文本" {
		t.Fatalf("unexpected first send: %+v", first)
	}
	if first.Project == nil || *first.Project != project || first.Worktree == nil || *first.Worktree != tree || first.Config == nil || first.Config.Provider != snapshot.Providers[1].ID || first.Execution != protocol.ConversationExecutionModel || first.Config.Permission != protocol.PermissionAsk {
		t.Fatalf("wrong first turn project, tree, model or permission: %+v", first)
	}
	invalid := host.mountConversation(view.ConversationSpec{Association: &key, Project: protocol.ProjectID{99}.String()})
	if invalid.Render != nil {
		t.Fatal("unknown project mounted")
	}
	blocked := host.mountConversation(view.ConversationSpec{Association: &key, Project: project.String(), Profile: &view.ComposerProfile{RequireTools: true, HideDevelopment: true, MatchModel: func(view.ComposerModel) bool { return false }}})
	defer blocked.Close()
	if !blocked.FillPrompt("keep my draft") {
		t.Fatal("unmatched model discarded draft")
	}
	empty := ui.NewTester(blocked.RenderComposer, 360, 360)
	empty.SetLocale("en")
	empty.Frame()
	empty.Frame()
	label := i18n.In("en", "composer_no_model")
	if !empty.HasText(label) {
		t.Fatal("missing model state")
	}
	if _, ok := empty.AccessByRole(ui.RoleButton, label); ok {
		t.Fatal("model setup was offered without a registered settings page")
	}
	empty.Key(0, ui.KeyEnter)
	empty.Frame()
	r.workers.Wait()
	source.mu.Lock()
	defer source.mu.Unlock()
	var starts int
	for _, request := range source.requests {
		if request.Command.Kind == "start_session" {
			starts++
		}
	}
	if starts != 1 {
		t.Fatalf("unqualified model sent a turn: %d starts", starts)
	}
	other := key
	other.ID = "other"
	filter := &windowDockedConversation{spec: view.ConversationSpec{Association: &key}}
	if !filter.match(protocol.Session{Association: &key}) || filter.match(protocol.Session{Association: &other}) || filter.match(protocol.Session{}) || filter.match(protocol.Session{Association: &key, Archived: true}) {
		t.Fatal("history crossed the association or archive boundary")
	}
	mount.Close()
	if mount.FillPrompt("late edit") {
		t.Fatal("closed mount accepted an edit")
	}
}

func TestMountedComposerInlineToolbarAndFirstSend(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	provider := &snapshot.Providers[1]
	provider.Models[0].Tools = true
	alternate := provider.Models[0]
	alternate.ID = "alternate-model"
	provider.Models = append(provider.Models, alternate)
	source := &conversationTestTransport{snapshot: snapshot, failure: protocol.ErrorCodeInvalidRequest}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), shell.Assembly{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })
	host := &windowViewHost{runtime: r}
	parameter, reads := "docx", 0
	slot := func(extra string) func(*ui.Context) {
		return func(c *ui.Context) {
			ui.Row(c.Key("options")).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.ButtonBase(c.Key("project")).Label("Studio project").Size(80, 32)
				ui.ButtonBase(c.Key("format")).Label("Studio format").Size(70, 32)
				ui.ButtonBase(c.Key("extra")).Label(extra).Size(32, 32)
			})
		}
	}
	mount := host.mountConversation(view.ConversationSpec{
		Association:     &view.ConversationAssociation{Namespace: "studio", Kind: "document", ID: "inline"},
		Profile:         &view.ComposerProfile{RequireTools: true, HideDevelopment: true},
		ComposerToolbar: slot("Secondary"), ComposerToolbarCompact: slot("More"),
		FirstMessageContext: func() string { reads++; return "Format: " + parameter },
	})
	defer mount.Close()
	const draft = "Write the report from my notes"
	if !mount.FillPrompt(draft) {
		t.Fatal("could not fill draft")
	}
	var draftID string
	for id := range r.pluginViews.drafts {
		draftID = id
	}
	comp := r.App.Composer(draftID)
	render := func(c *ui.Context) { r.drain(c); mount.RenderComposer(c) }
	for _, layout := range []struct {
		width         int
		extra, absent string
	}{{700, "Secondary", "More"}, {380, "More", "Secondary"}} {
		window := ui.NewTester(render, layout.width, 460)
		window.SetLocale("en")
		window.Frame()
		window.Frame()
		attach, ok := window.AccessByRole(ui.RoleButton, i18n.In("en", "composer_attachment"))
		if !ok {
			t.Fatal("missing Attach")
		}
		lastX := attach.Bounds.X
		for _, label := range []string{"Studio project", "Studio format", layout.extra, i18n.In("en", "send")} {
			button, ok := window.AccessByRole(ui.RoleButton, label)
			if !ok || attach.Bounds.Y != button.Bounds.Y || button.Bounds.X <= lastX || button.Bounds.X+button.Bounds.W > float32(layout.width) {
				t.Fatalf("width %d: %q=%+v is not on Attach row %+v", layout.width, label, button.Bounds, attach.Bounds)
			}
			lastX = button.Bounds.X
		}
		if _, ok := window.AccessByRole(ui.RoleButton, layout.absent); ok {
			t.Fatalf("wrong toolbar slot at width %d", layout.width)
		}
	}
	if reads != 0 {
		t.Fatal("read settings before send")
	}
	window := ui.NewTester(render, 700, 460)
	window.SetLocale("en")
	window.Frame()
	click(t, window, ui.RoleMenuButton, provider.Models[0].ID)
	window.Advance(300 * time.Millisecond)
	click(t, window, ui.RoleMenuItem, alternate.ID)
	if comp.Model != modelKey(provider.ID, alternate.ID) {
		t.Fatalf("mounted model picker chose %q", comp.Model)
	}
	parameter = "xlsx"
	click(t, window, ui.RoleButton, i18n.In("en", "send"))
	r.workers.Wait()
	window.Frame()
	if comp.Draft != draft || r.conversationCreations[draftID] != nil || reads != 1 {
		t.Fatalf("rejected first send: draft=%q, reads=%d", comp.Draft, reads)
	}
	source.mu.Lock()
	source.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "start_session" {
			return link.Response{}, false
		}
		out := source.admitStart(req)
		turn := out.Data.(protocol.QueuedTurn)
		session := source.sessions[turn.Session]
		session.Association = req.Command.Data.(*protocol.ConversationStart).Association
		source.sessions[session.ID] = session
		return link.Response{Output: out}, true
	}
	source.mu.Unlock()
	parameter = "pptx"
	click(t, window, ui.RoleButton, i18n.In("en", "send"))
	for range 3 {
		r.workers.Wait()
		window.Frame()
	}
	if reads != 2 || comp.Draft != "" || r.conversationCreations[draftID] != nil {
		t.Fatalf("retry did not settle: reads=%d, draft=%q", reads, comp.Draft)
	}
	source.mu.Lock()
	defer source.mu.Unlock()
	var first []string
	for _, req := range source.requests {
		if req.Command.Kind == "start_session" {
			start := req.Command.Data.(*protocol.ConversationStart)
			if start.Config == nil || start.Config.Provider != provider.ID || start.Config.Model != alternate.ID {
				t.Fatalf("first send lost the explicitly selected model: %+v", start.Config)
			}
			first = append(first, start.Message.Text)
		}
	}
	if len(first) != 2 || first[0] != draft+"\n\nFormat: xlsx" || first[1] != draft+"\n\nFormat: pptx" {
		t.Fatalf("first-send payloads=%q, reads=%d", first, reads)
	}
}
