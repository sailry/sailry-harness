package live

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/style"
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
	if mounted.target() != nil || !mounted.readOnlyHistory || mounted.selectedSession() != legacy {
		t.Fatal("remote rotation did not keep the same transcript read-only")
	}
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

// Standalone surfaces do not mount App.View. Deliver real worker notifications
// to their session subscription and retire feeds after the UI has settled.
func mountDockedTest(c *ui.Context, mounted *windowDockedConversation, draw func()) {
	r := mounted.runtime
	r.beginConversationFrame()
	pending := true
	key := ui.NewSignal(mounted.currentSurface())
	ui.OnCleanup(r.delivery.bind(c.Post, func(feeds map[string]struct{}) {
		r.beginConversationFrame()
		pending = true
		next := mounted.currentSurface()
		if key.Peek() != next {
			key.Set(next)
		} else {
			r.App.NotifySession(next.id)
		}
	}))
	ui.DynamicOn(key.Get, func(dockedSurfaceKey) { draw() })
	ui.AfterFrame(func() {
		if pending {
			pending = false
			r.finishFrame()
			r.finishConversationFrame()
		}
	})
}

func TestWindowConversationReadOnlyHistoryTranscript(t *testing.T) {
	synctestWithRaster(t, func(t *testing.T) {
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
			mountDockedTest(c, mounted, func() {
				ui.Column().Style(style.Size(style.Fill)).Children(func() {
					ui.Row().Children(func() { mounted.header(c, "Assistant") })
					mounted.render(c)
				})
			})
		}, 640, 680, "en")
		defer tester.Close()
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
			if _, found := tester.AccessNamed(label(key)); found {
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

func TestDockedConversationHistoryDisplaysSingleLineTitleOrPreview(t *testing.T) {
	synctestWithRaster(t, func(t *testing.T) {
		now := time.Now()
		fiveMinAgo := now.Add(-5 * time.Minute).UnixMilli()
		twoHoursAgo := now.Add(-2 * time.Hour).UnixMilli()

		genericID := protocol.SessionID{11}
		emptyID := protocol.SessionID{12}
		titledID := protocol.SessionID{13}
		userOnlyID := protocol.SessionID{14}

		mkRun := func(id protocol.SessionID, turnByte byte, finishedMs int64) *protocol.ConversationRun {
			run := protocol.DefaultConversationRun()
			run.Session = id
			run.Turn = protocol.TurnID{turnByte}
			run.Revision = 1
			run.Sequence = 1
			run.Status = protocol.ConversationStatusCompleted
			run.FinishedMs = &finishedMs
			return &run
		}

		generic := protocol.DefaultSession()
		generic.ID, generic.Revision, generic.Activity.Title = genericID, 1, "千问"
		generic.Activity.Run = mkRun(genericID, 1, fiveMinAgo)

		emptyTitle := protocol.DefaultSession()
		emptyTitle.ID, emptyTitle.Revision, emptyTitle.Activity.Title = emptyID, 1, ""
		emptyTitle.Activity.Run = mkRun(emptyID, 2, twoHoursAgo)

		titled := protocol.DefaultSession()
		titled.ID, titled.Revision, titled.Activity.Title = titledID, 1, "Fix model picker"
		titled.Activity.Run = mkRun(titledID, 3, fiveMinAgo)

		userOnly := protocol.DefaultSession()
		userOnly.ID, userOnly.Revision, userOnly.Activity.Title = userOnlyID, 1, ""
		userOnly.Activity.Run = mkRun(userOnlyID, 4, fiveMinAgo)

		inventory := protocol.DefaultSnapshot()
		inventory.Node = protocol.NodeID{7}
		inventory.Sessions = []protocol.Session{generic, emptyTitle, titled, userOnly}

		var requestedIDs []protocol.SessionID
		var reqMu sync.Mutex
		genericReply := "## Hello\n\n**World** from bot"
		emptyReply := "Follow up `config.go` [details](https://example.com)"

		userOnlyPage := protocol.DefaultConversationPage()
		userOnlyPage.Session, userOnlyPage.Revision = userOnlyID, 1
		userOnlyPage.Runs = []protocol.ConversationRun{*userOnly.Activity.Run}
		userOnlyPage.Entries = []protocol.ConversationEntry{{
			ID:       "u1",
			Turn:     userOnly.Activity.Run.Turn,
			Sequence: 1,
			Author:   "user",
			Parts:    []protocol.ConversationPart{{Kind: "text", Data: "Pending user question\nwith newline"}},
		}}
		userOnlySnap := protocol.DefaultConversationSnapshot()
		userOnlySnap.Node, userOnlySnap.Sequence, userOnlySnap.Page = inventory.Node, 1, userOnlyPage

		source := &liveWorkspaceBenchmarkTransport{
			conversationTestTransport: conversationTestTransport{
				snapshot: inventory,
				handle: func(request protocol.Request) (link.Response, bool) {
					if request.Command.Kind != "read_activity" {
						return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable}}, true
					}
					payload, ok := request.Command.Data.(*protocol.CommandReadActivityPayload)
					if !ok {
						t.Errorf("read_activity data type = %T, want *protocol.CommandReadActivityPayload", request.Command.Data)
						return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest}}, true
					}
					reqMu.Lock()
					requestedIDs = append(requestedIDs, payload.Sessions...)
					reqMu.Unlock()
					var out []protocol.ActivityPreview
					for _, id := range payload.Sessions {
						switch id {
						case genericID:
							out = append(out, protocol.ActivityPreview{Session: id, Text: &genericReply})
						case emptyID:
							out = append(out, protocol.ActivityPreview{Session: id, Text: &emptyReply})
						case userOnlyID:
							out = append(out, protocol.ActivityPreview{Session: id})
						}
					}
					return link.Response{Output: protocol.Output{Kind: "activity", Data: out}}, true
				},
			},
			conversations: map[protocol.SessionID]protocol.ConversationSnapshot{
				userOnlyID: userOnlySnap,
			},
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

		mounted := &windowDockedConversation{
			runtime: r,
			spec: view.ConversationSpec{
				Draft: &view.ConversationDraft{},
				Match: func(view.Session) bool { return true },
				Identity: func() view.ConversationIdentity {
					return view.ConversationIdentity{Name: "千问"}
				},
			},
		}
		defer mounted.close()

		opts := uitest.Quiet
		opts.Now = now
		tester := uitest.New(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			mountDockedTest(c, mounted, func() {
				ui.Column().Style(style.Size(style.Fill)).Children(func() {
					ui.Row().Children(func() { mounted.header(c, "") })
					mounted.render(c)
				})
			})
		}, 640, 680, uitest.Scale, "en", opts)
		defer tester.Close()

		tester.Frame()
		synctest.Wait()
		tester.Frame()
		if err := tester.Click(i18n.In("en", "chat_connection_history")); err != nil {
			t.Fatalf("open history: %v, texts: %v", err, tester.Texts())
		}
		for range 8 {
			synctest.Wait()
			tester.Frame()
			if tester.HasText("Hello World from bot") && tester.HasText("Pending user question with newline") {
				break
			}
		}

		if !tester.HasText("Hello World from bot") {
			t.Fatalf("generic title did not resolve to single-line read_activity preview: %v", tester.Texts())
		}
		if tester.HasText("千问") {
			t.Fatalf("bare identity name should be replaced by message preview: %v", tester.Texts())
		}
		if !tester.HasText("Follow up config.go details") {
			t.Fatalf("empty title did not resolve to normalized preview: %v", tester.Texts())
		}
		if !tester.HasText("Fix model picker") {
			t.Fatalf("distinct session title missing: %v", tester.Texts())
		}
		if !tester.HasText("Pending user question with newline") {
			t.Fatalf("user-only cached fallback missing: %v", tester.Texts())
		}
		if !tester.HasText("5m") || !tester.HasText("2h") {
			t.Fatalf("expected relative age details (5m, 2h), got: %v", tester.Texts())
		}

		reqMu.Lock()
		requested := slices.Clone(requestedIDs)
		reqMu.Unlock()
		if slices.Contains(requested, titledID) {
			t.Fatalf("read_activity should not be requested for sessions with distinct titles: %v", requested)
		}

		// Search matches against the fetched message preview text.
		tester.Type("World from bot")
		tester.Frame()
		if !tester.HasText("Hello World from bot") || tester.HasText("Fix model picker") {
			t.Fatalf("history search did not filter by message preview: %v", tester.Texts())
		}
	})
}

