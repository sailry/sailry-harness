package creativenode

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

type service struct {
	host moduleapi.Host
	db   moduleapi.ModuleDB
}

func (*module) OpenModuleService(ctx context.Context, _ string) (moduleapi.ModuleService, error) {
	host, _, ok := moduleapi.ModuleCallEnvironment(ctx)
	if !ok || host == nil {
		return nil, errors.New("Creative Space requires a Node host")
	}
	db, err := host.OpenModuleDB(ctx, ModuleID)
	if err != nil {
		return nil, err
	}
	if err := db.Write(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS canvases (
			project TEXT NOT NULL, id TEXT NOT NULL,
			summary BLOB NOT NULL, body BLOB NOT NULL, PRIMARY KEY(project, id))`)
		if err != nil {
			return err
		}
		_, err = conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS destinations (
			project TEXT NOT NULL, session TEXT NOT NULL, canvas TEXT NOT NULL,
			frame TEXT NOT NULL, PRIMARY KEY(project, session))`)
		if err != nil {
			return err
		}
		_, err = conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS output_receipts (
			project TEXT NOT NULL, session TEXT NOT NULL, body BLOB NOT NULL,
			PRIMARY KEY(project, session))`)
		if err != nil {
			return err
		}
		_, err = conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS output_resets (
			project TEXT NOT NULL, canvas TEXT NOT NULL, revision INTEGER NOT NULL,
			reset_ms INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY(project, canvas))`)
		if err != nil {
			return err
		}
		// Keep revision fences from profiles written before timed deliveries.
		var timed bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info('output_resets') WHERE name='reset_ms')`).Scan(&timed); err != nil {
			return err
		}
		if !timed {
			_, err = conn.ExecContext(ctx, `ALTER TABLE output_resets ADD COLUMN reset_ms INTEGER NOT NULL DEFAULT 0`)
		}
		return err
	}); err != nil {
		return nil, err
	}
	return &service{host: host, db: db}, nil
}

// ModuleDB is owned and closed by the Node's profile store.
func (*service) Close() error { return nil }

func denied() error {
	return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "Canvas access denied"}
}

func invalid(message string) error {
	return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: message}
}

func (s *service) Call(ctx context.Context, _ protocol.NodeID, _ protocol.RequestID, call protocol.NativeModuleCall) (json.RawMessage, error) {
	if call.Module != ModuleID || call.Scope != "" || call.ProjectID == (protocol.ProjectID{}) {
		return nil, denied()
	}
	if err := call.Validate(); err != nil {
		return nil, invalid(err.Error())
	}
	var req model.Request
	if err := protocol.DecodeObject(call.Input, &req, []string{"project", "action"}, true); err != nil {
		return nil, invalid("Invalid canvas request")
	}
	if req.Project != call.ProjectID.String() || req.Action != call.Action {
		return nil, denied()
	}
	readOnly := req.ReadOnly()
	if call.ReadOnly != readOnly {
		return nil, invalid("Canvas action does not match read-only flag")
	}
	// Controller calls also pass through Node authorization. Native tools use
	// ServiceFor directly, so recheck live access here for both entry points.
	if err := s.host.CheckProjectAccess(ctx, call.ProjectID, false); err != nil {
		return nil, err
	}
	if req.Session != "" || req.Action == "get_destination" || req.Action == "set_destination" || req.Action == "retry_output" {
		id, err := protocol.ParseSessionID(req.Session)
		if err != nil || id == (protocol.SessionID{}) {
			return nil, invalid("A valid session is required")
		}
		session, err := s.host.ReadSession(ctx, id)
		if err != nil {
			return nil, err
		}
		if session.ID != id || session.Project == nil || *session.Project != call.ProjectID || (session.Archived && req.Action == "retry_output") {
			return nil, denied()
		}
		req.Session = id.String()
	}
	transaction := s.db.Write
	if readOnly {
		transaction = s.db.Read
	}
	var output json.RawMessage
	err := transaction(ctx, func(conn *sql.Conn) error {
		result, err := apply(ctx, conn, req)
		if err != nil {
			return err
		}
		// Reject an oversized response before committing a write: the caller
		// must be able to receive the resulting revision over a paired link.
		output, err = json.Marshal(result)
		if err != nil {
			return err
		}
		if len(output) > protocol.NativeModuleJSONLimit {
			return &protocol.Fault{Code: protocol.ErrorCodeLimitExceeded, Message: "Canvas result exceeds the native call limit"}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return output, nil
}
