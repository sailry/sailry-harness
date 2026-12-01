package live

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWindowConversationReadOnlyHistorySelection(t *testing.T) {
	writable, legacy, archived, unlisted := protocol.SessionID{1}, protocol.SessionID{2}, protocol.SessionID{3}, protocol.SessionID{4}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{5}
	for _, id := range []protocol.SessionID{writable, legacy, archived} {
		s := protocol.DefaultSession()
		s.ID, s.Revision, s.Archived = id, 1, id == archived
		snapshot.Sessions = append(snapshot.Sessions, s)
	}
	r, services, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	var legacyWritable bool
	spec := view.ConversationSpec{
		Draft: &view.ConversationDraft{},
		Match: func(session view.Session) bool {
			return session.ID == writable || legacyWritable && session.ID == legacy
		},
		ReadOnlyHistory: func(view.Session) bool { return true },
	}
	mounted := &windowDockedConversation{runtime: r, spec: spec}
	defer mounted.close()
	if got := mounted.target(); got == nil || got.ID != writable.String() || mounted.readOnlyHistory {
		t.Fatal("history-only record displaced the writable automatic selection")
	}
	listed := mounted.sessions()
	if len(listed) != 3 || listed[0].ID != archived || listed[1].ID != legacy || listed[2].ID != writable {
		t.Fatalf("history picker listed %v, want the writable, legacy and archived sessions once each", listed)
	}
	pending := protocol.DefaultSession()
	pending.ID = unlisted
	r.admittedSessions[unlisted.String()] = pending
	if !mounted.focusSession(archived) || !mounted.readOnlyHistory || mounted.selectedSession() != archived || mounted.focusSession(unlisted) {
		t.Fatal("explicit archived history must open read-only and admission-only records stay unavailable")
	}
	other := r.App.Composer(legacy.String())
	other.Draft = "Owned by another view"
	if !mounted.focusSession(legacy) || mounted.selectedSession() != legacy || !mounted.readOnlyHistory || mounted.hasDraft() {
		t.Fatal("explicit focus did not open read-only history, or claimed another view's draft")
	}
	legacyWritable = true
	mounted.target()
	if !mounted.readOnlyHistory {
		t.Fatal("history became writable without an explicit selection")
	}
	if !mounted.focusSession(legacy) || mounted.readOnlyHistory {
		t.Fatal("explicit focus did not prefer the writable match")
	}
	legacyWritable = false
	if !mounted.focusSession(legacy) || !mounted.readOnlyHistory {
		t.Fatal("explicit focus did not re-check scope")
	}
	spec.HideNewSession = true
	continuousHistory := services.MountConversation(spec)
	if continuousHistory.ResumeConversation == nil || !continuousHistory.FocusSession(legacy) {
		t.Fatal("continuous mount could not open history")
	}
	continuousHistory.ResumeConversation()
	if continuousHistory.SelectedSession() != writable || other.Draft != "Owned by another view" {
		t.Fatal("resuming history displaced the current conversation or an independent draft")
	}
	continuousHistory.Close()
	r.recordSessionRemovals([]protocol.SessionID{legacy})
	if mounted.selectedSession() != (protocol.SessionID{}) || mounted.focusSession(legacy) {
		t.Fatal("removed history remained selected or focusable")
	}
	if got := mounted.target(); got == nil || got != mounted.draft || mounted.readOnlyHistory || mounted.hasDraft() || other.Draft != "Owned by another view" {
		t.Fatal("invalid history did not return to a separate, empty draft")
	}
	if got := mounted.target(); got != mounted.draft || mounted.selectedSession() != (protocol.SessionID{}) {
		t.Fatal("invalid history fell through to an unrelated automatic selection")
	}
	pinned := services.MountConversation(view.ConversationSpec{Session: writable, ReadOnlyHistory: spec.ReadOnlyHistory})
	if pinned.Render == nil || pinned.FocusSession != nil || pinned.SelectedSession() != writable {
		t.Fatal("pinned mount accepted history navigation")
	}
	pinned.Close()
	admitted := true
	read := services.MountConversation(view.ConversationSpec{Session: writable, ReadOnly: true, Match: func(s view.Session) bool { return admitted && s.ID == writable }})
	if read.Render == nil || read.FocusSession != nil || read.SelectedSession() != writable || read.HasDraft() {
		t.Fatal("invalid fixed transcript mount")
	}
	defer read.Close()
	admitted = false
	if read.SelectedSession() != (protocol.SessionID{}) || read.HasDraft() {
		t.Fatal("read-only transcript outlived its admission or acquired a draft")
	}
	if invalid := services.MountConversation(view.ConversationSpec{ReadOnly: true, Draft: &view.ConversationDraft{}, Match: spec.Match}); invalid.Render != nil {
		t.Fatal("an unpinned transcript could create a draft")
	}
}

