package store

import (
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOpeningConversationSnapshotPaging(t *testing.T) {
	t.Parallel()
	storage, session := snapshotHistoryFixture(t, 90, 10)
	ctx := t.Context()
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		full, err := ReadConversationSnapshot(ctx, db, session, 20, nil)
		if err != nil {
			return err
		}
		head, err := ReadOpeningConversationSnapshot(ctx, db, session, nil)
		if err != nil {
			return err
		}
		p := head.Page
		if len(full.Page.Entries) != 90 || len(p.Entries) != 32 || len(p.Runs) != 4 || p.NextBefore == nil || *p.NextBefore != p.Runs[0].Turn || !slices.Equal(head.Missing, []protocol.TurnID{p.Runs[0].Turn}) {
			return fmt.Errorf("unexpected opening page: %d runs, %d entries, missing %v, cursor %v", len(p.Runs), len(p.Entries), head.Missing, p.NextBefore)
		}
		turn, err := ReadConversationTurn(ctx, db, session, head.Missing[0], p.Revision, &p.Entries[0].Sequence, 100)
		if err != nil {
			return err
		}
		older, err := ReadConversation(ctx, db, session, p.NextBefore, 20)
		if err != nil {
			return err
		}
		entries := slices.Concat(older.Page.Entries, turn.Entries, p.Entries)
		if older.Page.NextBefore != nil || turn.NextBefore != nil || !reflect.DeepEqual(entries, full.Page.Entries) {
			return errors.New("opening cursors lost or duplicated history")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestHistorySparseMembershipKeepsAdmissionCursor(t *testing.T) {
	t.Parallel()
	storage, session := snapshotHistoryFixture(t, 270, 1)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		// The most recent 256 admissions include only two members. Admission
		// 15 sits exactly on the inclusive lower edge of that window.
		if _, err := db.ExecContext(ctx, `DELETE FROM conversation_turns WHERE turn IN (SELECT id FROM turns WHERE rowid BETWEEN 16 AND 269)`); err != nil {
			return err
		}
		var before *protocol.TurnID
		for _, want := range [][]uint64{{13, 14, 15, 270}, {9, 10, 11, 12}, {5, 6, 7, 8}, {1, 2, 3, 4}} {
			runs, next, err := historyRuns(ctx, db, session, before, 4)
			if err != nil {
				return err
			}
			var got []uint64
			for _, run := range runs {
				got = append(got, run.Sequence)
			}
			if !slices.Equal(got, want) || (next == nil) != (want[0] == 1) {
				return fmt.Errorf("sparse recipients %v, cursor %v; want %v", got, next, want)
			}
			before = next
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestOpeningConversationSnapshotKeepsLiveState(t *testing.T) {
	t.Parallel()
	storage, node, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		pending, err := addActivityFixtureInteraction(ctx, db, turn, now, false)
		if err != nil {
			return err
		}
		attachment := protocol.Attachment{ID: protocol.NewAttachmentID(), Spec: protocol.AttachmentSpec{Worktree: session.Worktree, Name: "source.txt", MediaType: "text/plain", Size: 1, Revision: strings.Repeat("a", 64)}}
		if err = InsertAttachment(ctx, db, node, attachment); err != nil {
			return err
		}
		if err = BindTurnAttachments(ctx, db, turn, []protocol.AttachmentID{attachment.ID}); err != nil {
			return err
		}
		drafts := []protocol.ConversationDraft{{ID: "stream", Turn: turn, Author: "assistant", Branch: "main", Parts: []protocol.ConversationPart{{Kind: "text", Data: "working"}}}}
		for i, kb := range []int{300, 300, 600} {
			entry, err := appendActivityFixtureText(ctx, db, session.ID, turn, strings.Repeat("x", kb*1024), now)
			if err != nil {
				return err
			}
			if i == 0 {
				continue
			}
			head, err := ReadOpeningConversationSnapshot(ctx, db, session.ID, drafts)
			if err != nil {
				return err
			}
			p := head.Page
			if !reflect.DeepEqual(head.Drafts, drafts) || len(p.Approvals) != 1 || p.Approvals[0].ID != pending.approval || len(p.Questions) != 1 || p.Questions[0].ID != pending.question {
				return errors.New("opening snapshot lost an off-page interaction or draft")
			}
			if len(p.Runs) != 1 || p.Runs[0].Input == nil || !reflect.DeepEqual(p.Runs[0].Input.Attachments, []protocol.Attachment{attachment}) {
				return errors.New("opening snapshot lost the active input attachment")
			}
			if len(p.Entries) != 1 || p.Entries[0].ID != entry.ID || !slices.Equal(head.Missing, []protocol.TurnID{turn}) || p.NextBefore != nil {
				return fmt.Errorf("unexpected byte-limited snapshot at %d KiB: %d entries, missing %v", kb, len(p.Entries), head.Missing)
			}
			older, err := ReadConversationTurn(ctx, db, session.ID, turn, p.Revision, &entry.Sequence, 100)
			if err != nil {
				return err
			}
			if len(older.Entries) != int(entry.Sequence)-1 || older.NextBefore != nil {
				return errors.New("turn continuation inherited the opening byte budget")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
