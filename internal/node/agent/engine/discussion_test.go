package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLegacyBotPlanAndFullDoNotControlTools(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(call("shell", "run_command", `{}`), call("file", "read_file", `{}`),
			call("spawn", "spawn_agent", `{}`), call("load", "load_skill", `{}`),
			call("discover", "tool_search", `{}`), call("by_name", "call_tool", `{}`),
			call("spoof", "counterfeit", `{}`), call("read", "fixture_list", `{}`),
			call("create", "fixture_create", `{}`), call("assign", "fixture_assign", `{}`),
			call("dispatch", "fixture_dispatch", `{}`), finish()),
		response(text("Discussion is complete."), finish()),
	}}
	var forbidden, admitted, boundHooks atomic.Int32
	readOp := protocol.ToolOperationReadProjectTask
	blocked := func(context.Context, canonical.ToolRequest) ToolResult {
		forbidden.Add(1)
		return ToolResult{Value: "not permitted"}
	}
	allowed := func(context.Context, canonical.ToolRequest) ToolResult {
		admitted.Add(1)
		return ToolResult{Value: "ok"}
	}
	f := newFixture(t, m, objectTool("run_command", false, false, blocked))
	var actor protocol.User
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var err error
		actor, err = store.LocalUser(f.ctx, db)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Project dispatch approval is resolved by the authenticated source actor.
	f.ctx = store.WithUser(f.ctx, actor)
	f.r.hooksForTurn = func(context.Context, *store.AgentInvocation) HookBinding {
		boundHooks.Add(1)
		return nil
	}
	f.r.toolsForTurn = func(_ context.Context, inv *store.AgentInvocation) ([]Tool, error) {
		if !inv.Session.IsSailryBotDiscussion() || inv.Turn.Config.Mode != protocol.WorkModeCode || inv.Turn.Config.Permission != protocol.PermissionAsk {
			t.Errorf("legacy capture was not normalized: %+v", inv.Turn.Config)
		}
		return []Tool{
			discussionProjectFixture("fixture_list", protocol.ToolOperationReadProjectTask, true, false, allowed),
			discussionProjectFixture("fixture_create", protocol.ToolOperationCreateProjectTodo, false, false, allowed),
			discussionProjectFixture("fixture_assign", protocol.ToolOperationAssignProjectTaskOwner, false, false, allowed),
			discussionProjectFixture("fixture_dispatch", protocol.ToolOperationStartProjectTask, false, true, blocked),
			discussionProjectFixture("read_file", protocol.ToolOperationReadFile, true, false, blocked),
			{Definition: FunctionTool("counterfeit", "Wrong binding", nil), ReadOnly: true, Execute: blocked,
				Binding: &store.ApprovalBinding{Tool: "counterfeit", Operation: &readOp}},
		}, nil
	}
	config := f.session.Config
	config.Mode, config.Permission = protocol.WorkModePlan, protocol.PermissionFull
	draft := protocol.DefaultConversationStart()
	draft.Association = &protocol.ConversationAssociation{Namespace: "example-product", Kind: "assistant", ID: "sailry"}
	draft.Config, draft.Execution, draft.Message.Text = &config, protocol.ConversationExecutionModel, "Discuss project work."
	turn := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
	// Simulate a queue created before the discussion policy. The revised capture
	// must not depend on the sender normalizing the stored settings.
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		body, err := json.Marshal(config)
		if err != nil {
			return err
		}
		if _, err = db.ExecContext(f.ctx, `UPDATE session_revisions SET config=?1 WHERE session=?2 AND revision=?3`, body, turn.Session.String(), turn.Revision); err != nil {
			return err
		}
		_, err = db.ExecContext(f.ctx, `UPDATE turns SET config_override=NULL WHERE id=?1`, turn.ID.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.start()
	approval := f.waitingApproval()
	if approval.Turn != turn.ID || approval.Source != protocol.ConversationApprovalSourceUser || approval.CanRemember ||
		approval.State != protocol.ConversationApprovalStatePending || admitted.Load() != 3 {
		t.Fatalf("expected three direct operations and one explicit dispatch approval, got %+v and %d direct operations", approval, admitted.Load())
	}
	f.command("resolve_approval", &protocol.CommandResolveApprovalPayload{Session: turn.Session, Approval: approval.ID, Decision: protocol.ConversationDecision{Kind: "deny"}})
	f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
	if forbidden.Load() != 0 || boundHooks.Load() != 0 || m.count() != 2 {
		t.Fatalf("forbidden effects=%d hooks=%d model calls=%d", forbidden.Load(), boundHooks.Load(), m.count())
	}
	for _, request := range m.calls {
		names := offeredNames(request)
		slices.Sort(names)
		if !slices.Equal(names, []string{"fixture_assign", "fixture_create", "fixture_dispatch", "fixture_list"}) {
			t.Fatalf("wrong discussion catalog: %v", names)
		}
	}
}

