package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestTryConsumeStandingApprovalCustomToolUsesItsFixedProject(t *testing.T) {
	t.Parallel()
	storage, _, source, parent, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	op := protocol.ToolOperationStartProjectTask
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		projA, err := projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		projB, err := projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		ownerCtx := WithUser(ctx, owner)
		one := uint64(1)
		if _, _, err = CreateStandingApproval(ownerCtx, db, protocol.StandingApprovalDraft{
			Module: "assistant", Operation: op, Scope: protocol.StandingApprovalScope{Project: &projA.ID}, MaxUses: &one,
		}, now); err != nil {
			return err
		}
		begin := func(callID string, binding *ApprovalBinding) (protocol.ConversationApproval, error) {
			args := json.RawMessage(`{"answer":"yes"}`)
			call := canonical.ToolRequest{ID: callID, Name: binding.Tool, Arguments: args}
			rec := canonical.NewRecord(parent, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}), now)
			rec.Provenance.Author = "assistant"
			if _, _, err := AppendCanonical(ownerCtx, db, source.ID, rec); err != nil {
				return protocol.ConversationApproval{}, err
			}
			app, _, err := BeginApproval(ownerCtx, db, parent, canonical.ToolIdentity{ID: &callID, Name: binding.Tool, Arguments: args}, binding, now)
			if err == nil && (app.State != protocol.ConversationApprovalStatePending || app.CanRemember) {
				err = fmt.Errorf("custom tool approval starts %s (remember=%v)", app.State, app.CanRemember)
			}
			return app, err
		}
		custom := func(project protocol.ProjectID) *ApprovalBinding {
			return &ApprovalBinding{Module: "assistant", Tool: "answer", DiscussionAllowed: true, AllowStandingApproval: true,
				StandingOperation: &op, StandingProject: &project}
		}

		// Another project's grant never approves the call.
		app, err := begin("custom-b", custom(projB.ID))
		if err != nil {
			return err
		}
		if got, _, matched, err := TryConsumeStandingApproval(ownerCtx, db, app, custom(projB.ID), now); err != nil || matched || got.State != protocol.ConversationApprovalStatePending {
			return fmt.Errorf("project B matched project A's grant: matched=%v err=%v", matched, err)
		}
		// Without opting in, a matching grant is ignored.
		optOut := custom(projA.ID)
		optOut.AllowStandingApproval = false
		app, err = begin("custom-opt-out", optOut)
		if err != nil {
			return err
		}
		if _, _, matched, err := TryConsumeStandingApproval(ownerCtx, db, app, optOut, now); err != nil || matched {
			return fmt.Errorf("opt-out custom tool matched: %v %v", matched, err)
		}
		// The fixed project matches and consumes the one use.
		app, err = begin("custom-a", custom(projA.ID))
		if err != nil {
			return err
		}
		got, _, matched, err := TryConsumeStandingApproval(ownerCtx, db, app, custom(projA.ID), now)
		if err != nil || !matched || got.State != protocol.ConversationApprovalStateApproved || got.Source != protocol.ConversationApprovalSourceStandingGrant {
			return fmt.Errorf("project A custom tool not approved: matched=%v state=%s err=%v", matched, got.State, err)
		}
		app, err = begin("custom-a2", custom(projA.ID))
		if err != nil {
			return err
		}
		if _, _, matched, err := TryConsumeStandingApproval(ownerCtx, db, app, custom(projA.ID), now); err != nil || matched {
			return fmt.Errorf("exhausted grant matched again: %v %v", matched, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestListProjectSessionsReturnsNewestTopLevelSessionsOfOneProject(t *testing.T) {
	t.Parallel()
	storage, node, source, _, _ := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		ownerCtx := WithUser(ctx, owner)
		projA, err := projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		projB, err := projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		create := func(project protocol.ProjectID) (protocol.SessionID, error) {
			out, _, err := createSession(ownerCtx, db, node, "", protocol.CommandCreateSessionPayload{Project: &project, Config: &source.Config})
			if err != nil {
				return protocol.SessionID{}, err
			}
			return out.Data.(protocol.Session).ID, nil
		}
		first, err := create(projA.ID)
		if err != nil {
			return err
		}
		if _, err = create(projB.ID); err != nil {
			return err
		}
		second, err := create(projA.ID)
		if err != nil {
			return err
		}
		got, err := ListProjectSessions(ownerCtx, db, projA.ID, 32)
		if err != nil {
			return err
		}
		if len(got) != 2 || got[0].Session.ID != second || got[1].Session.ID != first {
			return fmt.Errorf("project sessions = %+v", got)
		}
		if limited, err := ListProjectSessions(ownerCtx, db, projA.ID, 1); err != nil || len(limited) != 1 || limited[0].Session.ID != second {
			return fmt.Errorf("limited list = %+v, %v", limited, err)
		}
		for _, limit := range []int{0, 33} {
			if _, err := ListProjectSessions(ownerCtx, db, projA.ID, limit); err == nil {
				return fmt.Errorf("limit %d was accepted", limit)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStartProjectWorkConfigUsesProjectExecutorModelBelowBoundModels(t *testing.T) {
	t.Parallel()
	storage, _, _, _, _ := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		providers, err := readProviderIDs(ctx, db)
		if err != nil || len(providers) == 0 {
			return fmt.Errorf("fixture provider: %v", err)
		}
		model := &protocol.RoleModel{Provider: providers[0], Model: "fixture"}
		draft := protocol.DefaultConversationStart()
		// A captured desktop model may have been removed before delivery. An
		// explicitly configured model must not depend on resolving that fallback.
		missingSource := &protocol.RoleModel{Provider: protocol.NewProviderID(), Model: "removed"}
		// Without Node defaults, only the executor model makes the work runnable.
		if _, err := startProjectWorkConfig(ctx, db, draft, protocol.DefaultRoleSnapshot(), nil); err == nil {
			return fmt.Errorf("project work started without any model")
		}
		withModel, err := startProjectWorkConfig(WithProjectExecutorModel(ctx, model), db, draft, protocol.DefaultRoleSnapshot(), missingSource)
		if err != nil {
			return err
		}
		if withModel.Provider != providers[0] || withModel.Model != "fixture" {
			return fmt.Errorf("executor model not applied: %+v", withModel)
		}
		if WithProjectExecutorModel(ctx, &protocol.RoleModel{}) != ctx || WithProjectExecutorModel(ctx, nil) != ctx {
			return fmt.Errorf("empty executor model changed the context")
		}
		for _, perm := range []protocol.Permission{protocol.PermissionAsk, protocol.PermissionProject, protocol.PermissionFull} {
			p := perm
			withPerm, err := startProjectWorkConfig(WithProjectExecutorPermission(WithProjectExecutorModel(ctx, model), &p), db, draft, protocol.DefaultRoleSnapshot(), nil)
			if err != nil {
				return err
			}
			if withPerm.Permission != perm {
				return fmt.Errorf("executor permission = %q, want %q", withPerm.Permission, perm)
			}
		}
		invalidPerm := protocol.Permission("invalid")
		if WithProjectExecutorPermission(ctx, nil) != ctx || WithProjectExecutorPermission(ctx, &invalidPerm) != ctx {
			return fmt.Errorf("invalid executor permission changed the context")
		}
		// Role without its own bound model inherits draft.Config (source Bot/Group model)
		// when Node defaults are unset, and a group's per-member override in draft.Model wins.
		roleID := protocol.NewRoleID()
		roleSnap := protocol.RoleSnapshot{
			Execution:    protocol.ConversationExecutionTeam,
			SelectedRole: roleID,
			Profiles:     []protocol.RoleProfile{{ID: roleID, Name: "Engineer", Revision: 1}},
		}
		roleDraft := protocol.DefaultConversationStart()
		roleDraft.Role = &protocol.RoleReference{ID: roleID, Revision: 1}
		fallbackCfg := protocol.DefaultSessionConfig()
		fallbackCfg.Provider, fallbackCfg.Model = providers[0], "source-model"
		roleDraft.Config = &fallbackCfg
		inherited, err := startProjectWorkConfig(ctx, db, roleDraft, roleSnap, nil)
		if err != nil {
			return fmt.Errorf("role without model did not inherit draft.Config: %v", err)
		}
		if inherited.Provider != providers[0] || inherited.Model != "source-model" {
			return fmt.Errorf("inherited config = %+v, want source-model", inherited)
		}
		roleDraft.Model = &protocol.RoleModel{Provider: providers[0], Model: "fixture"}
		overridden, err := startProjectWorkConfig(ctx, db, roleDraft, roleSnap, missingSource)
		if err != nil {
			return fmt.Errorf("group member model override failed: %v", err)
		}
		if overridden.Provider != providers[0] || overridden.Model != "fixture" {
			return fmt.Errorf("overridden config = %+v, want fixture", overridden)
		}
		for _, tc := range []struct {
			input string
			want  protocol.WorkMode
		}{
			{string(protocol.WorkModeCode), protocol.WorkModeCode},
			{string(protocol.WorkModePlan), protocol.WorkModeCode},
			{string(protocol.WorkModeFlagship), protocol.WorkModeFlagship},
		} {
			mode, opts, err := resolveProjectTaskMode(ctx, db, tc.input)
			if err != nil || mode != tc.want || len(opts) != 0 {
				return fmt.Errorf("resolveProjectTaskMode(%q) = (%q, %v, %v), want %q", tc.input, mode, opts, err, tc.want)
			}
			withMode, err := startProjectWorkConfig(WithProjectExecutorMode(WithProjectExecutorModel(ctx, model), mode, opts), db, draft, protocol.DefaultRoleSnapshot(), nil)
			if err != nil || withMode.Mode != tc.want {
				return fmt.Errorf("executor mode(%q) = (%q, %v), want %q", tc.input, withMode.Mode, err, tc.want)
			}
		}
		roSnap := roleSnap
		roSnap.Profiles = append([]protocol.RoleProfile(nil), roleSnap.Profiles...)
		roSnap.Profiles[0].ReadOnly = true
		roConfig, err := startProjectWorkConfig(ctx, db, roleDraft, roSnap, nil)
		if err != nil || roConfig.Mode != protocol.WorkModeCode {
			return fmt.Errorf("read-only role project task mode = (%q, %v), want %q", roConfig.Mode, err, protocol.WorkModeCode)
		}
		silentDraft := draft
		silentDraft.Silent = true
		silentConfig, err := startProjectWorkConfig(WithProjectExecutorModel(ctx, model), db, silentDraft, protocol.DefaultRoleSnapshot(), nil)
		if err != nil || !silentConfig.Silent {
			return fmt.Errorf("silent project task config = (%+v, %v), want Silent=true", silentConfig, err)
		}
		if _, _, err := resolveProjectTaskMode(ctx, db, "unknown_mode"); err == nil {
			return fmt.Errorf("expected invalid mode error")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func readProviderIDs(ctx context.Context, db *sql.Conn) ([]protocol.ProviderID, error) {
	rows, err := db.QueryContext(ctx, "SELECT id FROM providers ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []protocol.ProviderID
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, err
		}
		id, err := protocol.ParseProviderID(text)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
