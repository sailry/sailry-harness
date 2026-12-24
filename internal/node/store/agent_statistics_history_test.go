package store

import (
	"database/sql"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAgentStatisticsHistoryReads(t *testing.T) {
	t.Parallel()
	storage, _, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	write := func(callback func(*sql.Conn) error) {
		t.Helper()
		if err := storage.Node.Write(ctx, callback); err != nil {
			t.Fatal(err)
		}
	}
	appendResponse := func(db *sql.Conn, metered bool) error {
		message := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Answer"))
		if metered {
			message.Usage = &canonical.Usage{Input: ptr(uint64(100)), Output: ptr(uint64(20))}
		}
		record := canonical.NewRecord(turn, "message", &message, now)
		record.Provenance.Author = "assistant"
		_, _, err := AppendCanonical(ctx, db, session.ID, record)
		return err
	}
	const history = 64
	write(func(db *sql.Conn) error {
		for range history {
			if err := appendResponse(db, true); err != nil {
				return err
			}
		}
		return nil
	})
	var previous *AgentStatisticsHistory
	read := func(name string, usageRows, eventRows, callReads, contextReads, fullUsage, fullEvents int) protocol.ConversationStatistics {
		t.Helper()
		var current protocol.ConversationStatistics
		if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
			var next *AgentStatisticsHistory
			var err error
			current, next, err = ReadAgentStatisticsReusing(ctx, db, session.ID, previous)
			if err != nil {
				return err
			}
			baseline, cold, err := ReadAgentStatisticsReusing(ctx, db, session.ID, nil)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(current, baseline) {
				return fmt.Errorf("warm aggregate differs from a cold snapshot: got %+v, want %+v", current, baseline)
			}
			if work := cold.work; work.usageRows != fullUsage || work.eventRows != fullEvents || work.callReads != 1 || work.contextReads != 1 || work.compactionReads != 1 {
				return fmt.Errorf("unexpected baseline work: %+v", work)
			}
			want := agentStatisticsWork{usageRows: usageRows, eventRows: eventRows, callReads: callReads, contextReads: contextReads}
			if previous == nil {
				want.compactionReads = 1
			}
			if next.work != want {
				return fmt.Errorf("reused work = %+v, want %+v (cold: %+v)", next.work, want, cold.work)
			}
			previous = next
			return nil
		}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return current
	}
	read("first subscription", history, history, 1, 1, history, history)
	read("second subscription", 0, 0, 0, 0, history, history)
	write(func(db *sql.Conn) error {
		if _, _, err := renameSession(ctx, db, protocol.CommandRenameSessionPayload{Session: session.ID, ExpectedRevision: session.Revision, Title: "Renamed"}); err != nil {
			return err
		}
		// Transitioning within active statuses changes neither captured usage nor phases.
		_, err := db.ExecContext(ctx, `UPDATE agent_runs SET body=json_set(body,'$.status','stopping') WHERE turn=?1`, turn.String())
		return err
	})
	read("rename and unrelated run status", 0, 0, 0, 0, history, history)
	write(func(db *sql.Conn) error { return appendResponse(db, true) })
	if result := read("appended usage", 1, 1, 0, 1, history+1, history+1); result.Responses != history+1 {
		t.Fatalf("append was not counted: %+v", result)
	}
	write(func(db *sql.Conn) error { return appendResponse(db, false) })
	if result := read("append without observation", 0, 1, 0, 1, history+1, history+2); result.ContextTokens != nil {
		t.Fatalf("unmetered response retained stale context: %+v", result)
	}
	for i, elapsed := range []uint64{10, 20} {
		attempt := protocol.DefaultConversationObservationAttempt()
		attempt.Index, attempt.ElapsedUs = 1, &elapsed
		attempt.Outcome, attempt.Transport = protocol.ConversationObservationOutcomeSucceeded, "http"
		write(func(db *sql.Conn) error {
			message := canonical.NewMessage(canonical.Assistant)
			record := canonical.NewRecord(turn, "message", &message, now)
			record.Metadata.Execution = &canonical.Execution{Observation: &protocol.ConversationObservationRequest{ID: "request", Turn: turn, Model: "fixture", Attempts: []protocol.ConversationObservationAttempt{attempt}}}
			_, _, err := AppendCanonical(ctx, db, session.ID, record)
			return err
		})
		result := read("observation snapshot", 0, 1, i+1, 0, history+1, history+3+i)
		if result.Observations.Calls != 1 || result.Observations.ModelUs != elapsed {
			t.Fatalf("new snapshot did not replace the previous attempt: %+v", result.Observations)
		}
	}
	read("unchanged observation", 0, 0, 0, 0, history+1, history+4)
}