func TestBotRoleToolsRemainAnUpperBound(t *testing.T) {
	t.Parallel()
	for _, readOnly := range []bool{true, false} {
		name := "read-write role with an allowlist"
		if readOnly {
			name = "read-only role with a write on its allowlist"
		}
		t.Run(name, func(t *testing.T) {
			m := &scriptedModel{scripts: []script{response(text("Done."), finish())}}
			f := newFixture(t, m)
			callbacks := func(context.Context, canonical.ToolRequest) ToolResult { return ToolResult{} }
			f.r.toolsForTurn = func(context.Context, *store.AgentInvocation) ([]Tool, error) {
				return []Tool{
					discussionProjectFixture("fixture_list", protocol.ToolOperationReadProjectTask, true, false, callbacks),
					discussionProjectFixture("fixture_assign", protocol.ToolOperationAssignProjectTaskOwner, false, false, callbacks),
					discussionProjectFixture("fixture_create", protocol.ToolOperationCreateProjectTodo, false, false, callbacks),
				}, nil
			}
			role := protocol.DefaultRoleProfile()
			role.ID, role.Key, role.Name, role.ReadOnly = protocol.NewRoleID(), "reviewer", "Reviewer", readOnly
			role.Tools = &[]protocol.PluginConversationTool{
				{Kind: "builtin", Data: &protocol.PluginConversationToolBuiltinPayload{Name: "fixture_list"}},
				{Kind: "builtin", Data: &protocol.PluginConversationToolBuiltinPayload{Name: "fixture_assign"}},
			}
			if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
				out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: role}})
				if err == nil {
					role = out.Data.(protocol.RoleProfile)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			draft := protocol.DefaultConversationStart()
			draft.Association = &protocol.ConversationAssociation{Namespace: "example-product", Kind: "assistant", ID: "role:" + role.ID.String()}
			draft.Config, draft.Message.Text, draft.Execution = &f.session.Config, "Review project work.", protocol.ConversationExecutionTeam
			draft.Role = &protocol.RoleReference{ID: role.ID, Revision: role.Revision}
			turn := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
			f.start()
			f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
			if m.count() != 1 {
				t.Fatalf("role Bot should reply directly, got %d calls", m.count())
			}
			want := []string{"fixture_list"}
			if !readOnly {
				want = append(want, "fixture_assign")
			}
			got := offeredNames(m.calls[0])
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("role tools = %v, want %v", got, want)
			}
		})
	}
}

func discussionProjectFixture(name string, op protocol.ToolOperation, readonly, approval bool, execute func(context.Context, canonical.ToolRequest) ToolResult) Tool {
	tool := objectTool(name, readonly, readonly, execute)
	tool.Binding = &store.ApprovalBinding{Tool: name, Operation: &op, DiscussionProject: true}
	tool.Approval, tool.Deferred = approval, true
	return tool
}