func TestDockedMissingSessionReturnsToItsOwnDraft(t *testing.T) {
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	first, second := protocol.DefaultSession(), protocol.DefaultSession()
	first.ID, second.ID = protocol.SessionID{2}, protocol.SessionID{3}
	snapshot.Sessions = []protocol.Session{first, second}
	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	mounted := &windowDockedConversation{runtime: r, spec: view.ConversationSpec{Draft: &view.ConversationDraft{}, Match: func(view.Session) bool { return true }}}
	defer mounted.close()

	if !mounted.focusSession(first.ID) || mounted.focusSession(protocol.SessionID{99}) {
		t.Fatal("unexpected result opening an existing then a missing session")
	}
	draft := mounted.target()
	if draft == nil || draft != mounted.draft || mounted.selectedSession() != (protocol.SessionID{}) {
		t.Fatal("stale history selection did not open the draft")
	}
	r.App.Composer(draft.ID).Draft = "Retain this prompt"
	if !mounted.focusSession(first.ID) {
		t.Fatal("could not reopen existing session")
	}
	r.recordSessionRemovals([]protocol.SessionID{first.ID})
	if got := mounted.target(); got != draft || mounted.selectedSession() != (protocol.SessionID{}) || r.App.Composer(draft.ID).Draft != "Retain this prompt" {
		t.Fatal("removing the selected session did not restore this mount's draft")
	}
}

