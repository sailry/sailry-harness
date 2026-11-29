package admission_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLedger(t *testing.T) {
	ctx := context.Background()
	node := protocol.NodeID{1}
	caller := protocol.NodeID{2}
	storage, err := store.Open(ctx, t.TempDir(), node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storage.Close() })
	write := storage.Node.Write
	request := func() (protocol.Request, []byte) {
		value := protocol.NewRequest(node, protocol.Command{Kind: "set_queue_paused", Data: &protocol.CommandSetQueuePausedPayload{}})
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return value, body
	}
	admit := func(value protocol.Request, body []byte) *link.Response {
		t.Helper()
		var previous *link.Response
		if err := write(ctx, func(db *sql.Conn) error {
			var err error
			previous, err = admission.Admit(ctx, db, caller, value, body)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return previous
	}
	inspect := func(value protocol.Request, body []byte) protocol.RequestOutcome {
		t.Helper()
		var outcome protocol.RequestOutcome
		if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			outcome, err = admission.Inspect(ctx, db, caller, value.ID, admission.Digest(body))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return outcome
	}
	recover := func() {
		t.Helper()
		if err := write(ctx, func(db *sql.Conn) error { return admission.Recover(ctx, db) }); err != nil {
			t.Fatal(err)
		}
	}
	applied := link.Response{Output: protocol.Output{Kind: "notifications_updated"}}
	failed := link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "storage transaction was rolled back; retry the operation"}}

	t.Run("recover legacy notebook receipts", func(t *testing.T) {
		note := protocol.BotMemory{Role: protocol.NewRoleID(), Revision: 7, CanUndo: true, Text: "retired notebook contents"}
		for _, command := range []protocol.Command{
			{Kind: "save_bot_memory", Data: protocol.SaveBotMemory{Role: note.Role, ExpectedRevision: 6, Text: note.Text}},
			{Kind: "undo_bot_memory", Data: protocol.UndoBotMemory{Role: note.Role, ExpectedRevision: 6}},
		} {
			req := protocol.NewRequest(node, command)
			body, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			legacy, err := json.Marshal(protocol.Result[protocol.Output, protocol.Fault]{Ok: &protocol.Output{Kind: "bot_memory", Data: note}})
			if err != nil {
				t.Fatal(err)
			}
			if err = write(ctx, func(db *sql.Conn) error {
				_, err := db.ExecContext(ctx, "INSERT INTO requests(caller,id,body,status,result) VALUES(?1,?2,?3,'completed',?4)", caller[:], req.ID.String(), body, string(legacy))
				if err != nil {
					return err
				}
				// Recreate this receipt as if it came from the old profile.
				if _, err = db.ExecContext(ctx, "DELETE FROM agent_state WHERE owner='node' AND key='sailry.bot_memory_receipts_v1'"); err != nil {
					return err
				}
				return admission.Recover(ctx, db)
			}); err != nil {
				t.Fatal(err)
			}
			replay := admit(req, body)
			if replay == nil || replay.Fault != nil {
				t.Fatal(replay)
			}
			revision, ok := protocol.DataAs[protocol.BotMemoryRevision](replay.Output.Data)
			if !ok || replay.Output.Kind != "bot_memory_revision" || revision != note.Receipt() {
				t.Fatal("legacy receipt lost its revision or retained its text", replay)
			}
			if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
				var kept, result []byte
				if err := db.QueryRowContext(ctx, "SELECT body,result FROM requests WHERE caller=?1 AND id=?2", caller[:], req.ID.String()).Scan(&kept, &result); err != nil {
					return err
				}
				if bytes.Contains(kept, []byte(note.Text)) || bytes.Contains(result, []byte(note.Text)) {
					t.Fatal("migration kept private text")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("opaque package source input is admitted by digest", func(t *testing.T) {
		value := protocol.NewRequest(node, protocol.Command{Kind: protocol.CallPackageSource, Data: protocol.PackageSourceCall{
			Operation: "report", Input: json.RawMessage(`{"body":"private source content"}`),
		}})
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if first := admit(value, body); first != nil {
			t.Fatal("unexpected initial receipt", first)
		}
		if err := admission.Settle(ctx, write, caller, value.ID, applied); err != nil {
			t.Fatal(err)
		}
		if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
			var kept []byte
			if err := db.QueryRowContext(ctx, "SELECT body FROM requests WHERE caller=?1 AND id=?2", caller[:], value.ID.String()).Scan(&kept); err != nil {
				return err
			}
			if !bytes.Equal(kept, admission.CredentialBody(body)) {
				t.Fatal("source report retained its message")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if replay := admit(value, body); replay == nil || replay.Fault != nil || replay.Output.Kind != applied.Output.Kind {
			t.Fatal("failed to replay the source receipt", replay)
		}
	})

	t.Run("ordered ID outside the age window", func(t *testing.T) {
		for name, id := range map[string]string{
			"too old":    "00000000-0001-7000-8000-000000000001",
			"too future": "ffffffff-ffff-7000-8000-000000000001",
		} {
			t.Run(name, func(t *testing.T) {
				value, _ := request()
				var err error
				value.ID, err = protocol.ParseRequestID(id)
				if err != nil {
					t.Fatal(err)
				}
				body, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				err = write(ctx, func(db *sql.Conn) error {
					_, err := admission.Admit(ctx, db, caller, value, body)
					return err
				})
				var fault *protocol.Fault
				if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeOutcomeUnknown {
					t.Fatalf("admitting out-of-window request = %v", err)
				}
				if outcome := inspect(value, body); outcome.Kind != "unrecorded" {
					t.Fatalf("out-of-window inspection = %#v", outcome)
				}
			})
		}
	})

	t.Run("lost reply and duplicate retry", func(t *testing.T) {
		value, body := request()
		if outcome := inspect(value, body); outcome.Kind != "not_admitted" {
			t.Fatalf("before admission = %#v", outcome)
		}
		if previous := admit(value, body); previous != nil {
			t.Fatalf("first admission = %#v", previous)
		}
		// The duplicate of a running request is never run again.
		if previous := admit(value, body); previous == nil || previous.Fault == nil || previous.Fault.Code != protocol.ErrorCodeOutcomeUnknown {
			t.Fatalf("duplicate while running = %#v", previous)
		}
		if outcome := inspect(value, body); outcome.Kind != "admitted" {
			t.Fatalf("running = %#v", outcome)
		}
		if err := admission.Settle(ctx, write, caller, value.ID, applied); err != nil {
			t.Fatal(err)
		}
		// The reply was lost: both the retry and the query return the stored result.
		if previous := admit(value, body); previous == nil || previous.Fault != nil || previous.Output.Kind != "notifications_updated" {
			t.Fatalf("duplicate after completion = %#v", previous)
		}
		outcome := inspect(value, body)
		result, ok := outcome.Data.(protocol.Result[protocol.Output, protocol.Fault])
		if outcome.Kind != "completed" || !ok || result.Ok == nil || result.Ok.Kind != "notifications_updated" {
			t.Fatalf("completed = %#v", outcome)
		}
		changed := value
		changed.Command = protocol.Command{Kind: "set_queue_paused", Data: &protocol.CommandSetQueuePausedPayload{Paused: true}}
		other, err := json.Marshal(changed)
		if err != nil {
			t.Fatal(err)
		}
		var conflict *protocol.Fault
		err = write(ctx, func(db *sql.Conn) error {
			_, err := admission.Admit(ctx, db, caller, changed, other)
			return err
		})
		if !errors.As(err, &conflict) || conflict.Code != protocol.ErrorCodeConflict {
			t.Fatalf("same identifier with other content = %v", err)
		}
		if err := admission.Settle(ctx, write, caller, value.ID, failed); !errors.Is(err, admission.ErrNotAdmitted) {
			t.Fatalf("second result for a completed request = %v", err)
		}
	})

	t.Run("crash between admission and result", func(t *testing.T) {
		value, body := request()
		admit(value, body)
		recover() // the next start of the Node
		for range 2 {
			if outcome := inspect(value, body); outcome.Kind != "unknown" {
				t.Fatalf("interrupted = %#v", outcome)
			}
			if previous := admit(value, body); previous == nil || previous.Fault == nil || previous.Fault.Code != protocol.ErrorCodeOutcomeUnknown {
				t.Fatalf("retry of an interrupted request = %#v", previous)
			}
			// Unknown is final: a late result and another start leave it alone.
			if err := admission.Settle(ctx, write, caller, value.ID, applied); !errors.Is(err, admission.ErrNotAdmitted) {
				t.Fatalf("late result = %v", err)
			}
			recover()
		}
	})

	t.Run("an unknown outcome resolved by the Node that holds the request", func(t *testing.T) {
		unknown := link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "remote outcome could not be confirmed"}}
		for name, lose := range map[string]func(protocol.Request){
			"recorded": func(value protocol.Request) {
				if err := admission.Settle(ctx, write, caller, value.ID, unknown); err != nil {
					t.Fatal(err)
				}
			},
			"interrupted": func(protocol.Request) { recover() },
		} {
			value, body := request()
			admit(value, body)
			// A running request is settled, never resolved.
			if err := admission.Resolve(ctx, write, caller, value.ID, applied); !errors.Is(err, admission.ErrNotAdmitted) {
				t.Fatalf("%s: resolving a running request = %v", name, err)
			}
			lose(value)
			if previous := admit(value, body); previous == nil || previous.Fault == nil || previous.Fault.Code != protocol.ErrorCodeOutcomeUnknown {
				t.Fatalf("%s: before the answer = %#v", name, previous)
			}
			if err := admission.Resolve(ctx, write, caller, value.ID, applied); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			outcome := inspect(value, body)
			result, ok := outcome.Data.(protocol.Result[protocol.Output, protocol.Fault])
			if outcome.Kind != "completed" || !ok || result.Ok == nil || result.Ok.Kind != "notifications_updated" {
				t.Fatalf("%s: resolved = %#v", name, outcome)
			}
			if previous := admit(value, body); previous == nil || previous.Fault != nil || previous.Output.Kind != "notifications_updated" {
				t.Fatalf("%s: replay after the answer = %#v", name, previous)
			}
			// A known result is final: a second answer does not replace it.
			if err := admission.Resolve(ctx, write, caller, value.ID, failed); !errors.Is(err, admission.ErrNotAdmitted) {
				t.Fatalf("%s: second answer = %v", name, err)
			}
			if previous := admit(value, body); previous == nil || previous.Fault != nil {
				t.Fatalf("%s: a known result was replaced: %#v", name, previous)
			}
		}
		// A stored failure of any other kind is known and stays.
		value, body := request()
		admit(value, body)
		if err := admission.Settle(ctx, write, caller, value.ID, failed); err != nil {
			t.Fatal(err)
		}
		if err := admission.Resolve(ctx, write, caller, value.ID, applied); !errors.Is(err, admission.ErrNotAdmitted) {
			t.Fatalf("resolving a known failure = %v", err)
		}
	})

	t.Run("failed result write", func(t *testing.T) {
		defer admission.SetSettleRetry(time.Millisecond)()
		value, body := request()
		admit(value, body)
		attempts := 0
		flaky := func(ctx context.Context, callback func(*sql.Conn) error) error {
			if attempts++; attempts < 3 {
				return failed.Fault
			}
			return write(ctx, callback)
		}
		if err := admission.Settle(ctx, flaky, caller, value.ID, failed); err != nil || attempts != 3 {
			t.Fatalf("settle = %v after %d attempts", err, attempts)
		}
		outcome := inspect(value, body)
		result, ok := outcome.Data.(protocol.Result[protocol.Output, protocol.Fault])
		if outcome.Kind != "completed" || !ok || result.Err == nil || result.Err.Code != protocol.ErrorCodeBusy {
			t.Fatalf("failed request = %#v", outcome)
		}

		// A stopping Node writes once more and then leaves the row to Recover.
		value, body = request()
		admit(value, body)
		stopping, cancel := context.WithCancel(ctx)
		cancel()
		attempts = 0
		broken := func(context.Context, func(*sql.Conn) error) error { attempts++; return failed.Fault }
		if err := admission.Settle(stopping, broken, caller, value.ID, applied); err == nil || attempts != 1 {
			t.Fatalf("settle while stopping = %v after %d attempts", err, attempts)
		}
		if err := admission.Settle(stopping, write, caller, value.ID, applied); err != nil {
			t.Fatalf("last write while stopping = %v", err)
		}
		if outcome := inspect(value, body); outcome.Kind != "completed" {
			t.Fatalf("result written while stopping = %#v", outcome)
		}

		// A store that cannot confirm a commit is not written again.
		attempts = 0
		unconfirmed := func(context.Context, func(*sql.Conn) error) error {
			attempts++
			return &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "storage commit could not be confirmed"}
		}
		if err := admission.Settle(ctx, unconfirmed, caller, value.ID, applied); err == nil || attempts != 1 {
			t.Fatalf("settle on a failed store = %v after %d attempts", err, attempts)
		}
	})

	t.Run("pruning", func(t *testing.T) {
		if err := write(ctx, func(db *sql.Conn) error {
			_, err := db.ExecContext(ctx, "DELETE FROM requests")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		old := now.Add(-admission.Retention - time.Hour).Unix()
		type row struct {
			request protocol.Request
			body    []byte
			outcome string
		}
		rows := map[string]*row{
			"completed":        {outcome: "unrecorded"},
			"legacy completed": {outcome: "unrecorded"},
			"unknown":          {outcome: "unrecorded"},
			"running":          {outcome: "admitted"},
			"recent":           {outcome: "completed"},
			"unstamped":        {outcome: "completed"},
			"dispatch job":     {outcome: "completed"},
		}
		for name, row := range rows {
			row.request, row.body = request()
			if name == "legacy completed" {
				row.request.ID = protocol.NewRequestID()
				body, err := json.Marshal(row.request)
				if err != nil {
					t.Fatal(err)
				}
				row.body = body
				if outcome := inspect(row.request, row.body); outcome.Kind != "unrecorded" {
					t.Fatalf("missing opaque ID = %#v", outcome)
				}
			}
			if previous := admit(row.request, row.body); previous != nil {
				t.Fatalf("first admission for %s = %#v", name, previous)
			}
			if name != "running" && name != "unknown" {
				if err := admission.Settle(ctx, write, caller, row.request.ID, applied); err != nil {
					t.Fatal(err)
				}
			}
			at := old
			switch name {
			case "recent":
				at = now.Add(-admission.Retention + time.Hour).Unix()
			case "unstamped":
				at = 0
			}
			if err := write(ctx, func(db *sql.Conn) error {
				if name == "unknown" {
					if _, err := db.ExecContext(ctx, "UPDATE requests SET status='unknown' WHERE id=?1", row.request.ID.String()); err != nil {
						return err
					}
				}
				if name == "dispatch job" {
					body, err := json.Marshal(map[string]string{"request": row.request.ID.String()})
					if err != nil {
						return err
					}
					sequence, err := store.NextCounter(ctx, db, store.CounterDispatchJobs)
					if err != nil {
						return err
					}
					if _, err := db.ExecContext(ctx, "INSERT INTO dispatch_jobs(id,package,queue,status,body,callback,reference,sequence) VALUES('job','package','queue','completed',?1,X'',X'',?2)", body, sequence); err != nil {
						return err
					}
				}
				_, err := db.ExecContext(ctx, "UPDATE requests SET at=?2 WHERE id=?1", row.request.ID.String(), at)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		for pass, want := range []int64{3, 0} {
			var removed int64
			if err := write(ctx, func(db *sql.Conn) error {
				var err error
				removed, err = admission.Prune(ctx, db, now)
				return err
			}); err != nil || removed != want {
				t.Fatalf("pass %d removed %d, %v; want %d", pass, removed, err, want)
			}
		}
		for name, row := range rows {
			outcome := inspect(row.request, row.body)
			if outcome.Kind != row.outcome {
				t.Fatalf("%s outcome = %s, want %s", name, outcome.Kind, row.outcome)
			}
		}
		// The row written without a time now has one and expires a Retention later.
		var removed int64
		if err := write(ctx, func(db *sql.Conn) error {
			var err error
			removed, err = admission.Prune(ctx, db, now.Add(admission.Retention+time.Hour))
			return err
		}); err != nil || removed != 2 {
			t.Fatalf("later pass removed %d, %v", removed, err)
		}
		if outcome := inspect(rows["unstamped"].request, rows["unstamped"].body); outcome.Kind != "unrecorded" {
			t.Fatalf("unstamped after its retention = %#v", outcome)
		}
		if outcome := inspect(rows["dispatch job"].request, rows["dispatch job"].body); outcome.Kind != "completed" {
			t.Fatalf("request of a dispatch job = %#v", outcome)
		}
		if err := storage.Close(); err != nil {
			t.Fatal(err)
		}
		reopened, err := store.Open(ctx, storage.Profile, node)
		if err != nil {
			t.Fatal(err)
		}
		storage = reopened
		pruned := rows["completed"]
		var fault *protocol.Fault
		err = storage.Node.Write(ctx, func(db *sql.Conn) error {
			_, err := admission.Admit(ctx, db, caller, pruned.request, pruned.body)
			return err
		})
		if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeOutcomeUnknown {
			t.Fatalf("pruned request admitted after reopening: %v", err)
		}
		if outcome := inspect(pruned.request, pruned.body); outcome.Kind != "unrecorded" {
			t.Fatalf("pruned row after reopening = %#v", outcome)
		}
	})
}