func TestGroupChatSelfIdentityAndMultiSpeakerProjection(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(text("Hi from Sailry."), finish()),
		response(text("We are FastDev and ready to check."), finish()),
		response(text("I am Maya and I saw FastDev's update."), finish()),
	}}
	f := newFixture(t, m)

	maya := protocol.DefaultRoleProfile()
	maya.ID, maya.Key, maya.Name = protocol.NewRoleID(), "ux_designer", "Maya"
	maya.Description = "Desktop UX specialist"
	liam := protocol.DefaultRoleProfile()
	liam.ID, liam.Key, liam.Name = protocol.NewRoleID(), "backend", "Liam"
	liam.Description = "Backend engineer"
	team := protocol.DefaultTeamProfile()
	team.ID, team.Key, team.Name = protocol.NewTeamID(), "fast_dev", "快速开发"
	team.Members = []protocol.RoleID{liam.ID}

	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: maya}})
		if err != nil {
			return err
		}
		maya = out.Data.(protocol.RoleProfile)
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: liam}})
		if err != nil {
			return err
		}
		liam = out.Data.(protocol.RoleProfile)
		team.Members = []protocol.RoleID{liam.ID}
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team}})
		if err != nil {
			return err
		}
		team = out.Data.(protocol.TeamProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Turn 1: Unaddressed Sailry group chat turn.
	draft := protocol.DefaultConversationStart()
	draft.Association = &protocol.ConversationAssociation{Namespace: "example-product", Kind: protocol.GroupChatAssociationKind, ID: "sailry"}
	draft.Config, draft.Execution, draft.Message.Text = &f.session.Config, protocol.ConversationExecutionModel, "你好"
	turn1 := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
	f.start()
	f.waitRun(turn1.ID, protocol.ConversationStatusCompleted)

	// Turn 2: Address team @快速开发 (with empty team instructions).
	turn2 := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session:          turn1.Session,
		ExpectedRevision: turn1.Revision,
		Message: protocol.ConversationInput{
			Text: "@快速开发 现在项目情况如何",
			References: []protocol.ConversationReference{{
				Label:  "@快速开发",
				Target: protocol.ConversationReferenceTarget{Kind: "team", Data: protocol.TeamReference{ID: team.ID, Revision: team.Revision}},
			}},
		},
	}).Data.(protocol.QueuedTurn)
	f.waitRun(turn2.ID, protocol.ConversationStatusCompleted)

	// Turn 3: Address standalone role @Maya.
	turn3 := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session:          turn1.Session,
		ExpectedRevision: turn2.Revision,
		Message: protocol.ConversationInput{
			Text: "@Maya 你这边呢？",
			References: []protocol.ConversationReference{{
				Label:  "@Maya",
				Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: maya.ID, Revision: maya.Revision}},
			}},
		},
	}).Data.(protocol.QueuedTurn)
	f.waitRun(turn3.ID, protocol.ConversationStatusCompleted)

	if m.count() != 3 {
		t.Fatalf("model calls = %d, want 3", m.count())
	}

	req2 := promptText(m.calls[1])
	for _, want := range []string{
		`You are replying in this turn as team "快速开发".`,
		`Team members: Liam (backend): Backend engineer`,
		`The user's @mention of "快速开发" in this message addresses YOU directly.`,
		`team and agent targets are @mentions addressing that team or role to reply in this turn`,
		`never ask a human user to type an internal project ID or UUID`,
	} {
		if !strings.Contains(req2, want) {
			t.Errorf("turn 2 prompt missing %q:\n%s", want, req2)
		}
	}

	req3 := promptText(m.calls[2])
	for _, want := range []string{
		`You are replying in this turn as role "Maya" (key: ux_designer).`,
		`Role description: Desktop UX specialist`,
		`The user's @mention of "Maya" in this message addresses YOU directly.`,
		`[Speaker: Default assistant]`,
		`[Speaker: 快速开发]`,
	} {
		if !strings.Contains(req3, want) {
			t.Errorf("turn 3 prompt missing %q:\n%s", want, req3)
		}
	}

	// Verify persisted canonical records were not mutated by speaker projection.
	state, err := f.r.load(f.ctx, turn1.Session)
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range state.Records {
		if msg := rec.Message(); msg != nil && msg.Role == canonical.Assistant {
			for _, block := range msg.Content {
				if tc, ok := block.Data.(*canonical.TextContent); ok && strings.Contains(tc.Text, "[Speaker:") {
					t.Fatalf("speaker projection mutated canonical history: %q", tc.Text)
				}
			}
		}
	}
}

