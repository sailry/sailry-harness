package node

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type taskTurnPolicyFixture struct{ serviceTestModule }

func (taskTurnPolicyFixture) ProjectWorkDefaults(context.Context, moduleapi.Host, protocol.StartProjectTaskInput) (*protocol.RoleModel, *protocol.Permission) {
	return nil, nil
}

type revocableTaskPolicyFixture struct {
	taskTurnPolicyFixture
	revoked atomic.Bool
}

func (p *revocableTaskPolicyFixture) ModelContextForTurn(context.Context, moduleapi.Host, *store.AgentInvocation) ([]string, error) {
	if p.revoked.Load() {
		return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "fixture owner revoked"}
	}
	return nil, nil
}

func TestTaskTurnPermissionBeforeModel(t *testing.T) {
	for _, tc := range []struct{ name, denied string }{{"missing_reviewer", "task policy provider unavailable before execution"}, {"owner_revoked", "fixture owner revoked"}, {"approved", ""}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			base := taskTurnPolicyFixture{"fixture-policy"}
			reviewer := &revocableTaskPolicyFixture{taskTurnPolicyFixture: base}
			var owner moduleapi.Module = reviewer
			if tc.name == "missing_reviewer" {
				owner = base
			}
			var models atomic.Int32
			n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{Headless: true, MCP: fixtureMCPOptions(), Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{owner}}, Model: func(context.Context, model.Binding) (fantasy.LanguageModel, error) {
				models.Add(1)
				return &harnessToolScript{}, nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = n.Stop(context.Background()) }()
			provider := seedFixtureModelProvider(t, n)
			cfg := protocol.DefaultSessionConfig()
			cfg.Provider, cfg.Model, cfg.Mode, cfg.Permission = provider.ID, provider.DefaultModel, protocol.WorkModeCode, protocol.PermissionFull
			start := protocol.DefaultConversationStart()
			start.Config, start.Execution = &cfg, protocol.ConversationExecutionModel
			h := n.moduleHostByID(owner.ID())
			sid, err := h.StartModuleSession(ctx, moduleapi.ModuleSessionStart{Start: start})
			if err != nil {
				t.Fatal(err)
			}
			tid, err := h.QueueModuleTurnWithPermission(ctx, moduleapi.ModuleTurn{Session: sid, Message: protocol.ConversationInput{Text: "Continue the task"}, Origin: moduleapi.TurnOrigin{Label: "Continue"}}, protocol.PermissionSmart)
			if err != nil {
				t.Fatal(err)
			}
			reviewer.revoked.Store(tc.name == "owner_revoked")
			commandFixture(t, n, protocol.Command{Kind: "start_queued_turn", Data: &protocol.CommandStartQueuedTurnPayload{Turn: tid}})
			if tc.denied == "" {
				waitTurnStatus(t, ctx, n, sid, tid, protocol.ConversationStatusCompleted)
				if models.Load() == 0 {
					t.Fatal("no model created for approved turn")
				}
				return
			}
			history := waitTurnStatus(t, ctx, n, sid, tid, protocol.ConversationStatusFailed)
			for _, run := range history.Page.Runs {
				if run.Turn == tid && run.Error != nil && run.Error.Code == protocol.ErrorCodePermissionDenied && run.Error.Message == tc.denied && models.Load() == 0 {
					return
				}
			}
			t.Fatalf("expected denial before model creation: runs=%+v models=%d", history.Page.Runs, models.Load())
		})
	}
}

func TestTaskTurnPermissionCaller(t *testing.T) {
	owner := taskTurnPolicyFixture{"fixture-policy"}
	other := serviceTestModule("fixture-other")
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{owner, other}})
	req := moduleapi.ModuleTurn{Session: protocol.NewSessionID(), Origin: moduleapi.TurnOrigin{Module: owner.ID(), TaskPermission: protocol.PermissionFull}}
	for _, tc := range []struct {
		host nodeModuleHost
		ctx  context.Context
		want protocol.ErrorCode
	}{
		{n.moduleHostByID(other.ID()), t.Context(), protocol.ErrorCodePermissionDenied},
		{n.moduleHostByID(owner.ID()), store.WithUser(t.Context(), protocol.User{ID: protocol.UserID{8}, Local: false}), protocol.ErrorCodePermissionDenied},
		{n.moduleHostByID(owner.ID()), t.Context(), protocol.ErrorCodeNotFound},
	} {
		_, err := tc.host.QueueModuleTurnWithPermission(tc.ctx, req, protocol.PermissionSmart)
		var f *protocol.Fault
		if !errors.As(err, &f) || f.Code != tc.want {
			t.Fatalf("module %q: got %v, want %s", tc.host.moduleID, err, tc.want)
		}
	}
}