func TestAgentStatisticsCallTail(t *testing.T) {
	calls := make([]agentStatisticCall, 0, 20)
	for i := range 20 {
		a := protocol.DefaultConversationObservationAttempt()
		a.ElapsedUs = ptr(uint64(10 + i))
		a.ResponseUs = ptr(uint64(2))
		a.FirstTokenUs = ptr(uint64(5))
		a.Categories = []protocol.ConversationObservationCategory{{Kind: "tools", Items: ptr(uint64(1)), Tokens: ptr(uint64(i))}}
		// A new request on an old turn must replace its earlier recent entry.
		request := protocol.ConversationObservationRequest{ID: fmt.Sprint(i), Turn: protocol.TurnID{byte(i%18 + 1)}, Attempts: []protocol.ConversationObservationAttempt{a}}
		calls = append(calls, agentStatisticCall{uint64(i + 1), request})
	}
	var history agentStatisticCallHistory
	head := protocol.DefaultConversationObservationSummary()
	history.extend(&head, calls[:16])
	next, summary := history, head
	next.extend(&summary, calls[16:])
	if len(history.ids) != 16 || head.Recent[0].ID != "0" || head.ModelUs != 280 || *head.Composition[0].Items != 16 {
		t.Fatal("appending mutated a shared snapshot")
	}
	if !next.overlaps(calls[:1]) || history.overlaps(calls[16:]) || next.weight <= history.weight {
		t.Fatal("lost call dependencies")
	}
	if summary.Calls != 20 || summary.ModelUs != 390 || *summary.Latency.ElapsedUs != 19 || *summary.Latency.WaitingUs != 3 || *summary.Composition[0].Tokens != 190 || len(summary.Recent) != 16 {
		t.Fatalf("incorrect call totals: %+v", summary)
	}
	for i, req := range summary.Recent {
		if req.ID != fmt.Sprint(i+4) {
			t.Fatalf("unexpected recent call at %d: %s", i, req.ID)
		}
	}
}