func TestTeamBotAllowsAddressingMemberRoleDirectly(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(text("Team reply here."), finish()),
		response(text("Maya directly replying."), finish()),
		response(text("The squad is replying."), finish()),
	}}
	f := newFixture(t, m)
	rule := store.DirectoryDiscussionRegistration{
		Module: "studio", DirectoryDiscussion: store.DirectoryDiscussion{Namespace: "studio", Kind: "squad", Directory: store.DirectoryTeam},
	}
	rules := store.DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule}
	f.ctx = store.WithDirectoryDiscussions(f.ctx, rules)
	f.r.ctx = store.WithDirectoryDiscussions(f.r.ctx, rules)

	maya := protocol.DefaultRoleProfile()
	maya.ID, maya.Key, maya.Name = protocol.NewRoleID(), "ux_designer", "Maya"
	maya.Description = "Desktop UX specialist"
	maya.ReadOnly = true
	outsider := protocol.DefaultRoleProfile()
	outsider.ID, outsider.Key, outsider.Name = protocol.NewRoleID(), "outsider", "Outsider"
	team := protocol.DefaultTeamProfile()
	team.ID, team.Key, team.Name = protocol.NewTeamID(), "fast_dev", "快速开发"
	team.Description = "Fast delivery team"

	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: maya}})
		if err != nil {
			return err
		}
		maya = out.Data.(protocol.RoleProfile)
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: outsider}})
		if err != nil {
			return err
		}
		outsider = out.Data.(protocol.RoleProfile)
		team.Members = []protocol.RoleID{maya.ID}
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team}})
		if err != nil {
			return err
		}
		team = out.Data.(protocol.TeamProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	const memberMemory = "Private layout preference for Maya."
	f.r.modelContextForTurn = func(_ context.Context, inv *store.AgentInvocation) ([]string, error) {
		if inv.ExecutingBot() == maya.ID {
			return []string{memberMemory}, nil
		}
		return nil, nil
	}
	// Start a direct Team Bot chat with 快速开发.
	draft := protocol.DefaultConversationStart()
	draft.Association = &protocol.ConversationAssociation{Namespace: "example-product", Kind: "assistant", ID: "team:" + team.ID.String()}
	draft.Team = &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision}
	draft.Config, draft.Execution, draft.Message.Text = &f.session.Config, protocol.ConversationExecutionTeam, "大家好"
	turn1 := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
	f.start()
	f.waitRun(turn1.ID, protocol.ConversationStatusCompleted)

	// Address member role @Maya directly inside the Team Bot chat.
	turn2 := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session:          turn1.Session,
		ExpectedRevision: turn1.Revision,
		Message: protocol.ConversationInput{
			Text: "@Maya 看看这个间距",
			References: []protocol.ConversationReference{{
				Label:  "@Maya",
				Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: maya.ID, Revision: maya.Revision}},
			}},
		},
	}).Data.(protocol.QueuedTurn)
	f.waitRun(turn2.ID, protocol.ConversationStatusCompleted)

	if m.count() != 2 {
		t.Fatalf("model calls = %d, want 2", m.count())
	}
	if strings.Contains(promptText(m.calls[0]), memberMemory) {
		t.Fatal("the team's own reply received a member's memory")
	}
	req2 := promptText(m.calls[1])
	for _, want := range []string{
		memberMemory,
		`Conversation: direct Bot chat with team "快速开发".`,
		`You are replying in this turn as role "Maya" (key: ux_designer), a member of team "快速开发".`,
		`The user's @mention of "Maya" in this message addresses YOU directly.`,
	} {
		if !strings.Contains(req2, want) {
			t.Errorf("turn 2 prompt missing %q:\n%s", want, req2)
		}
	}

	// Verify canonical reply recorded Speaker == "Maya" and spawned no child session.
	state, err := f.r.load(f.ctx, turn1.Session)
	if err != nil {
		t.Fatal(err)
	}
	foundMaya := false
	for _, rec := range state.Records {
		if msg := rec.Message(); msg != nil && msg.Role == canonical.Assistant && rec.Metadata.Presentation != nil && rec.Metadata.Presentation.Speaker == "Maya" {
			foundMaya = true
		}
	}
	if !foundMaya {
		t.Fatal("addressed member role turn in Team Bot chat did not persist Speaker=Maya")
	}

	// Addressing a role outside this team's frozen roster must be rejected.
	err = f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		req := protocol.NewRequest(f.node, protocol.Command{
			Kind: "submit_turn",
			Data: &protocol.CommandSubmitTurnPayload{
				Session:          turn1.Session,
				ExpectedRevision: turn2.Revision,
				Message: protocol.ConversationInput{
					Text: "@Outsider hi",
					References: []protocol.ConversationReference{{
						Label:  "@Outsider",
						Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: outsider.ID, Revision: outsider.Revision}},
					}},
				},
			},
		})
		_, _, err := store.ExecuteAgentCommand(f.ctx, db, f.node, f.db.Profile, f.node, req, f.r.clock.Now())
		return err
	})
	if err == nil {
		t.Fatal("Team Bot chat accepted an @mention of a role outside the team roster")
	}

	// A personal directory squad answers as itself, even if its member is
	// mentioned. Admission preserves the text but does not switch the actor.
	contact := protocol.DefaultConversationStart()
	contact.Config, contact.UseExplicitConfig = &f.session.Config, true
	contact.Association = &protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: team.ID.String()}
	contact.Message = protocol.ConversationInput{Text: "@Maya review the spacing", References: []protocol.ConversationReference{{
		Label: "@Maya", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: maya.ID, Revision: maya.Revision}},
	}}}
	squadTurn := f.command("start_session", &contact).Data.(protocol.QueuedTurn)
	f.waitRun(squadTurn.ID, protocol.ConversationStatusCompleted)
	if m.count() != 3 {
		t.Fatalf("model calls = %d, want 3", m.count())
	}
	squadPrompt := promptText(m.calls[2])
	if !strings.Contains(squadPrompt, "You speak for squad") || !strings.Contains(squadPrompt, contact.Message.Text) || strings.Contains(squadPrompt, memberMemory) {
		t.Fatalf("directory squad reply used the wrong actor: %s", squadPrompt)
	}
}

