package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type moduleTurnsFixture struct {
	serviceTestModule
	mu                sync.Mutex
	host              moduleapi.Host
	reentrantResultCh chan error
	reentrantCtxCh    chan error
	approvalOp        protocol.ToolOperation
}

func (m *moduleTurnsFixture) OpenModuleService(ctx context.Context, _ string) (moduleapi.ModuleService, error) {
	host, _, ok := moduleapi.ModuleCallEnvironment(ctx)
	if !ok || host == nil {
		return nil, errors.New("missing call environment")
	}
	m.mu.Lock()
	m.host = host
	m.mu.Unlock()
	return &moduleTurnsService{}, nil
}

func (m *moduleTurnsFixture) Host() moduleapi.Host {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.host
}

func (m *moduleTurnsFixture) ToolsForTurn(_ context.Context, host moduleapi.Host, inv *store.AgentInvocation) ([]engine.Tool, error) {
	tools := []engine.Tool{
		{
			Definition: fantasy.FunctionTool{
				Name:        "trigger_reentrant",
				Description: "Attempt re-entrant QueueModuleTurn from inside a running turn",
				InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			},
			SchemaJSON: json.RawMessage(`{"type":"object","properties":{}}`),
			Execute: func(ctx context.Context, _ canonical.ToolRequest) engine.ToolResult {
				// Attempt re-entrancy via both the turn-scoped host and the service host + tool ctx.
				_, err1 := host.QueueModuleTurn(context.Background(), moduleapi.ModuleTurn{
					Session:   inv.Session.ID,
					Message:   protocol.ConversationInput{Text: "reentrant via modHost"},
					Origin:    moduleapi.TurnOrigin{Label: "Loop"},
					AutoStart: true,
				})
				if m.reentrantResultCh != nil {
					m.reentrantResultCh <- err1
				}
				serviceHost := m.Host()
				var err2 error
				if serviceHost != nil {
					_, err2 = serviceHost.QueueModuleTurn(ctx, moduleapi.ModuleTurn{
						Session:   inv.Session.ID,
						Message:   protocol.ConversationInput{Text: "reentrant via ctx"},
						Origin:    moduleapi.TurnOrigin{Label: "Loop2"},
						AutoStart: true,
					})
				}
				if m.reentrantCtxCh != nil {
					m.reentrantCtxCh <- err2
				}
				return engine.ToolResult{Value: map[string]any{"checked": true}}
			},
		},
	}
	if m.approvalOp != "" {
		gated, err := host.ScopedTool(inv, moduleapi.ScopedToolConfig{Spec: moduleapi.ToolSpec{
			Name: "fixture_gated_action", Operation: m.approvalOp, Description: "Approval-gated action", Initial: true,
		}})
		if err != nil {
			return nil, err
		}
		tools = append(tools, gated)
	}
	return tools, nil
}

type moduleTurnsService struct{}

func (*moduleTurnsService) AllowProfileScope() bool { return true }
func (*moduleTurnsService) Close() error            { return nil }
func (*moduleTurnsService) Call(context.Context, protocol.NodeID, protocol.RequestID, protocol.NativeModuleCall) (json.RawMessage, error) {
	return json.RawMessage(`{"ok":true}`), nil
}

func waitTurnStatus(t *testing.T, ctx context.Context, n *Node, session protocol.SessionID, turn protocol.TurnID, want protocol.ConversationStatus) protocol.ConversationHistory {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var history protocol.ConversationHistory
		if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			history, err = store.ReadConversation(ctx, db, session, nil, 100)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for _, run := range history.Page.Runs {
			if run.Turn == turn && run.Status == want {
				return history
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for turn %s status %s", turn, want)
		case <-time.After(25 * time.Millisecond):
		}
	}
	t.Fatalf("turn %s never reached status %s", turn, want)
	return protocol.ConversationHistory{}
}

