package live

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestMountedComposerCapturesAndRestoresAssociationAtSend(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	project := protocol.ProjectID{3}
	tree := protocol.WorktreeID{9}
	snapshot.Projects = []protocol.Project{{ID: project, Name: "Studio", Path: "/studio"}}
	snapshot.Worktrees = []protocol.Worktree{{ID: tree, Project: &project, Main: true, Path: "/studio"}}
	source := &conversationTestTransport{snapshot: snapshot}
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
	mount := func(source *conversationTestTransport, spec view.ConversationSpec) (*Runtime, view.Conversation, *ui.Tester) {
		t.Helper()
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
		conv := (&windowViewHost{runtime: r}).mountConversation(spec)
		if conv.RenderComposer == nil {
			t.Fatal("conversation did not mount")
		}
		t.Cleanup(conv.Close)
		window := ui.NewTester(func(c *ui.Context) { r.drain(c); conv.RenderComposer(c) }, 700, 460)
		window.SetLocale("en")
		return r, conv, window
	}
	folder, reads := "initial", 0
	key := view.ConversationAssociation{Namespace: "test", Kind: "creation", ID: "stable"}
	spec := view.ConversationSpec{Association: &key, Project: project.String(), Match: func(s view.Session) bool {
		return s.Association != nil && strings.SplitN(s.Association.ID, "/", 2)[0] == "stable"
	}, AssociationAtSend: func() string { reads++; return "stable/" + folder }}
	r, conv, window := mount(source, spec)
	const draft = "Keep this draft unchanged"
	if !conv.FillPrompt(draft) {
		t.Fatal("could not fill first draft")
	}
	window.Frame()
	var draftID string
	for id := range r.pluginViews.drafts {
		draftID = id
	}
	folder = "chosen-before-send"
	window.Frame()
	if draftID == "" || r.App.Composer(draftID).Draft != draft || reads != 0 {
		t.Fatalf("folder changes affected the draft or read the callback: %q, %d", draftID, reads)
	}
	click(t, window, ui.RoleButton, i18n.In("en", "send"))
	folder = "changed-after-send"
	for range 3 {
		r.workers.Wait()
		window.Frame()
	}
	if reads != 1 || len(r.pluginViews.drafts) != 0 || key.ID != "stable" {
		t.Fatalf("first send did not adopt the captured session: reads=%d, drafts=%v, key=%+v", reads, r.pluginViews.drafts, key)
	}
	source.mu.Lock()
	var sent *protocol.ConversationStart
	for _, req := range source.requests {
		if req.Command.Kind == "start_session" {
			sent = req.Command.Data.(*protocol.ConversationStart)
		}
	}
	saved := source.sessions[protocol.SessionID{9}]
	source.mu.Unlock()
	if sent == nil || sent.Association == nil || *sent.Association != (protocol.ConversationAssociation{Namespace: key.Namespace, Kind: key.Kind, ID: "stable/chosen-before-send"}) || sent.Message.Text != draft {
		t.Fatalf("first send did not capture separately from the message: %+v", sent)
	}

	// Reopen from the session's persisted values with a different folder selected.
	wire, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	var reopened protocol.Session
	if err := json.Unmarshal(wire, &reopened); err != nil {
		t.Fatal(err)
	}
	wrongScope := reopened
	wrongScope.ID = protocol.SessionID{12}
	wrongAssociation := *reopened.Association
	wrongAssociation.Kind = "other"
	wrongScope.Association = &wrongAssociation
	snapshot.Sessions = []protocol.Session{reopened, wrongScope}
	restoredSource := &conversationTestTransport{snapshot: snapshot}
	restored, restoredMount, restoredWindow := mount(restoredSource, spec)
	if !restoredMount.FillPrompt("Follow up") || restored.App.Composer(saved.ID.String()).Draft != "Follow up" || len(restored.pluginViews.drafts) != 0 {
		t.Fatal("reopening failed to find the captured association in its scope")
	}
	restoredWindow.Frame()
	click(t, restoredWindow, ui.RoleButton, i18n.In("en", "send"))
	restored.workers.Wait()
	restoredWindow.Frame()
	if reads != 1 {
		t.Fatalf("a follow-up recaptured the association: %d calls", reads)
	}
	restoredSource.mu.Lock()
	defer restoredSource.mu.Unlock()
	for _, req := range restoredSource.requests {
		if input, ok := detail[protocol.CommandSubmitTurnPayload](req.Command.Data); req.Command.Kind == "submit_turn" && ok && input.Session == saved.ID && input.Message.Text == "Follow up" {
			return
		}
	}
	t.Fatal("follow-up did not submit to the restored session")
}