func TestDiscussionAllowedCustomNativeTools(t *testing.T) {
	t.Parallel()
	readCustom := Tool{
		Definition: FunctionTool("read_brief_context", "Read brief", nil),
		SchemaJSON: json.RawMessage(`{"type":"object"}`),
		ReadOnly:   true,
		Binding:    &store.ApprovalBinding{Tool: "read_brief_context", DiscussionAllowed: true},
	}
	writeCustom := Tool{
		Definition: FunctionTool("post_brief_note", "Post brief", nil),
		SchemaJSON: json.RawMessage(`{"type":"object"}`),
		ReadOnly:   false,
		Approval:   true,
		Binding:    &store.ApprovalBinding{Tool: "post_brief_note", DiscussionAllowed: true},
	}
	ordinaryCustom := Tool{
		Definition: FunctionTool("ordinary_custom", "Not opted in", nil),
		SchemaJSON: json.RawMessage(`{"type":"object"}`),
		ReadOnly:   true,
		Binding:    &store.ApprovalBinding{Tool: "ordinary_custom"},
	}
	unboundCustom := Tool{
		Definition: FunctionTool("unbound_custom", "No binding", nil),
		SchemaJSON: json.RawMessage(`{"type":"object"}`),
		ReadOnly:   true,
	}
	pluginCustom := Tool{
		Definition: FunctionTool("plugin_custom", "Plugin owned", nil),
		SchemaJSON: json.RawMessage(`{"type":"object"}`),
		ReadOnly:   true,
		Binding: &store.ApprovalBinding{
			Owner:             protocol.PluginReference{Name: "third-party", Digest: "abc"},
			Tool:              "plugin_custom",
			DiscussionAllowed: true,
		},
	}

	if !discussionToolAllowed(readCustom, true, false) || !discussionToolAllowed(readCustom, true, true) {
		t.Fatal("read-only DiscussionAllowed custom tool should be allowed in both rw and ro bot discussions")
	}
	if !discussionToolAllowed(writeCustom, true, false) {
		t.Fatal("write DiscussionAllowed custom tool should be allowed in rw bot discussion")
	}
	if discussionToolAllowed(writeCustom, true, true) {
		t.Fatal("write DiscussionAllowed custom tool must be blocked when readOnly=true")
	}
	if discussionToolAllowed(readCustom, false, false) || discussionToolAllowed(writeCustom, false, false) {
		t.Fatal("DiscussionAllowed custom tools must stay blocked outside Sailry Bot discussions")
	}
	for _, blocked := range []Tool{ordinaryCustom, unboundCustom, pluginCustom} {
		if discussionToolAllowed(blocked, true, false) {
			t.Fatalf("expected %s to be blocked in discussion", blocked.Definition.Name)
		}
	}
}

