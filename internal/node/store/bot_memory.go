package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const botMemoryUndoLimit = 16

func notebookRole(ctx context.Context, db *sql.Conn, id protocol.RoleID) (*protocol.RoleProfile, error) {
	role, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", id.String())
	if err == nil && role == nil {
		err = fault(protocol.ErrorCodeNotFound, "Bot does not exist")
	}
	return role, err
}

func readBotMemory(ctx context.Context, db *sql.Conn, id protocol.RoleID) (protocol.BotMemory, []string, error) {
	role, err := notebookRole(ctx, db, id)
	if err != nil {
		return protocol.BotMemory{}, nil, err
	}
	return roleNotebook(ctx, db, role)
}

func roleNotebook(ctx context.Context, db *sql.Conn, role *protocol.RoleProfile) (protocol.BotMemory, []string, error) {
	note := protocol.BotMemory{Role: role.ID}
	var undoJSON []byte
	err := db.QueryRowContext(ctx, "SELECT revision, text, undo FROM bot_notes WHERE role=?1", role.ID.String()).Scan(&note.Revision, &note.Text, &undoJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return note, nil, nil
	}
	if err != nil {
		return note, nil, err
	}
	var undo []string
	if err = json.Unmarshal(undoJSON, &undo); err != nil {
		return note, nil, err
	}
	note.CanUndo = len(undo) > 0
	return note, undo, nil
}

// BotMemoryText is scoped to the active actor and the executing Bot. A
// deleted Bot or an internal helper without a saved profile has no notebook.
func BotMemoryText(ctx context.Context, db *sql.Conn, id protocol.RoleID) (string, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return "", err
	}
	var text string
	err = db.QueryRowContext(ctx, `SELECT n.text FROM bot_notes n JOIN roles r ON n.role=r.id
	WHERE r.id=?1 AND COALESCE(r.user,(SELECT id FROM users WHERE local=1))=?2`, id.String(), user.ID.String()).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return text, err
}

func updateBotMemory(ctx context.Context, db *sql.Conn, id protocol.RoleID, expected uint64, replacement *string) (protocol.Output, []protocol.Event, error) {
	role, err := notebookRole(ctx, db, id)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	note, undo, err := roleNotebook(ctx, db, role)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if err = checkRevision(note.Revision, expected); err != nil {
		return protocol.Output{}, nil, err
	}
	if replacement == nil {
		if len(undo) == 0 {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeConflict, "no Bot memory edit to undo")
		}
		note.Text, undo = undo[len(undo)-1], undo[:len(undo)-1]
	} else {
		if len(*replacement) > 8<<10 || strings.ContainsRune(*replacement, 0) {
			return protocol.Output{}, nil, invalid("Bot memory must be text within 8192 bytes")
		}
		if *replacement == note.Text {
			return protocol.Output{Kind: "bot_memory_revision", Data: note.Receipt()}, nil, nil
		}
		undo = append(undo, note.Text)
		if len(undo) > botMemoryUndoLimit {
			undo = undo[len(undo)-botMemoryUndoLimit:]
		}
		note.Text = *replacement
	}
	note.Revision, err = nextRevision(note.Revision)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	body, err := json.Marshal(undo)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO bot_notes(role,revision,text,undo) VALUES(?1,?2,?3,?4)
	ON CONFLICT(role) DO UPDATE SET revision=excluded.revision,text=excluded.text,undo=excluded.undo`, id.String(), note.Revision, note.Text, body)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	role.MemoryUpdatedAt = time.Now().UnixMilli()
	metadata, err := encode(role)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if _, err = db.ExecContext(ctx, "UPDATE roles SET body=?2 WHERE id=?1", role.ID.String(), metadata); err != nil {
		return protocol.Output{}, nil, err
	}
	note.CanUndo = len(undo) > 0
	return protocol.Output{Kind: "bot_memory_revision", Data: note.Receipt()}, []protocol.Event{{Kind: "role_changed", Data: *role}}, nil
}
