package live

import (
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWindowServicesFillSessionDraft(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	snapshot.Providers[1].Models[0].Tools = true
	sess := protocol.NewSessionID()
	archived := protocol.NewSessionID()
	unknown := protocol.NewSessionID()
	cfg := protocol.DefaultSessionConfig()
	cfg.Provider = snapshot.Providers[1].ID
	cfg.Model = snapshot.Providers[1].Models[0].ID
	snapshot.Sessions = append(snapshot.Sessions,
		protocol.Session{ID: sess, Revision: 1, Config: cfg, Activity: protocol.DefaultActivitySummary()},
		protocol.Session{ID: archived, Revision: 1, Archived: true, Config: cfg, Activity: protocol.DefaultActivitySummary()},
	)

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

	host := &windowViewHost{runtime: r}
	if host.fillSessionDraft(protocol.NodeID{}, protocol.SessionID{}, "draft") {
		t.Fatal("fillSessionDraft must reject zero session ID")
	}
	if host.fillSessionDraft(protocol.NodeID{}, unknown, "draft") {
		t.Fatal("fillSessionDraft must reject unknown session ID")
	}
	if host.fillSessionDraft(protocol.NodeID{}, archived, "draft") {
		t.Fatal("fillSessionDraft must reject archived session ID")
	}
	if host.fillSessionDraft(protocol.NodeID{99}, sess, "draft") {
		t.Fatal("fillSessionDraft must reject unknown target node")
	}

	const want = "@Coder [#42](example-product://42) Rework: "
	if !host.fillSessionDraft(protocol.NodeID{}, sess, want) {
		t.Fatal("fillSessionDraft returned false for valid session")
	}
	comp := r.App.Composer(sess.String())
	if got := comp.Draft; got != want {
		t.Fatalf("composer draft = %q, want %q", got, want)
	}
}

func TestWindowServicesSendMessage(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	snapshot.Providers[1].Models[0].Tools = true
	role := protocol.RoleProfile{
		ID:       protocol.NewRoleID(),
		Revision: 3,
		Key:      "coder",
		Name:     "Coder",
	}
	team := protocol.TeamProfile{
		ID:       protocol.NewTeamID(),
		Revision: 2,
		Key:      "reviewers",
		Name:     "Reviewers",
		Members:  []protocol.RoleID{role.ID},
	}
	snapshot.Roles = append(snapshot.Roles, role)
	snapshot.Teams = append(snapshot.Teams, team)

	sess := protocol.NewSessionID()
	cfg := protocol.DefaultSessionConfig()
	cfg.Provider = snapshot.Providers[1].ID
	cfg.Model = snapshot.Providers[1].Models[0].ID
	act := protocol.DefaultActivitySummary()
	act.Title = "Dev Team"
	snapshot.Sessions = append(snapshot.Sessions, protocol.Session{
		ID:       sess,
		Revision: 1,
		Config:   cfg,
		Activity: act,
	})

	transport := &conversationTestTransport{snapshot: snapshot}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })

	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), shell.Assembly{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })

	window := mountFixtureWindow(t, r.App.View, 800, 600, "en", ui.TesterOptions{})
	pump := func() {
		for range 4 {
			window.Frame()
			r.workers.Wait()
		}
		window.Frame()
	}
	pump()

	host := &windowViewHost{runtime: r}
	if host.sendMessage(protocol.NodeID{}, protocol.SessionID{}, view.SendMessageRequest{Text: "hello"}) {
		t.Fatal("sendMessage must reject zero session ID")
	}
	if host.sendMessage(protocol.NodeID{}, sess, view.SendMessageRequest{Text: "   "}) {
		t.Fatal("sendMessage must reject blank text")
	}

	comp := r.App.Composer(sess.String())
	comp.Draft = "user draft in progress"

	settled := make(chan bool, 1)
	ok := host.sendMessage(protocol.NodeID{}, sess, view.SendMessageRequest{
		Text: "@Coder @Reviewers [#42](example-product://42) Confirmed, please merge",
		References: []view.MessageReference{
			{Kind: "role", ID: "role:" + role.ID.String(), Label: "Coder"},
			{Kind: "team", ID: team.ID.String(), Label: "Reviewers"},
			{Kind: "entity", ID: "task:42", Label: "#42"},
		},
		OnSettled: func(sent bool) {
			settled <- sent
		},
	})
	if !ok {
		t.Fatal("sendMessage returned false for valid request")
	}

	pump()

	select {
	case got := <-settled:
		if !got {
			t.Fatal("expected sendMessage OnSettled(true)")
		}
	default:
		t.Fatal("expected sendMessage OnSettled callback to fire")
	}

	if comp.Draft != "user draft in progress" {
		t.Fatalf("programmatic send altered user draft: got %q", comp.Draft)
	}

	transport.mu.Lock()
	var submit *protocol.CommandSubmitTurnPayload
	for i := range transport.requests {
		if payload, ok := transport.requests[i].Command.Data.(protocol.CommandSubmitTurnPayload); ok {
			submit = &payload
		}
	}
	transport.failure = protocol.ErrorCodeInvalidRequest
	transport.mu.Unlock()

	if submit == nil {
		t.Fatal("expected sendMessage to dispatch a submit_turn command")
	}
	if len(submit.Message.References) != 3 {
		t.Fatalf("expected 3 marshaled references, got %+v", submit.Message.References)
	}
	if got := submit.Message.References[0]; got.Target.Kind != "agent" || got.Target.Data != (protocol.RoleReference{ID: role.ID, Revision: role.Revision}) {
		t.Fatalf("unexpected agent reference: %+v", got)
	}
	if got := submit.Message.References[1]; got.Target.Kind != "team" || got.Target.Data != (protocol.TeamReference{ID: team.ID, Revision: team.Revision}) {
		t.Fatalf("unexpected team reference: %+v", got)
	}
	if got := submit.Message.References[2]; got.Target.Kind != "entity" || got.Target.Data != (protocol.ConversationReferenceTargetEntityPayload{Type: "task", ID: "42"}) {
		t.Fatalf("unexpected entity reference: %+v", got)
	}

	// A failed programmatic send must settle false without overwriting the
	// user's composer draft or polluting draft recovery.
	failedSettled := make(chan bool, 1)
	if !host.sendMessage(protocol.NodeID{}, sess, view.SendMessageRequest{
		Text:      "Rejected programmatic message",
		OnSettled: func(sent bool) { failedSettled <- sent },
	}) {
		t.Fatal("sendMessage returned false before dispatch")
	}
	pump()

	select {
	case got := <-failedSettled:
		if got {
			t.Fatal("expected rejected sendMessage OnSettled(false)")
		}
	default:
		t.Fatal("expected rejected sendMessage OnSettled callback to fire")
	}
	if comp.Draft != "user draft in progress" {
		t.Fatalf("failed programmatic send overwrote user draft: got %q", comp.Draft)
	}
	comp.Draft = ""
	if !comp.Idle() {
		t.Fatal("failed programmatic send polluted composer draft recovery")
	}
}