func TestWindowConversationReadOnlyHistoryTranscript(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		id, project := protocol.SessionID{1}, protocol.ProjectID{3}
		legacy := protocol.DefaultSession()
		legacy.ID, legacy.Revision, legacy.Project, legacy.Activity.Title = id, 1, &project, "Legacy project history"
		inventory := protocol.DefaultSnapshot()
		inventory.Node, inventory.Sessions = protocol.NodeID{2}, []protocol.Session{legacy}
		inventory.Projects = []protocol.Project{{ID: project, Name: "Legacy project", Path: "/legacy"}}
		history := protocol.DefaultConversationSnapshot()
		history.Node, history.Sequence, history.Page = inventory.Node, 1, cacheTestPage(id, 1, "Recorded legacy prompt")
		history.Page.Runs[0].Status = protocol.ConversationStatusFailed
		var requests struct {
			sync.Mutex
			writes []string
		}
		source := &liveWorkspaceBenchmarkTransport{
			conversationTestTransport: conversationTestTransport{snapshot: inventory, handle: func(request protocol.Request) (link.Response, bool) {
				if !strings.HasPrefix(request.Command.Kind, "read_") {
					requests.Lock()
					requests.writes = append(requests.writes, request.Command.Kind)
					requests.Unlock()
				}
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable}}, true
			}}, conversations: map[protocol.SessionID]protocol.ConversationSnapshot{id: history},
		}
		controller := client.New(source)
		if err := controller.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer controller.Close()
		r, err := NewWithPreferences(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "preferences.json")))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		mounted := &windowDockedConversation{runtime: r, spec: view.ConversationSpec{
			Draft:                &view.ConversationDraft{},
			Match:                func(session view.Session) bool { return session.Project == nil },
			ReadOnlyHistory:      func(session view.Session) bool { return session.ID == id },
			HideWelcomeShortcuts: true,
		}}
		defer mounted.close()
		// A separate writable view can have optimistic UI; history must not
		// show it or initialize a composer for the legacy session.
		r.composerOutgoing = map[string]*conversationOutgoing{
			id.String(): {input: conversation.Turn{ID: "local", User: "Unadmitted local text", InputOnly: true}},
		}
		tester := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			r.beginConversationFrame()
			ui.Column(c).Fill().Children(func() {
				ui.Row(c).Children(func() { mounted.header(c, "Assistant") })
				mounted.render(c)
			})
			r.finishFrame()
			r.finishConversationFrame()
		}, 640, 680, "en")
		label := func(key string) string { return i18n.In("en", key) }
		click := func(name string) {
			t.Helper()
			if err := tester.Click(name); err != nil {
				t.Fatalf("click %q: %v, texts: %v", name, err, tester.Texts())
			}
			tester.Frame()
		}
		tester.Frame()
		if mounted.selectedSession() != (protocol.SessionID{}) || mounted.draft == nil {
			t.Fatal("history-only match was automatically opened")
		}
		other := r.App.Composer(id.String())
		other.Draft = "Retained in a different surface"
		initialized := r.composerInitialized[id.String()]
		click(label("chat_connection_history"))
		click(legacy.Activity.Title)
		// Reading the journal and preparing its projection can each wake a
		// separate frame. Drive both stages before inspecting the transcript.
		for range 8 {
			synctest.Wait()
			tester.Frame()
			if tester.HasText("Accepted reply") {
				break
			}
		}
		if mounted.selectedSession() != id || !tester.HasText("Recorded legacy prompt") || !tester.HasText("Accepted reply") || tester.HasText("Unadmitted local text") {
			t.Fatalf("history did not render only the Node's record: %v", tester.Texts())
		}
		for _, key := range []string{"composer", "message_edit", "chat_fork", "chat_rewind", "chat_retry", "turn_changes_undo", "controller_login_restore"} {
			if _, found := tester.Access(label(key)); found {
				t.Fatalf("history exposed %q", key)
			}
		}
		if r.composerInitialized[id.String()] != initialized || r.App.DraftComposer(id.String()) != other || other.Draft != "Retained in a different surface" {
			t.Fatal("history initialized or changed another surface's composer")
		}
		var retained *conversation.Turn
		for cv := range r.conversationPresentations {
			if cv.ID == id.String() && len(cv.Turns) == 1 {
				retained = &cv.Turns[0]
			}
		}
		if retained == nil {
			t.Fatal("history did not retain its projected record")
		}
		tester.Frame()
		for cv := range r.conversationPresentations {
			if cv.ID == id.String() && (len(cv.Turns) != 1 || &cv.Turns[0] != retained) {
				t.Fatal("unchanged frame rebuilt the transcript")
			}
		}
		click(label("chat_new"))
		synctest.Wait()
		comp := r.App.DraftComposer(mounted.draftID)
		if mounted.selectedSession() != (protocol.SessionID{}) || mounted.readOnlyHistory || comp == nil || comp.Project != "" || !tester.HasText(label("welcome_title")) {
			t.Fatalf("New did not open a global draft: %v", tester.Texts())
		}
		if r.conversationFeeds[id] != nil || r.conversationWatches[id] != nil || len(r.conversationPresentations) != 0 {
			t.Fatal("leaving history retained the transcript or its watch")
		}
		requests.Lock()
		defer requests.Unlock()
		if len(requests.writes) != 0 {
			t.Fatalf("opening and leaving history made unexpected requests: %v", requests.writes)
		}
	})
}
