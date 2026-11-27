package engine

import (
	"bytes"
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectReferenceModelReplayUsesVisibleNodeName(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: slices.Repeat([]script{response(text("Acknowledged"), finish())}, 4)}
	f := newFixture(t, m, objectTool("existing_tool", true, true, nil))
	const original, renamed, clientLabel = "Node catalog name", "Renamed catalog project", "/client/supplied/path"
	path := t.TempDir()
	var owner protocol.User
	var project protocol.Project
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		var err error
		owner, err = store.CreateUser(f.ctx, db, "Other project owner")
		if err != nil {
			return err
		}
		request := protocol.NewRequest(f.node, protocol.Command{Kind: "register_project", Data: &protocol.CommandRegisterProjectPayload{
			Name: original, Path: path, Visibility: protocol.ProjectVisibilityShared,
		}})
		out, _, err := store.ExecuteCommand(store.WithUser(f.ctx, owner), db, f.node, f.node, f.db.Profile, request, store.PreparedPaths{Path: path})
		if err == nil {
			project = out.Data.(protocol.Project)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	update := func(name string, visibility protocol.ProjectVisibility) {
		t.Helper()
		if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
			request := protocol.NewRequest(f.node, protocol.Command{Kind: "update_project", Data: &protocol.CommandUpdateProjectPayload{
				Expected: project, Name: name, Path: path, Appearance: project.Appearance, Visibility: &visibility,
			}})
			out, _, err := store.ExecuteCommand(store.WithUser(f.ctx, owner), db, f.node, f.node, f.db.Profile, request, store.PreparedPaths{Path: path})
			if err == nil {
				project = out.Data.(protocol.Project)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

	f.start()
	f.waitRun(f.submit("Baseline"), protocol.ConversationStatusCompleted)
	selected := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session: f.session.ID, ExpectedRevision: f.session.Revision,
		Message: protocol.ConversationInput{Text: "Consider the selected project", References: []protocol.ConversationReference{
			{Target: protocol.ConversationReferenceTarget{Kind: "project_ref", Data: project.ID}, Label: clientLabel},
			{Target: protocol.ConversationReferenceTarget{Kind: "project"}, Label: "Current project"},
		}},
	}).Data.(protocol.QueuedTurn).ID
	if run := f.waitRun(selected, protocol.ConversationStatusCompleted); run.Worktree != f.session.Worktree {
		t.Fatal("project mention changed the active worktree")
	}
	update(renamed, protocol.ProjectVisibilityShared)
	f.waitRun(f.submit("Replay after rename"), protocol.ConversationStatusCompleted)
	update(renamed, protocol.ProjectVisibilityPrivate)
	f.waitRun(f.submit("Replay after visibility change"), protocol.ConversationStatusCompleted)

	if m.count() != 4 {
		t.Fatalf("model requests = %d, want 4", m.count())
	}
	if len(m.calls[0].Tools) == 0 {
		t.Fatal("baseline request does not expose any tools")
	}
	for i, name := range []string{original, renamed} {
		prompt := requestText(m.calls[i+1], false)
		if !strings.Contains(prompt, `"label":"`+name+`"`) || !strings.Contains(prompt, project.ID.String()) || !strings.Contains(prompt, "project_ref targets name projects for context only") {
			t.Errorf("request %d lacks the current name and ID as context: %s", i+1, prompt)
		}
	}
	if prompt := requestText(m.calls[3], false); !strings.Contains(prompt, "unavailable project mentions are omitted") || strings.Contains(prompt, renamed) || strings.Contains(prompt, project.ID.String()) {
		t.Errorf("replay after losing access disclosed a project: %s", prompt)
	}
	for i := 1; i < len(m.calls); i++ {
		prompt := requestText(m.calls[i], false)
		if !strings.Contains(prompt, `{"target":{"kind":"project"},"label":"Current project"}`) {
			t.Errorf("request %d lost the legacy current-project target", i)
		}
		if strings.Contains(prompt, clientLabel) || strings.Contains(prompt, path) || (i > 1 && strings.Contains(prompt, original)) {
			t.Errorf("request %d disclosed a path, client label, or stale name: %s", i, prompt)
		}
		if !bytes.Equal(declarationBytes(t, m.calls[0]), declarationBytes(t, m.calls[i])) {
			t.Errorf("request %d changed tools when a project was mentioned", i)
		}
	}

	state := f.state()
	if state.Session.Project != nil || state.Session.Worktree != f.session.Worktree {
		t.Fatalf("project mention changed conversation scope: %+v", state.Session)
	}
	for _, record := range state.Records {
		if record.Turn != selected || record.Metadata.Input == nil {
			continue
		}
		ref := record.Metadata.Input.References[0]
		id, ok := ref.Target.Data.(*protocol.ProjectID)
		if ref.Label != clientLabel || !ok || *id != project.ID {
			t.Fatalf("stored input was rewritten: %+v", ref)
		}
		body := record.Message().Content[0].Data.(*canonical.TextContent).Text
		if strings.Contains(body, original) || strings.Contains(body, renamed) || strings.Contains(body, clientLabel) {
			t.Fatal("model-only project name or client label was materialized in history")
		}
		return
	}
	t.Fatal("missing persisted input with project reference")
}