func TestDefaultAssistantAskBlockUsesOwningSession(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	snapshot.Providers[0].Models[0].Tools = true
	owner := snapshot.Sessions[0]
	other := owner
	other.ID = protocol.SessionID{9}
	snapshot.Sessions = append(snapshot.Sessions, other)
	transport := &conversationTestTransport{snapshot: snapshot}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	var sender func(string, func(bool)) bool
	var assembly shell.Assembly
	assembly.RegisterReplyBlock("probe", func(_ *ui.Context, _ string, send func(string, func(bool)) bool) bool {
		sender = send
		return true
	})
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), assembly)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })
	window := mountFixtureWindow(t, r.App.View, 800, 600, "en", ui.TesterOptions{})
	window.Frame()
	cv := r.App.Data.FindOn(snapshot.Node.String(), owner.ID.String())
	if cv == nil {
		t.Fatal("missing assistant session")
	}
	r.bindReplyBlocks(cv, owner.ID)
	render := cv.Session.MarkdownBlocks["probe"]
	if render == nil || render(nil, other.ID.String(), "") || !render(nil, cv.ID, "") || sender == nil {
		t.Fatal("reply block failed to bind the exact session")
	}
	r.App.Sidebar.Selected = other.ID.String()
	var results []bool
	if !sender("answer", func(ok bool) { results = append(results, ok) }) {
		t.Fatal("answer was not accepted")
	}
	for range 4 {
		window.Frame()
		r.workers.Wait()
	}
	window.Frame()
	transport.mu.Lock()
	defer transport.mu.Unlock()
	var targets []protocol.SessionID
	for _, req := range transport.requests {
		if submit, ok := req.Command.Data.(protocol.CommandSubmitTurnPayload); ok {
			targets = append(targets, submit.Session)
		}
	}
	if len(targets) != 1 || targets[0] != owner.ID || len(results) != 1 || !results[0] {
		t.Fatalf("submitted to %v, settled=%v", targets, results)
	}
}