func TestModuleTurnsExecutionIdempotencyReentrancyBudgetAndNotices(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	script := &harnessToolScript{}
	reentrantHostCh := make(chan error, 1)
	reentrantCtxCh := make(chan error, 1)
	mod := &moduleTurnsFixture{
		serviceTestModule: "mod/assistant",
		reentrantResultCh: reentrantHostCh,
		reentrantCtxCh:    reentrantCtxCh,
	}

	n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		Headless: true,
		MCP:      fixtureMCPOptions(),
		Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{mod}},
		Model:    func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return script, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Stop(context.Background()) }()

	provider := seedFixtureModelProvider(t, n)
	cfg := protocol.DefaultSessionConfig()
	cfg.Provider, cfg.Model, cfg.Permission, cfg.Mode = provider.ID, provider.DefaultModel, protocol.PermissionAsk, protocol.WorkModeCode

	host := mod.Host()
	start := protocol.DefaultConversationStart()
	start.Config = &cfg
	start.Execution = protocol.ConversationExecutionModel
	start.Title = "Module brief session"

	// 1. StartModuleSession creates session idempotently without admitting an empty turn.
	sessionID, err := host.StartModuleSession(ctx, moduleapi.ModuleSessionStart{Start: start, IdempotencyKey: "brief-sess"})
	if err != nil {
		t.Fatal(err)
	}
	sameSessionID, err := host.StartModuleSession(ctx, moduleapi.ModuleSessionStart{Start: start, IdempotencyKey: "brief-sess"})
	if err != nil || sameSessionID != sessionID {
		t.Fatalf("StartModuleSession idempotency failed: got %s, want %s (err=%v)", sameSessionID, sessionID, err)
	}

	// 2. QueueModuleTurn triggers a real engine execution, checks re-entrancy inside its tool, and records TurnOrigin.
	script.mu.Lock()
	script.calls = [][2]string{{"trigger_reentrant", `{}`}}
	script.mu.Unlock()

	turnID, err := host.QueueModuleTurn(ctx, moduleapi.ModuleTurn{
		Session: sessionID,
		Message: protocol.ConversationInput{Text: "Run morning check"},
		Origin: moduleapi.TurnOrigin{
			Module:  "spoofed/module",
			Label:   "Daily brief",
			Locales: map[string]string{"zh-CN": "每日简报"},
		},
		IdempotencyKey: "wake-ev-1",
		AutoStart:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Duplicate idempotency key returns the first turn ID.
	dupTurnID, err := host.QueueModuleTurn(ctx, moduleapi.ModuleTurn{
		Session:        sessionID,
		Message:        protocol.ConversationInput{Text: "Duplicate"},
		Origin:         moduleapi.TurnOrigin{Label: "Daily brief"},
		IdempotencyKey: "wake-ev-1",
		AutoStart:      true,
	})
	if err != nil || dupTurnID != turnID {
		t.Fatalf("duplicate QueueModuleTurn returned %s, want %s (err=%v)", dupTurnID, turnID, err)
	}

	// Wait for completion and assert both re-entrancy guards rejected same-session QueueModuleTurn with ErrorCodeBusy (not Conflict).
	history := waitTurnStatus(t, ctx, n, sessionID, turnID, protocol.ConversationStatusCompleted)
	for label, ch := range map[string]chan error{"modHost": reentrantHostCh, "ctx": reentrantCtxCh} {
		select {
		case reErr := <-ch:
			if !isFaultCode(reErr, protocol.ErrorCodeBusy) || isFaultCode(reErr, protocol.ErrorCodeConflict) || !strings.Contains(strings.ToLower(reErr.Error()), "re-entrant") {
				t.Fatalf("re-entrant %s call expected busy (not conflict) mentioning re-entrant, got: %v", label, reErr)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for re-entrancy check (%s)", label)
		}
	}

	// Canonical user entry carries TurnOrigin with non-spoofable Module and keeps prompt text for the model.
	foundOriginEntry := false
	for _, entry := range history.Page.Entries {
		if entry.Turn == turnID && entry.Author == "user" {
			if entry.TurnOrigin == nil || entry.TurnOrigin.Module != "mod/assistant" || entry.TurnOrigin.Label != "Daily brief" || entry.TurnOrigin.Locales["zh-CN"] != "每日简报" {
				t.Fatalf("canonical entry missing expected TurnOrigin: %+v", entry)
			}
			foundOriginEntry = true
		}
	}
	if !foundOriginEntry {
		t.Fatalf("no canonical user entry found for turn %s in %+v", turnID, history.Page.Entries)
	}

	// 3. Daily limit enforced through Node host.
	if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		return store.SaveModuleTurnLimit(ctx, db, 1)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := host.QueueModuleTurn(ctx, moduleapi.ModuleTurn{
		Session:        sessionID,
		Message:        protocol.ConversationInput{Text: "Over limit"},
		Origin:         moduleapi.TurnOrigin{Label: "Over"},
		IdempotencyKey: "wake-ev-over",
		AutoStart:      true,
	}); !isFaultCode(err, protocol.ErrorCodeLimitExceeded) {
		t.Fatalf("expected limit_exceeded, got: %v", err)
	}

	// 4. Actionable notice publish, in-place key update, and resolve through Node host.
	n1, err := host.PublishNotification(ctx, protocol.NotificationDraft{
		Title:   "Brief 1",
		Message: "Draft 1",
		Kind:    protocol.NotificationKindInfo,
		Key:     "brief/lead",
		Target:  &protocol.NotificationTarget{Page: "page:example-assistant", Payload: json.RawMessage(`{"id":"1"}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	n2, err := host.PublishNotification(ctx, protocol.NotificationDraft{
		Title:   "Brief 2",
		Message: "Draft 2",
		Kind:    protocol.NotificationKindWarning,
		Key:     "brief/lead",
		Target:  &protocol.NotificationTarget{Page: "page:example-assistant", Payload: json.RawMessage(`{"id":"2"}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if n2.ID != n1.ID || n2.Sequence <= n1.Sequence || n2.Content.Title != "Brief 2" {
		t.Fatalf("republish did not update in place: n1=%+v n2=%+v", n1, n2)
	}
	if err := host.ResolveNotification(ctx, "brief/lead"); err != nil {
		t.Fatal(err)
	}
	snap := snapshotFixture(t, n)
	for _, item := range snap.Notifications {
		if item.ID == n1.ID {
			t.Fatalf("resolved notification still present in snapshot: %+v", item)
		}
	}

	// 5. Missing/deleted session returns ErrorCodeNotFound; archived session returns ErrorCodeExpired (not Conflict).
	if _, err := host.QueueModuleTurn(ctx, moduleapi.ModuleTurn{
		Session:        protocol.NewSessionID(),
		Message:        protocol.ConversationInput{Text: "Missing session"},
		Origin:         moduleapi.TurnOrigin{Label: "Missing"},
		IdempotencyKey: "wake-ev-missing",
		AutoStart:      true,
	}); !isFaultCode(err, protocol.ErrorCodeNotFound) {
		t.Fatalf("missing session expected not_found, got: %v", err)
	}

	var sessionRev uint64
	if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		sess, err := store.ReadSession(ctx, db, sessionID)
		if err != nil {
			return err
		}
		sessionRev = sess.Revision
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	commandFixture(t, n, protocol.Command{
		Kind: "set_session_archived",
		Data: protocol.CommandSetSessionArchivedPayload{
			Session:          sessionID,
			ExpectedRevision: sessionRev,
			Archived:         true,
		},
	})
	if _, err := host.QueueModuleTurn(ctx, moduleapi.ModuleTurn{
		Session:        sessionID,
		Message:        protocol.ConversationInput{Text: "Archived session"},
		Origin:         moduleapi.TurnOrigin{Label: "Archived"},
		IdempotencyKey: "wake-ev-archived",
		AutoStart:      true,
	}); !isFaultCode(err, protocol.ErrorCodeExpired) || isFaultCode(err, protocol.ErrorCodeConflict) {
		t.Fatalf("archived session expected expired (not conflict), got: %v", err)
	}
}

func TestModuleTurnApprovalGateAndWaitingNotice(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	script := &harnessToolScript{}
	mod := &moduleTurnsFixture{
		serviceTestModule: "mod/approvals",
		approvalOp:        protocol.ToolOperationCreateProjectTodo,
	}
	n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		Headless: true,
		MCP:      fixtureMCPOptions(),
		Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{mod}},
		Model:    func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return script, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Stop(context.Background()) }()

	provider := seedFixtureModelProvider(t, n)
	cfg := protocol.DefaultSessionConfig()
	cfg.Provider, cfg.Model, cfg.Permission, cfg.Mode = provider.ID, provider.DefaultModel, protocol.PermissionAsk, protocol.WorkModeCode

	host := mod.Host()
	start := protocol.DefaultConversationStart()
	start.Config = &cfg
	start.Execution = protocol.ConversationExecutionModel
	start.Title = "Approval module turn"
	sessionID, err := host.StartModuleSession(ctx, moduleapi.ModuleSessionStart{Start: start})
	if err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(protocol.StartProjectTaskInput{Message: "Check approval"})
	script.mu.Lock()
	script.calls = [][2]string{{"fixture_gated_action", string(args)}}
	script.mu.Unlock()

	turnID, err := host.QueueModuleTurn(ctx, moduleapi.ModuleTurn{
		Session:        sessionID,
		Message:        protocol.ConversationInput{Text: "Create a todo"},
		Origin:         moduleapi.TurnOrigin{Label: "Triage"},
		IdempotencyKey: "triage-1",
		AutoStart:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify the module turn pauses on pending approval and publishes a durable approval waiting notice.
	deadline := time.Now().Add(10 * time.Second)
	var approvalID protocol.ApprovalID
	for time.Now().Before(deadline) && approvalID == (protocol.ApprovalID{}) {
		var history protocol.ConversationHistory
		if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			history, err = store.ReadConversation(ctx, db, sessionID, nil, 100)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for _, a := range history.Page.Approvals {
			if a.Turn == turnID && a.State == protocol.ConversationApprovalStatePending {
				approvalID = a.ID
				break
			}
		}
		if approvalID == (protocol.ApprovalID{}) {
			time.Sleep(25 * time.Millisecond)
		}
	}
	if approvalID == (protocol.ApprovalID{}) {
		t.Fatal("approval-gated tool inside module turn did not wait for user approval")
	}

	// Check durable waiting notice exists for the session.
	snap := snapshotFixture(t, n)
	foundNotice := false
	for _, notice := range snap.Notifications {
		if notice.Content.Session != nil && *notice.Content.Session == sessionID && notice.Content.Kind == protocol.NotificationKindWarning {
			foundNotice = true
			break
		}
	}
	if !foundNotice {
		t.Fatalf("expected durable waiting approval notice for module turn, got: %+v", snap.Notifications)
	}

	// Reject approval so turn settles cleanly before shutdown.
	commandFixture(t, n, protocol.Command{Kind: "resolve_approval", Data: protocol.CommandResolveApprovalPayload{
		Session:  sessionID,
		Approval: approvalID,
		Decision: protocol.ConversationDecision{Kind: "deny"},
	}})
	waitTurnStatus(t, ctx, n, sessionID, turnID, protocol.ConversationStatusCompleted)

	// Non-local paired callers MUST be denied for StartModuleSession, QueueModuleTurn, and ResolveNotification.
	var otherUser protocol.User
	if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		otherUser, err = store.CreateUser(ctx, db, "Remote peer")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	remoteCtx := store.WithUser(ctx, otherUser)
	if _, err := host.StartModuleSession(remoteCtx, moduleapi.ModuleSessionStart{Start: start}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("non-local StartModuleSession = %v, want permission_denied", err)
	}
	if _, err := host.QueueModuleTurn(remoteCtx, moduleapi.ModuleTurn{
		Session: sessionID,
		Message: protocol.ConversationInput{Text: "Unauthorized"},
		Origin:  moduleapi.TurnOrigin{Label: "Remote"},
	}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("non-local QueueModuleTurn = %v, want permission_denied", err)
	}
	if err := host.ResolveNotification(remoteCtx, "brief/lead"); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("non-local ResolveNotification = %v, want permission_denied", err)
	}
	if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if _, _, err := store.StartModuleSession(remoteCtx, db, n.ID(), n.profile.Ownership.Path, "mod/approvals", start, "", time.Now()); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return err
		}
		if _, _, err := store.QueueModuleTurn(remoteCtx, db, n.ID(), "mod/approvals", sessionID, protocol.ConversationInput{Text: "Unauthorized"}, protocol.TurnOrigin{Label: "Remote"}, "", false, time.Now()); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("store non-local module turn guard failed: %v", err)
	}
}
