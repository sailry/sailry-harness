package live

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func newPromptsTestRuntime(t *testing.T) *Runtime {
	t.Helper()
	snapshot := conversationDefaultsSnapshot()
	snapshot.Providers[1].Models[0].Tools = true
	controller := client.New(&conversationTestTransport{snapshot: snapshot})
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), shell.Assembly{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })
	return r
}

func TestMountedHandoffAppendsToUnsentDraft(t *testing.T) {
	r := newPromptsTestRuntime(t)
	mount := (&windowViewHost{runtime: r}).mountConversation(view.ConversationSpec{
		Association: &view.ConversationAssociation{Namespace: "studio", Kind: "bot", ID: "handoff"},
		Profile:     &view.ComposerProfile{RequireTools: true},
	})
	t.Cleanup(mount.Close)
	window := ui.NewTester(func(c *ui.Context) { r.drain(c); mount.RenderComposer(c) }, 900, 400)
	window.SetLocale("en")
	window.Frame()
	if !mount.FillPrompt("Earlier draft") || !mount.AppendPrompt("Project handoff") {
		t.Fatal("composer refused the draft")
	}
	window.Frame()
	window.Frame()
	field, ok := window.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
	if !ok || field.Value != "Earlier draft\n\nProject handoff" || !mount.HasDraft() || mount.SelectedSession() != (protocol.SessionID{}) {
		t.Fatalf("append should retain editable text before admission: %q", field.Value)
	}
}

// A mount's Prompts show as capsules over the composer of its empty
// conversation, beside the host's ComposerAbove row; choosing one fills
// the editor and focuses it without sending.
func TestMountedConversationPrompts(t *testing.T) {
	r := newPromptsTestRuntime(t)
	host := &windowViewHost{runtime: r}
	mount := host.mountConversation(view.ConversationSpec{
		Association: &view.ConversationAssociation{Namespace: "studio", Kind: "document", ID: "prompts"},
		Profile:     &view.ComposerProfile{RequireTools: true, HideDevelopment: true},
		Prompts: func() []view.ConversationPrompt {
			return []view.ConversationPrompt{{Label: "Summarize", Text: "Summarize this document."}, {Label: "Translate"}, {Text: "no label"}}
		},
		ComposerAbove: func(c *ui.Context) { ui.ButtonBase(c.Key("above")).Label("above").Height(20) },
	})
	t.Cleanup(mount.Close)
	window := ui.NewTester(func(c *ui.Context) { r.drain(c); mount.RenderComposer(c) }, 900, 400)
	window.SetLocale("en")
	window.Frame()
	window.Frame()
	for _, name := range []string{"Summarize", "Translate", "above"} {
		if _, ok := window.AccessByRole(ui.RoleButton, name); !ok {
			t.Fatalf("no %q button: %v", name, window.Texts())
		}
	}
	if window.HasText("no label") {
		t.Error("a prompt without a label shows")
	}
	editor := i18n.In("en", "composer")
	if err := window.Click("Summarize"); err != nil {
		t.Fatal(err)
	}
	window.Frame()
	window.Frame()
	field, ok := window.AccessByRole(ui.RoleTextField, editor)
	if !ok || field.Value != "Summarize this document." {
		t.Fatalf("the editor holds %q, want the prompt's text", field.Value)
	}
	if !window.Focused(editor) {
		t.Error("the editor is not focused after choosing a prompt")
	}
	if mount.SelectedSession() != (protocol.SessionID{}) {
		t.Error("choosing a prompt started a session")
	}
	if err := window.Click("Translate"); err != nil {
		t.Fatal(err)
	}
	window.Frame()
	if field, _ := window.AccessByRole(ui.RoleTextField, editor); field.Value != "Translate" {
		t.Errorf("a prompt without Text put %q, want its label", field.Value)
	}
}

// The capsules show only over an empty conversation.
func TestMountedConversationPromptsOnlyWhileEmpty(t *testing.T) {
	r := newPromptsTestRuntime(t)
	mounted := &windowDockedConversation{runtime: r, spec: view.ConversationSpec{
		Prompts: func() []view.ConversationPrompt { return []view.ConversationPrompt{{Label: "Start"}} },
	}}
	empty := &viewmodel.Conversation{ID: "draft/prompts"}
	if mounted.promptSlot(empty, r.App.Composer(empty.ID)) == nil {
		t.Fatal("no prompts over an empty conversation")
	}
	started := &viewmodel.Conversation{ID: "draft/started", Turns: []conversation.Turn{{ID: "t1", User: "Hi"}}}
	if mounted.promptSlot(started, r.App.Composer(started.ID)) != nil {
		t.Error("prompts show over a conversation with turns")
	}
	mounted.spec.Prompts = nil
	if mounted.promptSlot(empty, r.App.Composer(empty.ID)) != nil {
		t.Error("prompts show without a Prompts callback")
	}
	if joinSlots(nil, nil) != nil {
		t.Error("joining no slots draws a row")
	}
}

// A fresh mount opens on a new draft: its header offers history and no New,
// whether or not HideNewSession is set; New only leaves a saved session.
func TestMountedConversationHideNewSession(t *testing.T) {
	for _, hide := range []bool{false, true} {
		r := newPromptsTestRuntime(t)
		host := &windowViewHost{runtime: r}
		mount := host.mountConversation(view.ConversationSpec{
			Association:    &view.ConversationAssociation{Namespace: "studio", Kind: "bot", ID: "continuous"},
			Profile:        &view.ComposerProfile{RequireTools: true, HideDevelopment: true},
			HideNewSession: hide,
		})
		window := ui.NewTester(func(c *ui.Context) {
			r.drain(c)
			ui.Row(c).Children(func() { mount.Header(c, "Bot") })
		}, 600, 200)
		window.SetLocale("en")
		window.Frame()
		window.Frame()
		if _, ok := window.AccessByRole(ui.RoleButton, i18n.In("en", "chat_connection_history")); !ok {
			t.Errorf("hide %v: no history control: %v", hide, window.Texts())
		}
		if _, ok := window.AccessByRole(ui.RoleButton, i18n.In("en", "chat_new")); ok {
			t.Errorf("hide %v: a new draft offers New", hide)
		}
		mount.Close()
	}
}