func TestWindowDockedReplyHonorsSendGateAndTurnContext(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	id := snapshot.Sessions[0].ID
	var sender func(string, func(bool)) bool
	var assembly shell.Assembly
	assembly.RegisterReplyBlock("probe", func(_ *ui.Context, _ string, send func(string, func(bool)) bool) bool {
		sender = send
		return true
	})
	f := selectionWindowWithAssembly(t, snapshot, assembly)
	r := f.r
	cv := r.App.Data.FindOn(snapshot.Node.String(), id.String())
	if cv == nil {
		t.Fatal("missing mounted conversation")
	}
	r.bindReplyBlocks(cv, id)
	var allowed, blocked bool
	mount := &windowDockedConversation{runtime: r, session: id, spec: view.ConversationSpec{
		Session: id, CanSend: func() bool { return allowed }, SendBlocked: func() bool { return blocked },
		TurnContext: func() string { return "dock only" },
	}}
	defer mount.close()
	display := mount.dockedDisplay(nil, ui.Element{}, cv, nil)
	if render := display.Session.MarkdownBlocks["probe"]; render == nil || !render(nil, cv.ID, "") || sender == nil {
		t.Fatal("no mounted reply sender")
	}
	var results []bool
	done := func(ok bool) { results = append(results, ok) }
	if sender("not ready", done) {
		t.Fatal("bypassed CanSend")
	}
	allowed, blocked = true, true
	if sender("blocked", done) {
		t.Fatal("bypassed SendBlocked")
	}
	blocked = false
	if !sender("stale", done) {
		t.Fatal("ready sender refused queueing")
	}
	blocked = true
	f.frame()
	if len(results) != 1 || results[0] {
		t.Fatalf("gate changed after enqueue: %v", results)
	}
	blocked = false
	if !sender("answer", done) {
		t.Fatal("valid retry was refused")
	}
	for range 4 {
		f.frame()
		r.workers.Wait()
	}
	f.frame()
	mount.session = protocol.SessionID{7}
	if sender("wrong session", done) {
		t.Fatal("a stale fence followed a different session")
	}
	f.source.mu.Lock()
	defer f.source.mu.Unlock()
	var submits []protocol.CommandSubmitTurnPayload
	for _, req := range f.source.requests {
		if v, ok := req.Command.Data.(protocol.CommandSubmitTurnPayload); ok {
			submits = append(submits, v)
		}
	}
	if len(results) != 2 || !results[1] || len(submits) != 1 || submits[0].Session != id || submits[0].Message.Text != "answer" || submits[0].Message.Context != "dock only" {
		t.Fatalf("submitted=%+v settled=%v", submits, results)
	}
}

func TestDockedReplyUsesOriginatingMountPermission(t *testing.T) {
	for _, want := range []protocol.Permission{protocol.PermissionAsk, protocol.PermissionFull} {
		t.Run(string(want), func(t *testing.T) {
			snapshot := conversationDefaultsSnapshot()
			session := &snapshot.Sessions[0]
			session.Project, session.Worktree, session.Config.Permission = nil, protocol.WorktreeID{}, protocol.PermissionSmart
			f := selectionWindowWithAssembly(t, snapshot, shell.Assembly{})
			r, id := f.r, session.ID
			cv := r.App.Data.FindOn(snapshot.Node.String(), id.String())
			comp := r.App.ComposerOn(cv.Node, cv.ID)
			newMount := func(p protocol.Permission) *windowDockedConversation {
				return &windowDockedConversation{runtime: r, session: id, spec: view.ConversationSpec{
					Session: id, HideModeControls: true, Permission: func() protocol.Permission { return p },
				}}
			}
			origin, other := newMount(protocol.PermissionAsk), newMount(protocol.PermissionFull)
			defer origin.close()
			defer other.close()
			if want == protocol.PermissionFull {
				origin, other = other, origin
			}
			r.enqueue(func(c *ui.Context) {
				origin.projectDockedComposer(c, cv, comp, true)
				other.projectDockedComposer(c, cv, comp, true)
			})
			f.frame()
			var settled []bool
			if !origin.sendMessage(&windowViewHost{runtime: r}, id, view.SendMessageRequest{Text: "answer", OnSettled: func(ok bool) { settled = append(settled, ok) }}) {
				t.Fatal("origin refused a writable reply")
			}
			for range 4 {
				f.frame()
				r.workers.Wait()
			}
			f.frame()
			f.source.mu.Lock()
			defer f.source.mu.Unlock()
			permission, submitted := protocol.PermissionSmart, 0
			for _, req := range f.source.requests {
				switch data := req.Command.Data.(type) {
				case protocol.CommandSetSessionConfigPayload:
					if data.Session == id {
						permission = data.Config.Permission
					}
				case protocol.CommandSubmitTurnPayload:
					if data.Session != id || permission != want || data.Message.Text != "answer" {
						t.Fatalf("submitted %v with permission %s, want %s", data, permission, want)
					}
					submitted++
				}
			}
			if submitted != 1 || len(settled) != 1 || !settled[0] {
				t.Fatalf("submitted=%d settled=%v", submitted, settled)
			}
		})
	}
}