func TestAgentStatisticsHistoryPricingAndBudget(t *testing.T) {
	t.Parallel()
	storage, _, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	var previous *AgentStatisticsHistory
	check := func(wantCost, wantTrigger uint64, usageRows int) {
		t.Helper()
		if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
			result, next, err := ReadAgentStatisticsReusing(ctx, db, session.ID, previous)
			if err != nil {
				return err
			}
			if result.Cost == nil || result.Cost.UsdMicros != wantCost || result.Cost.Responses != 2 || result.Budget == nil || result.Budget.TriggerTokens != wantTrigger || next.work.usageRows != usageRows {
				return fmt.Errorf("cost=%+v (want %d), budget=%+v (want %d), work=%+v (want %d usage rows)", result.Cost, wantCost, result.Budget, wantTrigger, next.work, usageRows)
			}
			if previous != nil && (next.work.eventRows != 0 || next.work.callReads != 0) {
				return fmt.Errorf("pricing or budget change recomputed observation history: %+v", next.work)
			}
			previous = next
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	write := func(callback func(*sql.Conn) error) {
		t.Helper()
		if err := storage.Node.Write(ctx, callback); err != nil {
			t.Fatal(err)
		}
	}
	write(func(db *sql.Conn) error {
		if _, err := db.ExecContext(ctx, `INSERT INTO model_catalog(provider,id,body) VALUES('openai','fixture',?1),('deepseek','fixture',?2)`, []byte(`{"cost":{"input":2,"output":8}}`), []byte(`{"cost":{"input":1,"output":2}}`)); err != nil {
			return err
		}
		configuration, err := currentProvider(ctx, db, session.Config.Provider, nil)
		if err != nil {
			return err
		}
		for _, frozen := range []bool{false, true} {
			message := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Priced answer"))
			message.Usage = &canonical.Usage{Input: ptr(uint64(100)), Output: ptr(uint64(20))}
			record := canonical.NewRecord(turn, "message", &message, now)
			record.Provenance.Author = "assistant"
			var provider *protocol.ConversationProvider
			if frozen {
				provider = configuration.Provider
				provider.BillingRateBps = ptr(uint32(5000))
				record.Metadata.Execution = &canonical.Execution{Source: &canonical.ModelSource{ID: provider.ID, Name: provider.Name, API: provider.Api, Authentication: provider.Authentication, Model: "fixture"}}
			}
			if _, _, err = AppendCanonicalWithProvider(ctx, db, session.ID, record, provider); err != nil {
				return err
			}
		}
		return nil
	})
	check(360+180, 24000, 2)
	write(func(db *sql.Conn) error {
		_, err := db.ExecContext(ctx, `UPDATE model_catalog SET body=?1 WHERE provider='openai'`, []byte(`{"cost":{"input":4,"output":16}}`))
		return err
	})
	check(720+180, 24000, 2)
	write(func(db *sql.Conn) error {
		configuration, err := currentProvider(ctx, db, session.Config.Provider, nil)
		if err != nil {
			return err
		}
		configuration.Provider.Preset = &protocol.ConversationPresetsPresetRef{ID: "deepseek", Source: protocol.ConversationPresetsSource{Kind: "builtin"}}
		configuration.Provider.Models[0].Context = 40000
		configuration.Provider.BillingRateBps = ptr(uint32(20000))
		if err = saveProviderConfiguration(ctx, db, *configuration); err != nil {
			return err
		}
		compaction := protocol.DefaultConversationCompactionSettings()
		compaction.Percent = 70
		_, _, err = saveCompaction(ctx, db, compaction)
		return err
	})
	check(140+180, 24000, 2)
	write(func(db *sql.Conn) error {
		_, _, err := FinishTurn(ctx, db, turn, protocol.ConversationStatusCompleted, nil, now)
		return err
	})
	check(140+180, 28000, 0)
}

func TestAgentStatisticsHistoryMembershipAndVisibility(t *testing.T) {
	t.Parallel()
	storage, node, parent, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	write := func(callback func(*sql.Conn) error) {
		t.Helper()
		if err := storage.Node.Write(ctx, callback); err != nil {
			t.Fatal(err)
		}
	}
	histories := map[protocol.SessionID]*AgentStatisticsHistory{}
	read := func(session protocol.SessionID) (protocol.ConversationStatistics, agentStatisticsWork) {
		t.Helper()
		var result protocol.ConversationStatistics
		var work agentStatisticsWork
		if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
			var next *AgentStatisticsHistory
			var err error
			result, next, err = ReadAgentStatisticsReusing(ctx, db, session, histories[session])
			if err != nil {
				return err
			}
			cold, err := ReadAgentStatistics(ctx, db, session)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(result, cold) {
				return fmt.Errorf("warm aggregate differs from cold snapshot: %+v, want %+v", result, cold)
			}
			histories[session], work = next, next.work
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return result, work
	}
	appendParent := func(db *sql.Conn, record canonical.Record) error {
		_, _, err := AppendCanonical(ctx, db, parent.ID, record)
		return err
	}
	write(func(db *sql.Conn) error {
		reset := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant), now)
		reset.Metadata.Execution = &canonical.Execution{ContextTokens: ptr(uint64(10))}
		return appendParent(db, reset)
	})
	if result, _ := read(parent.ID); result.ContextEstimate == nil || *result.ContextEstimate != 10 {
		t.Fatalf("initial context estimate = %+v", result)
	}
	var child *AgentInvocation
	write(func(db *sql.Conn) error {
		call, err := delegationFixtureCall(ctx, db, turn, "spawn_agent", map[string]any{"task": "Background work", "background": true}, now)
		if err != nil {
			return err
		}
		inv, _, err := DelegateAgent(ctx, db, node, turn, call, nil, true, now)
		if err != nil {
			return err
		}
		child, _, err = ClaimChild(ctx, db, inv.Run.Turn, now)
		if err == nil && child == nil {
			return fmt.Errorf("child was not claimed")
		}
		return err
	})
	if result, work := read(parent.ID); result.Observations.Children != 1 || result.Delegated.Responses != 0 || work.usageRows != 0 {
		t.Fatalf("new child membership not reflected: %+v, work %+v", result, work)
	}
	appendChild := func(db *sql.Conn) error {
		message := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Child response"))
		message.Usage = &canonical.Usage{Input: ptr(uint64(30)), Output: ptr(uint64(3))}
		response := canonical.NewRecord(child.Run.Turn, "message", &message, now)
		response.Provenance.Author = "assistant"
		_, _, err := AppendCanonical(ctx, db, child.Session.ID, response)
		return err
	}
	write(appendChild)
	if result, work := read(parent.ID); result.Responses != 0 || result.Delegated.Responses != 1 || work != (agentStatisticsWork{usageRows: 1}) {
		t.Fatalf("child update changed or re-read the parent history: %+v, work %+v", result, work)
	}
	tail := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "Context growth")), now)
	tail.Provenance.Author = "user"
	write(func(db *sql.Conn) error { return appendParent(db, tail) })
	visible, _ := read(parent.ID)
	setVisibility := func(db *sql.Conn, visible bool) error {
		change := canonical.NewRecord(turn, "operation", canonical.Operation{Kind: "visibility", Data: &canonical.Visibility{Message: tail.ID, UserVisible: visible, AgentVisible: visible}}, now)
		runtime := canonical.DefaultRuntime()
		runtime.UserVisible = false
		change.Metadata.Runtime = &runtime
		return appendParent(db, change)
	}
	write(func(db *sql.Conn) error { return setVisibility(db, false) })
	hidden, work := read(parent.ID)
	if hidden.ContextEstimate == nil || visible.ContextEstimate == nil || *hidden.ContextEstimate >= *visible.ContextEstimate || work.eventRows != 1 || work.callReads != 0 {
		t.Fatalf("visibility did not update the retained context estimate: before=%+v, after=%+v, work=%+v", visible, hidden, work)
	}
	var fork protocol.Session
	write(func(db *sql.Conn) error {
		if _, _, err := FinishTurn(ctx, db, turn, protocol.ConversationStatusCompleted, nil, now); err != nil {
			return err
		}
		var err error
		fork, _, err = forkConversation(ctx, db, protocol.CommandForkConversationPayload{Session: parent.ID, Through: turn, ExpectedRevision: parent.Revision})
		return err
	})
	if result, _ := read(fork.ID); result.Delegated.Responses != 1 || !reflect.DeepEqual(result.ContextEstimate, hidden.ContextEstimate) {
		t.Fatalf("fork missed inherited usage or visibility: %+v", result)
	}
	write(func(db *sql.Conn) error {
		if err := setVisibility(db, true); err != nil {
			return err
		}
		return appendChild(db)
	})
	if result, work := read(fork.ID); result.Delegated.Responses != 2 || !reflect.DeepEqual(result.ContextEstimate, hidden.ContextEstimate) || work != (agentStatisticsWork{usageRows: 1, eventRows: 1}) {
		t.Fatalf("fork ignored updated delegated usage or adopted source visibility: %+v, work %+v", result, work)
	}
	write(func(db *sql.Conn) error {
		revision, err := historyRevision(ctx, db, parent.ID)
		if err != nil {
			return err
		}
		_, _, err = rewindConversation(ctx, db, protocol.CommandRewindConversationPayload{Session: parent.ID, ExpectedHead: turn, ExpectedRevision: revision}, false)
		return err
	})
	if result, work := read(parent.ID); result.Turns != 0 || result.Observations.Children != 0 || result.Delegated.Responses != 0 || result.ContextEstimate != nil || work.callReads != 1 {
		t.Fatalf("rewind retained old membership: %+v, work %+v", result, work)
	}
	if result, work := read(fork.ID); result.Delegated.Responses != 2 || work != (agentStatisticsWork{}) {
		t.Fatalf("rewind invalidated a separate branch: %+v, work %+v", result, work)
	}
}