func TestProjectLeadDiscussionIdentity(t *testing.T) {
	t.Parallel()
	projectID := protocol.NewProjectID()
	leadAssoc := &protocol.ConversationAssociation{
		Namespace: "example-product",
		Kind:      protocol.ProjectLeadAssociationKind,
		ID:        "project:" + projectID.String(),
	}

	// Bot lead (model execution).
	m := &scriptedModel{scripts: []script{response(text("Lead reply."), finish())}}
	f := newFixture(t, m)
	draft := protocol.DefaultConversationStart()
	draft.Association = leadAssoc
	draft.Config, draft.Execution, draft.Message.Text = &f.session.Config, protocol.ConversationExecutionModel, "Status?"
	turn := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
	f.start()
	f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
	p := promptText(m.calls[0])
	if !strings.Contains(p, "Conversation: project lead discussion.") || !strings.Contains(p, "You are the project lead.") || strings.Contains(p, "group chat") {
		t.Fatalf("unexpected bot project lead prompt:\n%s", p)
	}

	// Team lead + standalone role lead.
	m2 := &scriptedModel{scripts: []script{
		response(text("Role lead reply."), finish()),
		response(text("Team lead reply."), finish()),
	}}
	f2 := newFixture(t, m2)
	leadRole := protocol.DefaultRoleProfile()
	leadRole.ID, leadRole.Key, leadRole.Name = protocol.NewRoleID(), "tech_lead", "Tech Lead"
	leadRole.Description = "Owns architecture"
	leadTeam := protocol.DefaultTeamProfile()
	leadTeam.ID, leadTeam.Key, leadTeam.Name = protocol.NewTeamID(), "core_team", "Core Team"
	if err := f2.db.Node.Write(f2.ctx, func(db *sql.Conn) error {
		out, _, err := store.ExecuteTeamCommand(f2.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: leadRole}})
		if err != nil {
			return err
		}
		leadRole = out.Data.(protocol.RoleProfile)
		leadTeam.Members = []protocol.RoleID{leadRole.ID}
		out, _, err = store.ExecuteTeamCommand(f2.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: leadTeam}})
		if err != nil {
			return err
		}
		leadTeam = out.Data.(protocol.TeamProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	roleDraft := protocol.DefaultConversationStart()
	roleDraft.Association = leadAssoc
	roleDraft.Role = &protocol.RoleReference{ID: leadRole.ID, Revision: leadRole.Revision}
	roleDraft.Config, roleDraft.Execution, roleDraft.Message.Text = &f2.session.Config, protocol.ConversationExecutionTeam, "Review plan"
	f2.start()
	roleTurn := f2.command("start_session", &roleDraft).Data.(protocol.QueuedTurn)
	f2.waitRun(roleTurn.ID, protocol.ConversationStatusCompleted)

	teamDraft := protocol.DefaultConversationStart()
	teamDraft.Association = leadAssoc
	teamDraft.Team = &protocol.TeamSelection{ID: leadTeam.ID, Revision: &leadTeam.Revision}
	teamDraft.Config, teamDraft.Execution, teamDraft.Message.Text = &f2.session.Config, protocol.ConversationExecutionTeam, "Team status"
	teamTurn := f2.command("start_session", &teamDraft).Data.(protocol.QueuedTurn)
	f2.waitRun(teamTurn.ID, protocol.ConversationStatusCompleted)

	rolePrompt := promptText(m2.calls[0])
	teamPrompt := promptText(m2.calls[1])
	if !strings.Contains(rolePrompt, `Conversation: project lead discussion with role "Tech Lead" (key: tech_lead).`) || strings.Contains(rolePrompt, "group chat") {
		t.Fatalf("unexpected role project lead prompt:\n%s", rolePrompt)
	}
	if !strings.Contains(teamPrompt, `Conversation: project lead discussion with team "Core Team".`) || strings.Contains(teamPrompt, "group chat") {
		t.Fatalf("unexpected team project lead prompt:\n%s", teamPrompt)
	}
}