func TestWindowServicesSameSessionIDKeepsNodeComposerConfig(t *testing.T) {
	local, remote := conversationDefaultsSnapshot(), conversationDefaultsSnapshot()
	id := local.Sessions[0].ID
	remote.Node = protocol.NodeID{2}
	remote.Sessions[0].Config.Provider = remote.Providers[1].ID
	remote.Sessions[0].Config.Permission = protocol.PermissionFull
	f := selectionWindowWithAssembly(t, local, shell.Assembly{})
	r := f.r
	peer := r.newBinding(ownershipClient(t, remote))
	r.bindings = map[string]*Runtime{remote.Node.String(): peer}
	t.Cleanup(func() { delete(r.bindings, remote.Node.String()); _ = peer.Close() })
	r.project()
	app := r.App
	first := app.ComposerOn(local.Node.String(), id.String())
	r.applyComposer(first, local.Sessions[0].Config)
	r.composerInitialized[id.String()] = true
	first.Draft = "local draft"
	app.Sidebar.SelectOn(remote.Node.String(), id.String())
	other := app.Composer(id.String())
	peer.applyComposer(other, remote.Sessions[0].Config)
	peer.composerInitialized[id.String()] = true
	other.Draft = "peer draft"
	app.Sidebar.SelectOn(local.Node.String(), id.String())
	if other == first || app.Composer(id.String()) != first || first.Draft != "local draft" || other.Host != remote.Node.String() {
		t.Fatal("restored sessions share an editor")
	}
	h := &windowViewHost{runtime: r}
	var results []bool
	if !h.sendMessage(local.Node, id, view.SendMessageRequest{Text: "local answer", OnSettled: func(ok bool) { results = append(results, ok) }}) {
		t.Fatal("local send refused")
	}
	for range 4 {
		f.frame()
		r.workers.Wait()
	}
	f.frame()
	f.source.mu.Lock()
	defer f.source.mu.Unlock()
	var submitted int
	for _, request := range f.source.requests {
		switch v := request.Command.Data.(type) {
		case protocol.CommandSetSessionConfigPayload:
			if v.Config.Provider != local.Providers[0].ID || v.Config.Permission == protocol.PermissionFull {
				t.Fatalf("peer configuration escaped to local session: %+v", v.Config)
			}
		case protocol.CommandSubmitTurnPayload:
			if v.Session != id || v.Message.Text != "local answer" {
				t.Fatalf("unexpected turn: %+v", v)
			}
			submitted++
		}
	}
	if submitted != 1 || len(results) != 1 || !results[0] || first.Draft != "local draft" || other.Draft != "peer draft" || other.Model != modelKey(remote.Providers[1].ID, remote.Sessions[0].Config.Model) {
		t.Fatalf("submits=%d results=%v drafts=%q/%q peer model=%q", submitted, results, first.Draft, other.Draft, other.Model)
	}
	r.forgetRemovedSessions([]protocol.SessionID{id})
	if app.DraftComposerOn(local.Node.String(), id.String()) != nil || app.DraftComposerOn(remote.Node.String(), id.String()) != other || !peer.composerInitialized[id.String()] {
		t.Fatal("removing local session discarded its peer's editor or retained the local one")
	}
}

