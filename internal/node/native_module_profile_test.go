package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type profileEventServiceFixture struct {
	nativeServiceFixture
	allowProfile bool
	callEvents   func(context.Context, protocol.NodeID, protocol.RequestID, protocol.NativeModuleCall) (json.RawMessage, []protocol.Event, error)
}

func (f *profileEventServiceFixture) AllowProfileScope() bool { return f.allowProfile }

func (f *profileEventServiceFixture) CallWithEvents(ctx context.Context, caller protocol.NodeID, id protocol.RequestID, call protocol.NativeModuleCall) (json.RawMessage, []protocol.Event, error) {
	return f.callEvents(ctx, caller, id, call)
}

func TestProfileScopedNativeModuleAndEvents(t *testing.T) {
	projectOnly := &nativeServiceFixture{
		serviceTestModule: "project/only",
		open:              func(context.Context, string) (moduleapi.ModuleService, error) { return nil, nil },
		close:             func() error { return nil },
	}
	projectOnly.open = func(context.Context, string) (moduleapi.ModuleService, error) { return projectOnly, nil }
	projectOnly.call = func(context.Context, protocol.NodeID, protocol.RequestID, protocol.NativeModuleCall) (json.RawMessage, error) {
		return json.RawMessage(`{"ok":true}`), nil
	}

	profileMod := &profileEventServiceFixture{
		nativeServiceFixture: nativeServiceFixture{
			serviceTestModule: "board/profile",
			close:             func() error { return nil },
		},
		allowProfile: true,
	}
	profileMod.open = func(context.Context, string) (moduleapi.ModuleService, error) { return profileMod, nil }
	profileMod.callEvents = func(ctx context.Context, caller protocol.NodeID, id protocol.RequestID, call protocol.NativeModuleCall) (json.RawMessage, []protocol.Event, error) {
		host, path, ok := moduleapi.ModuleCallEnvironment(ctx)
		if !ok || host == nil || path != "" {
			t.Fatalf("unexpected profile call environment: ok=%t path=%q", ok, path)
		}
		return json.RawMessage(`{"items":1}`), []protocol.Event{
			{Kind: "project_task_work_changed", Data: protocol.EventProjectTaskWorkChangedPayload{}},
		}, nil
	}

	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{projectOnly, profileMod}, DisableManagementRoutes: true})

	// Project-only module MUST fail closed on profile-scoped calls without ProjectID.
	denied := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{
		Kind: protocol.CallNativeModule,
		Data: protocol.NativeModuleCall{
			Module: projectOnly.ID(),
			Action: "list",
			Scope:  protocol.NativeModuleScopeProfile,
			Input:  json.RawMessage(`{}`),
		},
	}))
	if denied.Fault == nil || denied.Fault.Code != protocol.ErrorCodePermissionDenied {
		t.Fatalf("project-only module allowed profile scope: %+v", denied)
	}

	// Opt-in ProfileModuleService succeeds without ProjectID and commits its
	// user-scoped project_task_work_changed event cleanly.
	before := snapshotFixture(t, n).Cursor
	okResp := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{
		Kind: protocol.CallNativeModule,
		Data: protocol.NativeModuleCall{
			Module: profileMod.ID(),
			Action: "board_list",
			Scope:  protocol.NativeModuleScopeProfile,
			Input:  json.RawMessage(`{}`),
		},
	}))
	if okResp.Fault != nil {
		t.Fatalf("profile module call failed: %+v", okResp.Fault)
	}
	if got := string(okResp.Output.Data.(*protocol.NativeModuleResult).Output); got != `{"items":1}` {
		t.Fatalf("profile module output = %s", got)
	}
	after := snapshotFixture(t, n).Cursor
	if after <= before {
		t.Fatalf("expected board event cursor to advance: before=%d after=%d", before, after)
	}

	// Emitting pointer *EventProjectTaskWorkChangedPayload must not panic.
	profileMod.callEvents = func(ctx context.Context, _ protocol.NodeID, _ protocol.RequestID, _ protocol.NativeModuleCall) (json.RawMessage, []protocol.Event, error) {
		return json.RawMessage(`{"ptr":true}`), []protocol.Event{
			{Kind: "project_task_work_changed", Data: &protocol.EventProjectTaskWorkChangedPayload{}},
		}, nil
	}
	ptrResp := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{
		Kind: protocol.CallNativeModule,
		Data: protocol.NativeModuleCall{
			Module: profileMod.ID(),
			Action: "board_ptr",
			Scope:  protocol.NativeModuleScopeProfile,
			Input:  json.RawMessage(`{}`),
		},
	}))
	if ptrResp.Fault != nil {
		t.Fatalf("pointer EventProjectTaskWorkChangedPayload failed: %+v", ptrResp.Fault)
	}

	// Unknown scope must fail closed even for a ProfileModuleService.
	badScope := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{
		Kind: protocol.CallNativeModule,
		Data: protocol.NativeModuleCall{
			Module: profileMod.ID(),
			Action: "board_list",
			Scope:  "global",
			Input:  json.RawMessage(`{}`),
		},
	}))
	if badScope.Fault == nil || (badScope.Fault.Code != protocol.ErrorCodePermissionDenied && badScope.Fault.Code != protocol.ErrorCodeInvalidRequest) {
		t.Fatalf("unknown scope was not rejected: %+v", badScope)
	}

	// ReadOnly native module calls skip durable ledger storage and reject emitted events.
	countRequests := func() int {
		var count int
		if err := n.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
			return db.QueryRowContext(t.Context(), "SELECT count(*) FROM requests").Scan(&count)
		}); err != nil {
			t.Fatal(err)
		}
		return count
	}
	beforeReqCount := countRequests()
	profileMod.callEvents = func(ctx context.Context, _ protocol.NodeID, _ protocol.RequestID, _ protocol.NativeModuleCall) (json.RawMessage, []protocol.Event, error) {
		return json.RawMessage(`{"readonly":true}`), nil, nil
	}
	roCall := protocol.NativeModuleCall{
		Module:   profileMod.ID(),
		Action:   "board_list",
		Scope:    protocol.NativeModuleScopeProfile,
		ReadOnly: true,
		Input:    json.RawMessage(`{}`),
	}
	roAdmit, err := n.Dispatch(t.Context(), n.ID(), protocol.NewRequest(n.ID(), protocol.Command{Kind: protocol.CallNativeModule, Data: roCall}))
	if err != nil || roAdmit.Receipt.Durable {
		t.Fatalf("read-only dispatch admit = (%+v, %v), want Durable=false", roAdmit.Receipt, err)
	}
	if roResp := <-roAdmit.Completion; roResp.Fault != nil || string(roResp.Output.Data.(*protocol.NativeModuleResult).Output) != `{"readonly":true}` {
		t.Fatalf("read-only response = %+v", roResp)
	}
	if afterReqCount := countRequests(); afterReqCount != beforeReqCount {
		t.Fatalf("read-only native call wrote durable requests: before=%d after=%d", beforeReqCount, afterReqCount)
	}
	profileMod.callEvents = func(ctx context.Context, _ protocol.NodeID, _ protocol.RequestID, _ protocol.NativeModuleCall) (json.RawMessage, []protocol.Event, error) {
		return json.RawMessage(`{"bad":true}`), []protocol.Event{{Kind: "project_task_work_changed", Data: protocol.EventProjectTaskWorkChangedPayload{}}}, nil
	}
	if roEvResp := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{Kind: protocol.CallNativeModule, Data: roCall})); roEvResp.Fault == nil || roEvResp.Fault.Code != protocol.ErrorCodeInvalidRequest {
		t.Fatalf("read-only call emitting events was not rejected: %+v", roEvResp)
	}

	// PublishNotification rejects invalid NotificationKind and cross-user SessionID.
	host := nodeModuleHost{node: n}
	if _, err := host.PublishNotification(t.Context(), protocol.NotificationDraft{
		Title: "Bad kind", Message: "Should fail", Kind: protocol.NotificationKind("bogus"),
	}); err == nil {
		t.Fatal("PublishNotification accepted invalid NotificationKind")
	}
	// Create a session owned by a different user to verify PublishNotification blocks cross-user injection.
	cfg := sessionConfigFixture(t, n)
	created := commandFixture(t, n, protocol.Command{
		Kind: "create_session",
		Data: protocol.CommandCreateSessionPayload{Config: &cfg},
	}).Data.(protocol.Session)
	if err := n.profile.Store.Node.Write(t.Context(), func(db *sql.Conn) error {
		other, err := store.CreateUser(t.Context(), db, "Other user")
		if err != nil {
			return err
		}
		_, err = db.ExecContext(t.Context(), "UPDATE sessions SET owner=?1 WHERE id=?2", other.ID.String(), created.ID.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := host.PublishNotification(t.Context(), protocol.NotificationDraft{
		Title: "Injected", Message: "Should fail", Kind: protocol.NotificationKindInfo, Session: &created.ID,
	}); err == nil {
		t.Fatal("PublishNotification allowed cross-user session injection")
	}
}

func TestSessionAssociationChannelPersistence(t *testing.T) {
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	cfg := sessionConfigFixture(t, n)
	ch := &protocol.ExternalRef{
		Provider: "feishu",
		Kind:     "chat",
		ID:       "oc_group_99",
		Key:      "FEISHU-99",
		URL:      "https://open.feishu.cn/open-apis/im/v1/chats/oc_group_99",
	}
	draft := protocol.DefaultConversationStart()
	draft.Config = &cfg
	draft.Execution = protocol.ConversationExecutionModel
	draft.Message.Text = "Sync channel"
	draft.Association = &protocol.ConversationAssociation{
		Namespace: "example-product",
		Kind:      protocol.GroupChatAssociationKind,
		ID:        "feishu:oc_group_99",
		Channel:   ch,
	}
	started := commandFixture(t, n, protocol.Command{Kind: "start_session", Data: &draft}).Data.(protocol.QueuedTurn)
	var got protocol.Session
	var listed []protocol.Session
	if err := n.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
		var err error
		got, err = store.ReadSession(t.Context(), db, started.Session)
		if err != nil {
			return err
		}
		listed, err = store.ReadSessions(t.Context(), db)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got.Association == nil || got.Association.Channel == nil || *got.Association.Channel != *ch {
		t.Fatalf("ReadSession did not persist Channel: %+v", got.Association)
	}
	found := false
	for _, s := range listed {
		if s.ID == started.Session {
			found = s.Association != nil && s.Association.Channel != nil && *s.Association.Channel == *ch
		}
	}
	if !found {
		t.Fatalf("ReadSessions did not persist Channel for %s: %+v", started.Session, listed)
	}
}