func TestCoordinatorGroupDiscussionPrompts(t *testing.T) {
	m := &scriptedModel{scripts: []script{
		response(text("Coordinator direct reply."), finish()),
		response(text("Alice replying directly."), finish()),
		response(text("Alice recommends keyboard testing."), finish()),
		response(text("Coord recommends a rollout check."), finish()),
		response(text("Coord can still reply."), finish()),
	}}
	f := newFixture(t, m)
	rule := store.DirectoryDiscussionRegistration{
		Module: "example", DirectoryDiscussion: store.DirectoryDiscussion{Namespace: "example-product", Kind: "team_contact", Directory: store.DirectoryTeam},
	}
	rules := store.DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule}
	f.ctx = store.WithDirectoryDiscussions(f.ctx, rules)
	f.r.ctx = store.WithDirectoryDiscussions(f.r.ctx, rules)

	lead := protocol.DefaultRoleProfile()
	lead.ID, lead.Key, lead.Name = protocol.NewRoleID(), "coord", "Coord"
	lead.Description = "Plans and coordinates"
	lead.Instructions = "COORD_ROLE_INSTRUCTION"
	alice := protocol.DefaultRoleProfile()
	alice.ID, alice.Key, alice.Name = protocol.NewRoleID(), "alice", "Alice"
	alice.Description = "Frontend specialist"
	alice.Instructions = "ALICE_ROLE_INSTRUCTION"
	const offlineMessage = "@Alice @Coord give another opinion"
	f.r.authorizeProvider = func(_ context.Context, inv *store.AgentInvocation) error {
		if inv.Message.Text == offlineMessage && inv.Turn.Roles.SelectedRole == alice.ID {
			return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "member account unavailable"}
		}
		return nil
	}

	team := protocol.DefaultTeamProfile()
	team.ID, team.Key, team.Name = protocol.NewTeamID(), "web_group", "Web Group"
	team.Description = "Web product group"
	team.Instructions = "GROUP_EXTRA_INSTRUCTION"

	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: lead}})
		if err != nil {
			return err
		}
		lead = out.Data.(protocol.RoleProfile)
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: alice}})
		if err != nil {
			return err
		}
		alice = out.Data.(protocol.RoleProfile)
		team.Members = []protocol.RoleID{lead.ID, alice.ID}
		team.Lead = &lead.ID
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team}})
		if err != nil {
			return err
		}
		team = out.Data.(protocol.TeamProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	draft := protocol.DefaultConversationStart()
	draft.Association = &protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: team.ID.String()}
	draft.Config = &f.session.Config
	draft.Message.Text = "What is our plan?"
	turn1 := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
	f.start()
	f.waitRun(turn1.ID, protocol.ConversationStatusCompleted)

	turn2 := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session: turn1.Session, ExpectedRevision: turn1.Revision,
		Message: protocol.ConversationInput{
			Text: "@Alice check button alignment",
			References: []protocol.ConversationReference{{
				Label:  "@Alice",
				Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: alice.ID, Revision: alice.Revision}},
			}},
		},
	}).Data.(protocol.QueuedTurn)
	f.waitRun(turn2.ID, protocol.ConversationStatusCompleted)

	groupMessage := protocol.ConversationInput{
		Text: "@Alice @Coord give one release risk each",
		References: []protocol.ConversationReference{
			{Label: "@Alice", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: alice.ID, Revision: alice.Revision}}},
			{Label: "@Coord", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: lead.ID, Revision: lead.Revision}}},
		},
	}
	turn3 := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session: turn1.Session, ExpectedRevision: turn2.Revision, Message: groupMessage,
	}).Data.(protocol.QueuedTurn)
	f.waitRun(turn3.ID, protocol.ConversationStatusCompleted)
	waitSecond := func(first protocol.QueuedTurn) protocol.ConversationRun {
		t.Helper()
		var next string
		if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
			return db.QueryRowContext(f.ctx, "SELECT id FROM turns WHERE session=?1 AND request=?2 AND id<>?3",
				first.Session.String(), first.Request.String(), first.ID.String()).Scan(&next)
		}); err != nil {
			t.Fatal(err)
		}
		id, err := protocol.ParseTurnID(next)
		if err != nil {
			t.Fatal(err)
		}
		return f.waitRun(id, protocol.ConversationStatusCompleted)
	}
	last := waitSecond(turn3)
	if calls := m.count(); calls != 4 {
		t.Fatalf("four addressed replies called the model %d times", calls)
	}

	req1 := promptText(m.calls[0])
	for _, want := range []string{
		`Conversation: group chat "Web Group".`,
		`You are replying in this turn as "Coord", the coordinator of group chat "Web Group".`,
		`Group description: Web product group`,
		`Group instructions: GROUP_EXTRA_INSTRUCTION`,
		"choose one owner per deliverable",
		`COORD_ROLE_INSTRUCTION`,
		`Alice (alice): Frontend specialist`,
	} {
		if !strings.Contains(req1, want) {
			t.Errorf("turn 1 prompt missing %q:\n%s", want, req1)
		}
	}
	req2 := promptText(m.calls[1])
	// The previous speaker's identity remains in history. Only the last
	// discussion_identity section governs this reply.
	start := strings.LastIndex(req2, `<context-section name="discussion_identity">`)
	if start < 0 {
		t.Fatal("missing current discussion identity")
	}
	current, _, closed := strings.Cut(req2[start:], "</context-section>")
	if !closed || !strings.Contains(current, "ALICE_ROLE_INSTRUCTION") || strings.Contains(current, "choose one owner per deliverable") {
		t.Fatal("group member did not receive a separate role from the coordinator")
	}
	for _, want := range []string{
		`Conversation: group chat "Web Group".`,
		`You are replying in this turn as "Alice" (key: alice), a member of group chat "Web Group".`,
		`ALICE_ROLE_INSTRUCTION`,
		`[Speaker: Coord]`,
	} {
		if !strings.Contains(req2, want) {
			t.Errorf("turn 2 prompt missing %q:\n%s", want, req2)
		}
	}
	req3 := promptText(m.calls[2])
	for _, want := range []string{
		`You are replying in this turn as "Alice"`,
		`Addressed members: Alice, Coord`,
	} {
		if !strings.Contains(req3, want) {
			t.Errorf("turn 3 prompt missing %q:\n%s", want, req3)
		}
	}
	req4 := promptText(m.calls[3])
	for _, want := range []string{`You are replying in this turn as "Coord"`, "Alice recommends keyboard testing.", "[Speaker: Alice]"} {
		if !strings.Contains(req4, want) {
			t.Errorf("final group member prompt missing %q:\n%s", want, req4)
		}
	}
	state, err := f.r.load(f.ctx, turn1.Session)
	if err != nil {
		t.Fatal(err)
	}
	var inputs int
	var speakers []string
	for _, rec := range state.Records {
		if rec.Turn != turn3.ID && rec.Turn != last.Turn {
			continue
		}
		if rec.Metadata.Input != nil && rec.Provenance.Author == "user" {
			inputs++
		}
		if rec.Metadata.Presentation != nil && rec.Metadata.Presentation.Speaker != "" {
			speakers = append(speakers, rec.Metadata.Presentation.Speaker)
		}
	}
	if inputs != 1 || !slices.Equal(speakers, []string{"Alice", "Coord"}) {
		t.Errorf("multi-mention produced %d user inputs and replies from %v", inputs, speakers)
	}
	groupMessage.Text = offlineMessage
	first := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session: turn1.Session, ExpectedRevision: state.Session.Revision, Message: groupMessage,
	}).Data.(protocol.QueuedTurn)
	f.waitRun(first.ID, protocol.ConversationStatusFailed)
	waitSecond(first)
	if m.count() != 5 || !strings.Contains(promptText(m.calls[4]), offlineMessage) {
		t.Fatal("the second member did not receive the original message after the first member's failure")
	}
}