func TestWindowServicesUnknownReplySettlesOnceOnAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDocumentSubmissionFixture(t)
		f.fail, f.code = "submit_turn", protocol.ErrorCodeOutcomeUnknown
		id := f.node.snapshot.Sessions[0].ID
		cv := f.r.App.Data.FindOn(f.node.snapshot.Node.String(), id.String())
		var results []bool
		f.frame(func(c *ui.Context) {
			x := &conversationActions{r: f.r, c: c, cv: cv, comp: f.comp, settled: func(ok bool) { results = append(results, ok) }}
			x.submit(f.comp.Reply(f.r.models(), "answer"), false, false, moduleMessageDraft)
		})
		f.settle()
		if len(results) != 0 || f.turn == (protocol.RequestID{}) || len(f.node.sent("submit_turn")) != 1 {
			t.Fatalf("unknown reply was settled or not dispatched: %v", results)
		}
		page := protocol.DefaultConversationPage()
		page.Queue.Items = []protocol.ConversationPending{{Request: &f.turn}}
		f.frame(func(*ui.Context) {
			f.r.settleTurnRetry(cv.ID, f.comp, nil, page)
			f.r.settleTurnRetry(cv.ID, f.comp, nil, page)
		})
		if len(results) != 1 || !results[0] || len(f.r.turnRetries) != 0 || len(f.node.sent("submit_turn")) != 1 {
			t.Fatalf("admission settled %v, retained %d retries", results, len(f.r.turnRetries))
		}
	})
}

func TestDockedAskRejectsPeerFallbackAfterLocalSessionRemoved(t *testing.T) {
	local := conversationDefaultsSnapshot()
	id := local.Sessions[0].ID
	r, services, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: local}}, nil)
	var windowContext *ui.Context
	window := ui.NewTester(func() { windowContext = ui.Current() }, 800, 600)
	defer window.Close()
	remote := conversationDefaultsSnapshot()
	remote.Node = protocol.NodeID{2}
	peer := r.newBinding(ownershipClient(t, remote))
	t.Cleanup(func() { _ = peer.Close() })
	r.bindings = map[string]*Runtime{remote.Node.String(): peer}
	dock := services.MountConversation(view.ConversationSpec{Node: local.Node, Session: id})
	if dock.SendMessage == nil {
		t.Fatal("local conversation did not mount")
	}
	defer dock.Close()
	var results []bool
	if !dock.SendMessage(view.SendMessageRequest{Text: "answer", OnSettled: func(sent bool) { results = append(results, sent) }}) || len(results) != 0 {
		t.Fatal("local answer was not queued")
	}
	// Remove the local inventory between acceptance and UI queue delivery.
	r.snapshotIndex.mu.Lock()
	r.snapshotCopy.Sessions, r.snapshotIndex.sessions = nil, nil
	r.snapshotIndex.mu.Unlock()
	r.mu.Lock()
	queue := r.queue
	r.queue = nil
	r.mu.Unlock()
	for _, apply := range queue {
		apply(windowContext)
	}
	if cv := r.App.Data.Resolve(local.Node.String(), id.String()); cv == nil || cv.Node != remote.Node.String() {
		t.Fatal("fixture did not retain a same-ID peer fallback")
	}
	if len(results) != 1 || results[0] || peer.composerInitialized[id.String()] {
		t.Fatalf("local answer escaped to a peer: settled=%v", results)
	}
}

