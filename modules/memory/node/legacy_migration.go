package memorynode

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"strings"
	"unicode"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const notebookMigration = "memory/migrations/bot_notes_v1"

// MigrateProfile runs under the Node startup transaction. The marker, catalog,
// body pages and indexes commit together. The old table remains readable by
// older binaries but the running Node never writes it.
func (module) MigrateProfile(ctx context.Context, db *sql.Conn) error {
	mark, err := db.ExecContext(ctx, "INSERT INTO agent_state(owner,key,body) VALUES('node',?1,'true') ON CONFLICT DO NOTHING", notebookMigration)
	if err != nil {
		return err
	}
	inserted, err := mark.RowsAffected()
	if err != nil || inserted == 0 {
		return err
	}
	type legacyNote struct{ role, owner, name, body string }
	var after string
	for {
		rows, err := db.QueryContext(ctx, `SELECT n.role,coalesce(r.user,(SELECT id FROM users WHERE local=1)),json_extract(r.body,'$.name'),n.text
            FROM bot_notes n JOIN roles r ON r.id=n.role WHERE n.role>?1 AND n.text<>'' ORDER BY n.role LIMIT 64`, after)
		if err != nil {
			return err
		}
		var batch []legacyNote
		for rows.Next() {
			var item legacyNote
			if err := rows.Scan(&item.role, &item.owner, &item.name, &item.body); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, item)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for _, item := range batch {
			if strings.TrimSpace(item.body) == "" {
				continue
			}
			owner, err := protocol.ParseUserID(item.owner)
			if err != nil {
				return err
			}
			user, err := store.ResolveUser(ctx, db, owner)
			if err != nil {
				return err
			}
			owned := store.WithCapturedUser(store.WithUser(ctx, user), owner)
			current, err := store.ReadPlugin(owned, db, storageNamespace)
			if err != nil {
				return err
			}
			if current != nil && !plugins.IsLegacyNativeToolPackage(storageNamespace, current.Summary.Digest) {
				return failFault(protocol.ErrorCodeConflict, "the memory namespace is occupied by another package")
			}
			if err := importLegacyNote(owned, db, item.role, item.name, item.body); err != nil {
				return err
			}
		}
		if len(batch) < 64 {
			return nil
		}
		after = batch[len(batch)-1].role
	}
}

func legacyNoteID(role string) string {
	hash := sha256.Sum256([]byte(notebookMigration + "/" + role))
	hash[6] = hash[6]&0x0f | 0x80
	hash[8] = hash[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", hash[:4], hash[4:6], hash[6:8], hash[8:10], hash[10:16])
}

func importLegacyNote(ctx context.Context, db *sql.Conn, role, name, body string) error {
	client := storageClient{migration: db}
	id := legacyNoteID(role)
	existing, err := client.get(ctx, entryPrefix+id)
	if err != nil || existing.Revision != 0 {
		return err
	} // A tombstone or later owner edit wins.
	title := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name)
	entry := memoryEntry{Summary: memorySummary{ID: id, Bot: &role, Kind: "reference", Title: "Notes for " + title}, Body: body}
	ops, err := client.putOperations(ctx, entry, 0, nil)
	if err != nil {
		return err
	}
	ref := store.NativeMemoryReference()
	for _, op := range ops {
		switch write := op.Data.(type) {
		case protocol.PluginTransactionOperationWritePayload:
			_, err = store.WritePluginValue(ctx, db, ref, write.Key, write.Value, write.ExpectedRevision, nil)
		case protocol.PluginTransactionOperationIndexPayload:
			_, err = store.WritePluginValue(ctx, db, ref, write.Key, write.Value, write.ExpectedRevision, &write.Index)
		default:
			return fmt.Errorf("unexpected memory import operation %q", op.Kind)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