func TestAgentStatisticsAfterAppend(t *testing.T) {
	t.Parallel()
	storage, node, session, first, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		_, previous, err := ReadAgentStatisticsReusing(ctx, db, session.ID, nil)
		if err != nil {
			return err
		}
		appendResponse := func(turn protocol.TurnID) error {
			message := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Streaming response"))
			message.Usage = &canonical.Usage{Input: ptr(uint64(30)), Output: ptr(uint64(5))}
			record := canonical.NewRecord(turn, "message", &message, now)
			record.Provenance.Author = "assistant"
			_, _, err := AppendCanonical(ctx, db, session.ID, record)
			return err
		}
		check := func(name string, advance bool) error {
			old := maps.Clone(previous.turns)
			got, next, err := ReadAgentStatisticsAfterAppend(ctx, db, session.ID, previous)
			if err != nil {
				return err
			}
			want, cold, err := ReadAgentStatisticsReusing(ctx, db, session.ID, nil)
			if err != nil {
				return err
			}
			if !maps.Equal(previous.turns, old) || !maps.Equal(next.turns, cold.turns) || !reflect.DeepEqual(got, want) || next.work.advancedTurn != advance {
				return fmt.Errorf("%s: append and cold histories differ or wrong validation path, work=%+v", name, next.work)
			}
			previous = next
			return nil
		}
		if err := appendResponse(first); err != nil {
			return err
		}
		if err := check("first response", true); err != nil {
			return err
		}
		for range 3 {
			if err := appendResponse(first); err != nil {
				return err
			}
		}
		if err := check("batch", true); err != nil {
			return err
		}
		if err := check("unchanged", false); err != nil {
			return err
		}
		if _, _, err := FinishTurn(ctx, db, first, protocol.ConversationStatusCompleted, nil, now); err != nil {
			return err
		}
		second, err := delegationFixtureParent(ctx, db, node, session, now)
		if err != nil {
			return err
		}
		if err := appendResponse(second); err != nil {
			return err
		}
		if err := check("new turn", false); err != nil {
			return err
		}
		if err := appendResponse(first); err != nil {
			return err
		}
		if err := appendResponse(second); err != nil {
			return err
		}
		if err := check("mixed turns", false); err != nil {
			return err
		}
		if err := appendResponse(first); err != nil {
			return err
		}
		return check("terminal turn", false)
	}); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkReadAgentStatisticsHistory(b *testing.B) {
	benchmarkReadAgentStatisticsHistory(b, 20, 8)
}