func TestWindowServicesPanelTabOrdersAfterOpenPage(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	controller := client.New(&conversationTestTransport{snapshot: snapshot})
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })

	assembly := shell.Assembly{
		WorkspacePages: []shell.NativePage{{
			Page:    "work",
			Feature: shell.Feature{ID: "work", Icon: icons.Tasks, Label: "activity"},
			Render:  func(c *ui.Context, _ *shell.App) { windowText(c, "Work page") },
		}},
	}
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), assembly)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })

	window := mountFixtureWindow(t, r.App.View, 960, 640, "en", ui.TesterOptions{})
	window.Frame()

	host := &windowViewHost{runtime: r}
	closed := 0
	host.openPage("work")
	if !host.openPanelTab(view.PanelTabSpec{
		Kind:    "tasks",
		Key:     "local/42",
		Title:   "#42",
		Icon:    icons.Tasks,
		Busy:    true,
		Render:  func(c *ui.Context) { windowText(c, "Task detail") },
		OnClose: func() { closed++ },
	}) {
		t.Fatal("openPanelTab returned false")
	}
	if !host.updatePanelTab(view.PanelTabSpec{
		Kind:    "tasks",
		Key:     "local/42",
		Title:   "#42 Ready",
		Icon:    icons.Tasks,
		Busy:    false,
		Render:  func(c *ui.Context) { windowText(c, "Task detail") },
		OnClose: func() { closed++ },
	}) {
		t.Fatal("updatePanelTab returned false for queued open tab")
	}

	window.Frame()
	tab := modulePanelTabKey("tasks", "local/42")
	if r.App.Page != "work" || !r.App.PanelOpen || r.App.Panel.Active != tab {
		t.Fatalf("expected panel tab mounted on page/work, page=%q open=%v active=%v", r.App.Page, r.App.PanelOpen, r.App.Panel.Active)
	}

	if !host.closePanelTab("tasks", "local/42") {
		t.Fatal("closePanelTab returned false")
	}
	window.Frame()
	if closed != 1 || r.App.PanelOpen || r.App.HasPanelTab(tab) {
		t.Fatalf("expected panel tab closed and folded, closed=%d open=%v has=%v", closed, r.App.PanelOpen, r.App.HasPanelTab(tab))
	}
}

func TestWritableHistoryResumesOriginalSessionOnSend(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	current := snapshot.Sessions[0]
	current.Project, snapshot.Worktrees[0].Project = nil, nil
	current.Association = &protocol.ConversationAssociation{Namespace: "fixture", Kind: "direct", ID: "bot"}
	current.CreationOrder = 1
	old := current
	old.ID, old.CreationOrder, old.Archived = protocol.SessionID{2}, 2, true
	snapshot.Sessions = []protocol.Session{old, current}
	f := selectionWindowWithAssembly(t, snapshot, shell.Assembly{})
	spec := view.ConversationSpec{
		Association:     current.Association,
		Match:           func(s view.Session) bool { return !s.Archived },
		WritableHistory: func(s view.Session) bool { return s.Archived },
	}
	host := &windowViewHost{runtime: f.r}
	chat := host.mountConversation(spec)
	defer chat.Close()
	node := snapshot.Node.String()
	f.r.App.ComposerOn(node, current.ID.String()).Draft = "current draft"
	if !chat.FocusSession(old.ID) || !chat.FillPrompt("history draft") || !chat.HasDraft() {
		t.Fatal("archived contact did not expose a composer")
	}
	chat.ResumeConversation()
	if chat.SelectedSession() != current.ID || f.r.App.ComposerOn(node, current.ID.String()).Draft != "current draft" {
		t.Fatal("opening or editing history displaced the current conversation")
	}
	if !chat.FocusSession(old.ID) || f.r.App.ComposerOn(node, old.ID.String()).Draft != "history draft" {
		t.Fatal("history draft did not survive contact navigation")
	}
	var settled []bool
	if !chat.SendMessage(view.SendMessageRequest{Text: "send in history", OnSettled: func(ok bool) { settled = append(settled, ok) }}) {
		t.Fatal("explicit history send rejected")
	}
	for range 4 {
		f.frame()
		f.r.workers.Wait()
	}
	f.frame()
	f.source.mu.Lock()
	var submits []protocol.CommandSubmitTurnPayload
	for _, req := range f.source.requests {
		if req.Command.Kind == "set_session_archived" {
			t.Error("the UI must not rotate sessions before admission")
		}
		if msg, ok := req.Command.Data.(protocol.CommandSubmitTurnPayload); ok {
			submits = append(submits, msg)
		}
	}
	f.source.mu.Unlock()
	if len(settled) != 1 || !settled[0] || len(submits) != 1 || submits[0].Session != old.ID || submits[0].Message.Text != "send in history" {
		t.Fatalf("submitted=%+v settled=%v", submits, settled)
	}
	current.Archived, current.Revision = true, current.Revision+1
	old.Archived, old.Revision = false, old.Revision+1
	f.event(t, "session_changed", current)
	f.event(t, "session_changed", old)
	if !chat.FocusSession(current.ID) {
		t.Fatal("previous current is no longer accessible")
	}
	chat.ResumeConversation()
	if chat.SelectedSession() != old.ID {
		t.Fatal("contact did not reopen the newly active session")
	}
}