func TestGroupChatStripsLeakedSpeakerPrefix(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		chunks []string
		want   string
	}{
		{name: "space after bracket", chunks: []string{"[Spe", "aker: 通用助手] ", "在的，你说。"}, want: "在的，你说。"},
		{name: "newline after bracket", chunks: []string{"[Speaker: 通用助手]\n", "在的，你说。"}, want: "在的，你说。"},
		{name: "leading newline before speaker tag", chunks: []string{"\n", "[Speaker: 通用助手] ", "我会重新派发"}, want: "我会重新派发"},
		{name: "leading space before normal text preserved", chunks: []string{" ", "正常文本"}, want: " 正常文本"},
		{name: "markdown link preserved", chunks: []string{"[docs](https://example.com)", " ok"}, want: "[docs](https://example.com) ok"},
		{name: "normal text zero delay", chunks: []string{"你好", "世界"}, want: "你好世界"},
		{name: "incomplete bracket flushed", chunks: []string{"[Spe"}, want: "[Spe"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			filter := newSpeakerPrefixFilter("通用助手")
			var streamed strings.Builder
			for _, c := range tc.chunks {
				streamed.WriteString(filter.push(c))
			}
			streamed.WriteString(filter.flush())
			if streamed.String() != tc.want {
				t.Fatalf("streamed = %q, want %q", streamed.String(), tc.want)
			}
			if got := canonical.StripSpeakerTag(strings.Join(tc.chunks, "")); got != tc.want {
				t.Fatalf("stripLeadingSpeakerTag = %q, want %q", got, tc.want)
			}
		})
	}
}