func TestWindowConversationSelectsNewestCreationOrderFromDescSnapshot(t *testing.T) {
	older, newer := protocol.SessionID{11}, protocol.SessionID{12}
	assoc := &protocol.ConversationAssociation{Namespace: "studio", Kind: "writing", ID: "writing-p1"}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{5}
	// Real SQLite ReadSessions returns rows in ORDER BY rowid DESC (newest first).
	sNew := protocol.DefaultSession()
	sNew.ID, sNew.Revision, sNew.CreationOrder, sNew.Association = newer, 1, 20, assoc
	sOld := protocol.DefaultSession()
	sOld.ID, sOld.Revision, sOld.CreationOrder, sOld.Association = older, 1, 10, assoc
	snapshot.Sessions = []protocol.Session{sNew, sOld}

	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	mounted := &windowDockedConversation{
		runtime: r,
		spec: view.ConversationSpec{
			Association: assoc,
		},
	}
	defer mounted.close()
	got := mounted.target()
	if got == nil || got.ID != newer.String() {
		t.Fatalf("expected newest session %s selected from DESC snapshot, got %+v", newer.String(), got)
	}
	listed := mounted.sessions()
	if len(listed) != 2 || listed[0].ID != newer || listed[1].ID != older {
		t.Fatalf("expected sessions newest-first [%s, %s], got %+v", newer, older, listed)
	}
}

