package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	desktop "github.com/sailry/sailry-harness/internal/desktop/testassembly"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWorkspaceDraftRequiresTarget(t *testing.T) {
	assembly := desktop.Full()
	assembly.RequireDraftTarget = true
	snapshot := conversationDefaultsSnapshot()
	lead := protocol.RoleID{1}
	snapshot.Roles = []protocol.RoleProfile{{ID: lead, Revision: 1, Name: "Lead", Key: "lead",
		Model: &protocol.RoleModel{Provider: snapshot.Providers[0].ID, Model: snapshot.Providers[0].DefaultModel}}}
	snapshot.Teams[0].Lead, snapshot.Teams[0].Members = &lead, []protocol.RoleID{lead}
	projects := snapshot.Projects
	snapshot.Projects = nil
	snapshot.Sessions[0].Project = nil
	f := selectionWindowWithAssembly(t, snapshot, assembly)
	r, window := f.r, f.window
	r.newDraft(nil)
	draft := r.App.Data.Find(r.App.Sidebar.Selected)
	if !unsentDraft(draft) {
		t.Fatal("missing new conversation")
	}
	comp := r.App.Composer(draft.ID)
	file := &composer.Attachment{ID: "fixture", Name: "notes.txt", Status: composer.Ready}
	comp.Attachments = []*composer.Attachment{file}
	comp.Draft = "Keep this draft"
	comp.Team = snapshot.Teams[0].ID.String()
	r.App.Notify()
	window.Frame()
	send := func(disabled bool) ui.Rect {
		t.Helper()
		button, ok := window.AccessByRole(ui.RoleButton, i18n.In("en", "send"))
		if !ok || button.Disabled != disabled {
			t.Fatalf("expected send disabled=%v, got %+v", disabled, button)
		}
		return button.Bounds
	}
	click := func(bounds ui.Rect) {
		window.ClickAt(bounds.Center())
		window.Frame()
	}
	click(send(true))
	click(f.composer(t).Bounds)
	window.Key(0, ui.KeyEnter)
	window.Frame()
	if comp.Draft != "Keep this draft" || len(comp.Attachments) != 1 || comp.Attachments[0] != file {
		t.Fatal("the blocked draft lost its text or attachment")
	}
	if r.App.Data.Find(snapshot.Sessions[0].ID.String()) == nil {
		t.Fatal("existing projectless conversation is no longer available")
	}

	snapshot.Cursor++
	snapshot.Projects = projects
	f.update(t, snapshot.Cursor, protocol.Update{Kind: "snapshot", Data: snapshot})
	comp.Project = (protocol.ProjectID{99}).String()
	r.App.Notify()
	window.Frame()
	send(true)
	comp.Project = projects[0].ID.String()
	r.App.Notify()
	window.Frame()
	send(false)

	// The project can disappear between drawing the button and dispatch.
	var captured *conversationActions
	probe := ui.NewTester(func() {
		c := ui.Current()
		_, actions := r.conversation(c, draft, comp)
		captured = actions.(*conversationActions)
	}, 800, 600)
	defer probe.Close()
	probe.Frame()
	if !captured.sendAllowed() {
		t.Fatal("valid workspace target was rejected")
	}
	snapshot.Cursor++
	snapshot.Projects = nil
	f.update(t, snapshot.Cursor, protocol.Update{Kind: "snapshot", Data: snapshot})
	comp.Project = projects[0].ID.String()
	comp.Draft, comp.Attachments = "", nil
	captured.Send(composer.Message{Text: "Restore", Attachments: []*composer.Attachment{file}})
	if comp.Draft != "Restore" || len(comp.Attachments) != 1 || comp.Attachments[0] != file || captured.sendAllowed() {
		t.Fatal("a stale send did not preserve the captured draft")
	}

	// Group conversations already have an explicit, module-owned destination.
	comp.Project = ""
	group := &viewapi.ConversationDraft{Team: snapshot.Teams[0].ID}
	comp.Team = group.Team.String()
	groupProbe := ui.NewTester(func() {
		c := ui.Current()
		ctx, actions := r.scopedConversation(c, draft, comp, group, &windowDockedConversation{spec: viewapi.ConversationSpec{Draft: group, HideModeControls: true}})
		if ctx.SendBlocked || !actions.(*conversationActions).sendAllowed() {
			t.Fatalf("mounted group draft blocked: canSend=%v notice=%+v", actions.(*conversationActions).sendAllowed(), ctx.Notice)
		}
	}, 800, 600)
	defer groupProbe.Close()
	groupProbe.Frame()
}
