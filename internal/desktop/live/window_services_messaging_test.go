package live

import (
	"path/filepath"
	"testing"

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

	window := ui.NewTester(func(c *ui.Context) {
		r.drain(c)
		c.Invalidate()
	}, 800, 600)
	window.SetLocale("en")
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
			Render:  func(c *ui.Context, _ *shell.App) { ui.Text(c, "Work page") },
		}},
	}
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), assembly)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })

	window := ui.NewTester(func(c *ui.Context) {
		r.drain(c)
		c.Invalidate()
	}, 960, 640)
	window.SetLocale("en")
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
		Render:  func(c *ui.Context) { ui.Text(c, "Task detail") },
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
		Render:  func(c *ui.Context) { ui.Text(c, "Task detail") },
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