func TestDockedHistoryComposerSubmitsInPlace(t *testing.T) {
	synctestWithRaster(t, func(t *testing.T) {
		inventory := conversationDefaultsSnapshot()
		archived := &inventory.Sessions[0]
		archived.Archived, archived.Activity.Title = true, "Earlier chat"
		archived.Project, inventory.Worktrees[0].Project = nil, nil
		archived.Association = &protocol.ConversationAssociation{Namespace: "fixture", Kind: "direct", ID: "bot"}
		id := archived.ID
		page := protocol.DefaultConversationSnapshot()
		page.Node, page.Sequence, page.Page = inventory.Node, 1, cacheTestPage(id, 1, "Earlier question")
		source := &liveWorkspaceBenchmarkTransport{
			conversationTestTransport: conversationTestTransport{snapshot: inventory},
			conversations:             map[protocol.SessionID]protocol.ConversationSnapshot{id: page},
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
			Association:     archived.Association,
			Draft:           &view.ConversationDraft{},
			WritableHistory: func(s view.Session) bool { return s.Archived },
		}}
		defer mounted.close()
		tester := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			mountDockedTest(c, mounted, func() {
				ui.Column().Style(style.Size(style.Fill)).Children(func() {
					ui.Row().Children(func() { mounted.header(c, "Assistant") })
					mounted.render(c)
				})
			})
		}, 800, 720, "en")
		defer tester.Close()
		tester.Frame()
		if mounted.selectedSession() != (protocol.SessionID{}) {
			t.Fatal("auto-selected the archive")
		}
		for _, button := range []string{i18n.In("en", "chat_connection_history"), archived.Activity.Title} {
			if err := tester.Click(button); err != nil {
				t.Fatalf("click %s: %v, texts=%q", button, err, tester.Texts())
			}
			tester.Frame()
		}
		for range 8 {
			synctest.Wait()
			tester.Frame()
		}
		field, ok := tester.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
		if !ok || field.Disabled || field.Bounds.W <= 0 || !tester.HasText("Earlier question") {
			t.Fatalf("history editor or transcript missing: %v %q", field, tester.Texts())
		}
		tester.ClickAt(field.Bounds.Center())
		tester.Type("Follow up")
		tester.Frame()
		tester.Key(0, ui.KeyEnter)
		for range 6 {
			synctest.Wait()
			tester.Frame()
		}
		source.mu.Lock()
		defer source.mu.Unlock()
		var submitted []protocol.CommandSubmitTurnPayload
		for _, req := range source.requests {
			switch req.Command.Kind {
			case "submit_turn":
				msg, _ := detail[protocol.CommandSubmitTurnPayload](req.Command.Data)
				submitted = append(submitted, msg)
			case "start_session", "create_session", "set_session_archived":
				t.Errorf("unexpected history write: %s", req.Command.Kind)
			}
		}
		if len(submitted) != 1 || submitted[0].Session != id || submitted[0].Message.Text != "Follow up" {
			t.Fatalf("submitted=%+v, texts=%q", submitted, tester.Texts())
		}
	})
}
