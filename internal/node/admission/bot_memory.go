package admission

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Earlier notebook edits retained their original request and echoed the note
// in the receipt. Keep the exact request digest and the original revision.
func migrateBotMemoryReceipts(ctx context.Context, db *sql.Conn) error {
	const migration = "sailry.bot_memory_receipts_v1"
	marked, err := db.ExecContext(ctx, "INSERT INTO agent_state(owner,key,body) VALUES('node',?1,'true') ON CONFLICT DO NOTHING", migration)
	if err != nil {
		return err
	}
	inserted, err := marked.RowsAffected()
	if err != nil || inserted == 0 {
		return err
	}
	var after int64
	for {
		rows, err := db.QueryContext(ctx, `SELECT rowid,body FROM requests WHERE rowid>?1
			AND CASE WHEN json_valid(body) THEN json_extract(body,'$.command.kind') END='save_bot_memory'
			ORDER BY rowid LIMIT 64`, after)
		if err != nil {
			return err
		}
		type rowDigest struct {
			row    int64
			digest []byte
		}
		var batch []rowDigest
		for rows.Next() {
			var body []byte
			if err = rows.Scan(&after, &body); err != nil {
				break
			}
			batch = append(batch, rowDigest{after, CredentialBody(body)})
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
		if err != nil {
			return err
		}
		for _, item := range batch {
			if _, err = db.ExecContext(ctx, "UPDATE requests SET body=?2 WHERE rowid=?1", item.row, item.digest); err != nil {
				return err
			}
		}
		if len(batch) < 64 {
			break
		}
	}
	_, err = db.ExecContext(ctx, `UPDATE requests SET result=json_set(json_remove(result,'$.Ok.data.text'),'$.Ok.kind','bot_memory_revision')
		WHERE CASE WHEN json_valid(result) THEN json_extract(result,'$.Ok.kind') END='bot_memory'`)
	return err
}

// A forwarding peer can still receive a legacy full-note write result. Strip
// that text at admission as well, while preserving the metadata for inspection.
func privateReceipt(out protocol.Output) protocol.Output {
	if out.Kind == "bot_memory" {
		if note, ok := protocol.DataAs[protocol.BotMemory](out.Data); ok {
			return protocol.Output{Kind: "bot_memory_revision", Data: note.Receipt()}
		}
	}
	return out
}
