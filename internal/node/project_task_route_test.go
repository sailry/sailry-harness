package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRoutedSourceSettingsRequirePairedDesktop(t *testing.T) {
	t.Parallel()
	desk := nodeFixture(t)
	self := desk.ID()
	for _, target := range []protocol.NodeID{self, {77}} {
		template := protocol.StartProjectTaskInput{
			ExecutionNode: &target, Project: protocol.NewProjectID(), Message: "Start project work",
		}
		model, policy := template, template
		model.SourceModel = &protocol.RoleModel{Provider: protocol.NewProviderID(), Model: "fixture"}
		policy.SourcePermission = new(protocol.PermissionFull)
		for _, input := range []protocol.StartProjectTaskInput{model, policy} {
			req := protocol.NewRequest(self, protocol.Command{Kind: "start_project_task", Data: &input})
			_, err := desk.Dispatch(t.Context(), self, req)
			if f, ok := errors.AsType[*protocol.Fault](err); !ok || f.Code != protocol.ErrorCodePermissionDenied {
				t.Fatalf("controller-supplied source settings got %v", err)
			}
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			for _, op := range []protocol.ToolOperation{protocol.ToolOperationStartProjectTask, protocol.ToolOperationCreateProjectTodo} {
				var tool scopedToolCall
				if err := tool.projectTask(op, raw, false); err == nil {
					t.Fatalf("%s accepted model-supplied source settings", op)
				}
			}
		}
	}
}

func TestAdmitRoutedProjectTaskUnitDefaultsTaskIDAndTransientClassification(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	desk := nodeFixture(t)
	peerID := protocol.NodeID{77}
	if err := desk.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		if err := store.PairPeerIdentity(ctx, db, desk.ID(), peerID, link.DirectionHost, true); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "UPDATE identity_peer_origins SET name='Executor' WHERE peer=?1", peerID[:]); err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, "INSERT INTO configuration_sync_peers(peer,side,user) VALUES (?1,'executor',?2)", peerID[:], owner.ID.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Omit Task (nil): admitRoutedProjectTask must default input.Task = &req.ID
	// so ReadTaskRoute succeeds instead of failing with invalid_request.
	draft := protocol.StartProjectTaskInput{
		Project:       protocol.NewProjectID(),
		ExecutionNode: &peerID,
		Message:       "Default task ID check",
		Title:         "Default task ID",
	}
	req := protocol.NewRequest(desk.ID(), protocol.Command{Kind: "start_project_task", Data: &draft})
	admitted, err := desk.Dispatch(ctx, desk.ID(), req)
	if err != nil {
		t.Fatal(err)
	}
	res := <-admitted.Completion
	if res.Fault == nil || res.Fault.Code != protocol.ErrorCodeUnavailable {
		t.Fatalf("expected unavailable after ReadTaskRoute passed with defaulted Task ID, got %+v", res)
	}

	activeCtx := context.Background()
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		err     error
		nodeCtx context.Context
		want    bool
	}{
		{context.DeadlineExceeded, activeCtx, true},
		{&protocol.Fault{Code: protocol.ErrorCodeUnavailable}, activeCtx, true},
		{&protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown}, activeCtx, true},
		{context.Canceled, canceledCtx, true},
		{context.Canceled, activeCtx, false},
		{&protocol.Fault{Code: protocol.ErrorCodeInvalidRequest}, activeCtx, false},
		{&protocol.Fault{Code: protocol.ErrorCodeNotFound}, activeCtx, false},
		{&protocol.Fault{Code: protocol.ErrorCodePermissionDenied}, activeCtx, false},
	} {
		if got := isTransientRoutedTaskError(tc.err, tc.nodeCtx); got != tc.want {
			t.Fatalf("isTransientRoutedTaskError(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}
