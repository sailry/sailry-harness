package store

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io/fs"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
	turso "turso.tech/database/tursogo"
)

// Keep the failed step and the original stack in process. The receipt still
// holds only the protocol fault, never a database error or a private path.
type commandFailure struct {
	stage, cause string
	error
}

func (e *commandFailure) Unwrap() error { return e.error }

func commandFailed(stage string, err error) error {
	if f, ok := errors.AsType[*protocol.Fault](err); ok && f.Code != protocol.ErrorCodeInternal {
		return err
	}
	return &commandFailure{stage: stage, error: logging.WrapStack(err)}
}

// CommandFailureStage returns a fixed step name if the operation provides one.
func CommandFailureStage(err error) string {
	if e, ok := errors.AsType[*commandFailure](err); ok {
		return e.stage
	}
	return ""
}

// CommandFailureCause uses typed errors only. In particular, never use the
// database message, which can contain user data or SQL.
func CommandFailureCause(err error) string {
	if e, ok := errors.AsType[*commandFailure](err); ok && e.cause != "" {
		return e.cause
	}
	switch {
	case errors.Is(err, turso.ErrTursoConstraint):
		return "storage_constraint"
	case errors.Is(err, turso.ErrTursoBusy):
		return "storage_busy"
	case errors.Is(err, turso.ErrTursoReadOnly):
		return "storage_read_only"
	case IsStorageFull(err):
		return "storage_full"
	case errors.Is(err, turso.ErrTursoNotADb), errors.Is(err, turso.ErrTursoCorrupt):
		return "storage_corrupt"
	case errors.Is(err, turso.ErrTursoConnClosed), errors.Is(err, sql.ErrConnDone), errors.Is(err, driver.ErrBadConn):
		return "storage_connection"
	case errors.Is(err, sql.ErrNoRows):
		return "storage_missing_row"
	case errors.Is(err, turso.ErrTursoInterrupt):
		return "storage_interrupted"
	case errors.Is(err, turso.ErrTursoMisuse):
		return "storage_misuse"
	case errors.Is(err, turso.ErrTursoGeneric):
		return "storage_engine"
	case errors.Is(err, fs.ErrPermission):
		return "permission_denied"
	case errors.Is(err, fs.ErrNotExist):
		return "file_missing"
	}
	if _, ok := errors.AsType[*json.SyntaxError](err); ok {
		return "invalid_json"
	}
	if _, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return "invalid_json_type"
	}
	return ""
}