func BenchmarkReadAgentStatisticsLongHistory(b *testing.B) {
	benchmarkReadAgentStatisticsHistory(b, 100, 2)
}

func benchmarkReadAgentStatisticsHistory(b *testing.B, turns, responses int) {
	storage, node, session, turn, now := agentHistoryFixture(b, protocol.WorkModeCode)
	ctx := b.Context()
	text := strings.Repeat("a", 8<<10)
	var prefix *AgentStatisticsHistory
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		for i := range turns {
			for j := range responses {
				if i == turns-1 && j == responses-1 {
					var err error
					_, prefix, err = ReadAgentStatisticsReusing(ctx, db, session.ID, nil)
					if err != nil {
						return err
					}
				}
				message := canonical.NewMessage(canonical.Assistant, canonical.Text(0, text))
				message.Usage = &canonical.Usage{Input: ptr(uint64(100)), Output: ptr(uint64(20))}
				record := canonical.NewRecord(turn, "message", &message, now)
				record.Provenance.Author = "assistant"
				attempt := protocol.DefaultConversationObservationAttempt()
				attempt.Index, attempt.ElapsedUs = 1, ptr(uint64(10))
				attempt.Outcome, attempt.Transport = protocol.ConversationObservationOutcomeSucceeded, "http"
				record.Metadata.Execution = &canonical.Execution{Observation: &protocol.ConversationObservationRequest{
					ID: fmt.Sprintf("%d/%d", i, j), Turn: turn, Model: "fixture", Attempts: []protocol.ConversationObservationAttempt{attempt},
				}}
				if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
					return err
				}
			}
			if i+1 < turns {
				if _, _, err := FinishTurn(ctx, db, turn, protocol.ConversationStatusCompleted, nil, now); err != nil {
					return err
				}
				var err error
				if turn, err = delegationFixtureParent(ctx, db, node, session, now); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	var committed *AgentStatisticsHistory
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		_, committed, err = ReadAgentStatisticsReusing(ctx, db, session.ID, nil)
		return err
	}); err != nil {
		b.Fatal(err)
	}
	for _, test := range []struct {
		name       string
		prior      *AgentStatisticsHistory
		appendOnly bool
	}{
		{"full_aggregation", nil, false},
		{"reuse_unchanged", committed, false},
		{"append_response", prefix, false},
		{"append_live", prefix, true},
	} {
		b.Run(test.name, func(b *testing.B) {
			b.ReportAllocs()
			var next *AgentStatisticsHistory
			ctx := b.Context()
			read := ReadAgentStatisticsReusing
			if test.appendOnly {
				read = ReadAgentStatisticsAfterAppend
			}
			for b.Loop() {
				if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
					var err error
					_, next, err = read(ctx, db, session.ID, test.prior)
					return err
				}); err != nil {
					b.Fatal(err)
				}
			}
			if next.work.advancedTurn != test.appendOnly || !reflect.DeepEqual(next.turns, committed.turns) || !reflect.DeepEqual(next.result, committed.result) || next.result.Responses != uint64(turns*responses) {
				b.Fatal("statistics fixture lost a recorded response or changed the aggregate")
			}
			b.ReportMetric(float64(next.work.usageRows), "usage-rows/op")
			b.ReportMetric(float64(next.work.eventRows), "event-rows/op")
			b.ReportMetric(float64(next.work.callReads), "call-queries/op")
		})
	}
}

