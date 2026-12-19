package store

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOpeningPreviewPastToolBurst(t *testing.T) {
	storage, _, s, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		m := canonical.NewMessage(canonical.User, canonical.Text(0, "Original question"))
		r := canonical.NewRecord(turn, "message", &m, now)
		r.Provenance.Author = "user"
		if _, _, err := AppendCanonical(ctx, db, s.ID, r); err != nil {
			return err
		}
		for i := range 160 {
			if i == 128 {
				if _, err := appendActivityFixtureText(ctx, db, s.ID, turn, "Latest update", now); err != nil {
					return err
				}
			}
			if _, _, err := AppendCanonical(ctx, db, s.ID, perfHistoryRecord(turn, now, i*32, 160*32, 0)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		h, err := readOpeningPreview(ctx, db, s.ID, 3)
		if err != nil {
			return err
		}
		entries := h.Page.Entries
		if len(entries) != 2 || entries[0].Parts[0].Data != "Original question" || entries[1].Parts[0].Data != "Latest update" {
			t.Errorf("tool requests displaced visible text: %d entries", len(entries))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A retained turn can have an input outside this session's membership.
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		if _, err := db.ExecContext(ctx, `DELETE FROM conversation_events WHERE session=?1 AND sequence=(SELECT min(sequence) FROM agent_events WHERE turn=?2 AND json_extract(body,'$.provenance.author')='user')`, s.ID.String(), turn.String()); err != nil {
			return err
		}
		h, err := readOpeningPreview(ctx, db, s.ID, 3)
		if err == nil && (len(h.Page.Entries) != 1 || h.Page.Entries[0].Parts[0].Data != "Latest update") {
			t.Error("preview exposed a message outside the conversation")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestOpeningPreviewVisibleText(t *testing.T) {
	storage, _, s, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		add := func(record canonical.Record) error { _, _, err := AppendCanonical(ctx, db, s.ID, record); return err }
		m := canonical.NewMessage(canonical.User, canonical.Text(0, "question"), canonical.Text(1, "private context"), canonical.Text(2, "capabilities"), canonical.Text(3, "notice"))
		r := canonical.NewRecord(turn, "message", &m, now)
		r.Provenance.Author = "user"
		a, b, c := uint64(1), uint64(2), uint64(3)
		r.Metadata.Input = &canonical.Input{ContextPart: &a, CapabilityPart: &b, NoticePart: &c}
		if err := add(r); err != nil {
			return err
		}
		hidden := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "invisible"))
		h := canonical.NewRecord(turn, "message", &hidden, now)
		h.Provenance.Author = "assistant"
		h.Metadata.Runtime = &canonical.Runtime{UserVisible: false}
		if err := add(h); err != nil {
			return err
		}
		request := canonical.Block{Index: 1, Kind: "tool_request", Data: &canonical.ToolRequest{ID: "big", Name: "read_file", Arguments: []byte(`{"path":"secret"}`)}}
		reply := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "reply"), request)
		v := canonical.NewRecord(turn, "message", &reply, now)
		v.Provenance.Author = "assistant"
		if err := add(v); err != nil {
			return err
		}
		_, err := appendActivityFixtureToolResult(ctx, db, s.ID, turn, []byte(`{"content":"`+strings.Repeat("x", 512<<10)+`"}`), now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		h, err := readOpeningPreview(ctx, db, s.ID, 3)
		if err != nil {
			return err
		}
		if h.Page.Session != s.ID || len(h.Page.Runs) != 1 || h.Page.Runs[0].Input != nil || h.Page.NextBefore != nil || len(h.Page.Entries) != 2 {
			t.Errorf("bad preview: %d runs, %d entries", len(h.Page.Runs), len(h.Page.Entries))
			return nil
		}
		for i, want := range []string{"question", "reply"} {
			e := h.Page.Entries[i]
			if len(e.Parts) != 1 || e.Parts[0].Kind != "text" || e.Parts[0].Data != want {
				t.Errorf("unexpected visible content at %d", i)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