func TestAgentStatisticsSharedCapturesKeepTurnFacts(t *testing.T) {
	t.Parallel()
	storage, node, session, first, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		message := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Answer"))
		record := canonical.NewRecord(first, "message", &message, now)
		record.Provenance.Author = "assistant"
		if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
			return err
		}
		if _, _, err := FinishTurn(ctx, db, first, protocol.ConversationStatusCompleted, nil, now); err != nil {
			return err
		}
		second, err := delegationFixtureParent(ctx, db, node, session, now)
		if err != nil {
			return err
		}
		before, rounds, err := readAgentStatisticsTurns(ctx, db, session.ID)
		if err != nil {
			return err
		}
		a, b := before[first.String()], before[second.String()]
		if len(before) != 2 || rounds != 1 || a.sequence == 0 || b.sequence != 0 || a.position >= b.position || !a.terminal || b.terminal || a.capture != b.capture {
			return fmt.Errorf("different turn facts did not survive shared settings: %+v", before)
		}
		for _, tc := range []struct {
			statement string
			changed   bool
		}{
			{`UPDATE agent_runs SET provider=json_set(provider,'$.name','Renamed') WHERE turn=?1`, false},
			{`UPDATE agent_runs SET provider=json_set(provider,'$.models[0].context',64000) WHERE turn=?1`, true},
			{`UPDATE agent_runs SET provider=json_set(provider,'$.models[0].context',32000) WHERE turn=?1`, false},
			{`UPDATE agent_runs SET provider=json_set(provider,'$.billing_rate_bps',3500) WHERE turn=?1`, true},
			{`UPDATE agent_runs SET provider=json_remove(provider,'$.billing_rate_bps') WHERE turn=?1`, false},
			{`UPDATE turns SET config_override='{"model":"different"}' WHERE id=?1`, true},
		} {
			if _, err := db.ExecContext(ctx, tc.statement, second.String()); err != nil {
				return err
			}
			got, n, err := readAgentStatisticsTurns(ctx, db, session.ID)
			if err != nil {
				return err
			}
			next := got[second.String()]
			if (next.capture != b.capture) != tc.changed {
				return fmt.Errorf("wrong capture invalidation after %s", tc.statement)
			}
			next.capture = b.capture
			if n != rounds || got[first.String()] != a || next != b {
				return fmt.Errorf("turn facts changed after %s", tc.statement)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentStatisticsMixedUsageIndex(t *testing.T) {
	t.Parallel()
	storage, _, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		for i := range 4 {
			message := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Answer"))
			message.Usage = &canonical.Usage{Input: ptr(uint64(100 + i)), Output: ptr(uint64(20 + i)), Reasoning: ptr(uint64(i)), CacheRead: ptr(uint64(2))}
			record := canonical.NewRecord(turn, "message", &message, now)
			record.Provenance.Author = "assistant"
			record.Metadata.Execution = &canonical.Execution{Timing: &canonical.Timing{ElapsedUs: ptr(uint64(800 + i)), FirstTokenUs: ptr(uint64(30 + i))}}
			if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
				return err
			}
		}
		indexed, err := ReadAgentStatistics(ctx, db, session.ID)
		if err != nil {
			return err
		}
		if indexed.Responses != 4 || indexed.Observations.Reasoning == nil || *indexed.Observations.Reasoning != 6 {
			return fmt.Errorf("missing indexed responses or reasoning")
		}
		for _, leave := range []int{2, 0} {
			if _, err := db.ExecContext(ctx, "DELETE FROM agent_usage_records WHERE sequence IN (SELECT sequence FROM agent_usage_records WHERE turn=?1 ORDER BY sequence LIMIT 2)", turn.String()); err != nil {
				return err
			}
			var n int
			if err := db.QueryRowContext(ctx, "SELECT count(*) FROM agent_usage_records WHERE turn=?1", turn.String()).Scan(&n); err != nil {
				return err
			}
			if n != leave {
				return fmt.Errorf("expected %d indexed usage rows, got %d", leave, n)
			}
			got, err := ReadAgentStatistics(ctx, db, session.ID)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(got, indexed) {
				return fmt.Errorf("statistics changed with %d indexed rows", leave)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStatisticsSameLengthCatalogs(t *testing.T) {
	t.Parallel()
	storage, _, session, first, _ := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var turns []protocol.TurnID
		for _, limit := range []int{32000, 64000, 32000, 64000} {
			turn := protocol.NewTurnID()
			provider := []byte(fmt.Sprintf("{\"id\":\"same\",\"models\":[{\"id\":\"fixture\",\"context\":%d}]}", limit))
			if err := insertStatisticFixtureTurn(ctx, db, first, turn, session.ID, "task", provider); err != nil {
				return err
			}
			turns = append(turns, turn)
		}
		facts, _, err := readAgentStatisticsTurns(ctx, db, session.ID)
		if err != nil {
			return err
		}
		if len(facts) != len(turns)+1 {
			return fmt.Errorf("got %d turn facts", len(facts))
		}
		for i, id := range turns {
			for j, other := range turns {
				if (facts[id.String()].capture == facts[other.String()].capture) != (i%2 == j%2) {
					return fmt.Errorf("capture mismatch for turns %d and %d", i, j)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Repeated catalogs exceed the database sort buffer if included in the key.
// Measure file writes as well as CPU when profiling this benchmark.
func BenchmarkStatisticsRepeatedCatalog(b *testing.B) {
	storage, _, session, first, _ := agentHistoryFixture(b, protocol.WorkModeCode)
	ctx := b.Context()
	const count = 120
	provider := []byte(fmt.Sprintf("{\"id\":\"same\",\"models\":[],\"name\":\"%s\"}", strings.Repeat("x", 55000)))
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		for range count {
			if err := insertStatisticFixtureTurn(ctx, db, first, protocol.NewTurnID(), session.ID, "task", provider); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
			turns, _, err := readAgentStatisticsTurns(ctx, db, session.ID)
			if err == nil && len(turns) != count+1 {
				return fmt.Errorf("got %d turns", len(turns))
			}
			return err
		}); err != nil {
			b.Fatal(err)
		}
	}
}
