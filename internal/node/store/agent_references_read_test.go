package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAgentReferenceOverviewAndEntryLookup(t *testing.T) {
	t.Parallel()
	storage, node, sourceSession, sourceTurn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	source := AgentHistorySource{Caller: node, Session: sourceSession.ID, Turn: sourceTurn}
	var session protocol.Session
	var turns []protocol.TurnID
	var firstInput, finalReply, hiddenReply protocol.ConversationEntry
	var other protocol.User
	const initialText = "Keep the original migration plan. "
	const answer = "The new constraints are documented."
	const failure = "Provider rejected the final request. "
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		output, _, err := createSession(ctx, db, node, "", protocol.CommandCreateSessionPayload{Config: &sourceSession.Config})
		if err != nil {
			return err
		}
		session = output.Data.(protocol.Session)
		other, err = CreateUser(ctx, db, "Other historian")
		if err != nil {
			return err
		}
		for i := range 10 {
			at := now.Add(time.Duration(i+1) * time.Second)
			turn, err := delegationFixtureParent(ctx, db, node, session, at)
			if err != nil {
				return err
			}
			turns = append(turns, turn)
			input := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, fmt.Sprintf("Question %d", i))), at)
			input.Provenance.Author = "user"
			if i == 0 {
				input.Data = canonical.NewMessage(canonical.User, canonical.Text(0, "SYNTHETIC_REFERENCE"), canonical.Text(1, initialText+strings.Repeat("界", 300*1024)))
				input.Metadata.Input = &canonical.Input{Turn: &turn, Source: ptr(canonical.InputUser), TextPart: ptr(uint64(1)), CapabilityPart: ptr(uint64(0))}
			}
			entry, _, err := AppendCanonical(ctx, db, session.ID, input)
			if err != nil {
				return err
			}
			if i == 0 {
				firstInput = entry
			}
			status := protocol.ConversationStatusCompleted
			var failureValue *protocol.Fault
			switch i {
			case 8:
				payload, err := encode(map[string]any{"nested": map[string]string{"text": "TOOL_PAYLOAD_" + strings.Repeat("x", 32*1024)}})
				if err != nil {
					return err
				}
				if _, err = appendActivityFixtureToolResult(ctx, db, session.ID, turn, payload, at); err != nil {
					return err
				}
				finalReply, err = appendActivityFixtureText(ctx, db, session.ID, turn, answer, at)
				if err != nil {
					return err
				}
				hiddenReply, err = appendActivityFixtureText(ctx, db, session.ID, turn, "HIDDEN_ASSISTANT_TEXT", at)
				if err != nil {
					return err
				}
				if err = hideActivityFixtureEntry(ctx, db, session.ID, turn, hiddenReply.ID, at); err != nil {
					return err
				}
				call := canonical.ToolRequest{ID: "intermediate-lookup", Name: "fixture_tool", Arguments: json.RawMessage(`{"text":"TOOL_ARGUMENT"}`)}
				preamble := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Text(0, "INTERMEDIATE_PREAMBLE"), canonical.Block{Index: 1, Kind: "tool_request", Data: &call}), at)
				preamble.Provenance.Author = "assistant"
				if _, _, err = AppendCanonical(ctx, db, session.ID, preamble); err != nil {
					return err
				}
			case 9:
				status = protocol.ConversationStatusFailed
				failureValue = &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: failure + strings.Repeat("x", 600)}
			default:
				if _, err = appendActivityFixtureText(ctx, db, session.ID, turn, fmt.Sprintf("Final reply %d", i), at); err != nil {
					return err
				}
			}
			_, _, err = FinishTurn(ctx, db, turn, status, failureValue, at)
			if err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	read := func(arguments string) json.RawMessage {
		t.Helper()
		body, err := queryAgentHistoryFixture(ctx, storage, node, source, arguments)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	detail := func(output json.RawMessage, sequence uint64, id string) {
		t.Helper()
		var result struct {
			Entry struct {
				ID       string `json:"id"`
				Sequence uint64 `json:"sequence"`
			} `json:"entry"`
		}
		if err := json.Unmarshal(output, &result); err != nil || result.Entry.ID != id || result.Entry.Sequence != sequence {
			t.Fatalf("entry lookup = %s, error = %v", output, err)
		}
	}
	body := read(fmt.Sprintf(`{"session":%q,"mode":"overview","limit":2}`, session.ID.String()))
	if len(body) > 16*1024 {
		t.Fatalf("overview exceeded the page bound: %d bytes", len(body))
	}
	for _, marker := range []string{"SYNTHETIC_REFERENCE", "TOOL_PAYLOAD_", "TOOL_ARGUMENT", "HIDDEN_ASSISTANT_TEXT", "INTERMEDIATE_PREAMBLE"} {
		if strings.Contains(string(body), marker) {
			t.Errorf("overview exposed %q", marker)
		}
	}
	var head referenceOverview
	if err := json.Unmarshal(body, &head); err != nil {
		t.Fatal(err)
	}
	if head.Session != session.ID || head.Revision == 0 || head.NextBefore == nil || *head.NextBefore != turns[8] || len(head.Turns) != 2 {
		t.Fatalf("wrong overview page: %+v", head)
	}
	intent := head.InitialIntent
	if intent == nil || intent.Turn != turns[0] || !strings.HasPrefix(intent.Text, initialText) || !utf8.ValidString(intent.Text) || !intent.Truncated || len(intent.Text) > 320 || intent.EntrySequence == nil || *intent.EntrySequence != firstInput.Sequence {
		t.Fatalf("missing or unbounded early intent: %+v", intent)
	}
	failed, complete := head.Turns[0], head.Turns[1]
	if failed.Turn != turns[9] || failed.Status != protocol.ConversationStatusFailed || failed.Reply != nil || failed.Error == nil || failed.Error.Code != protocol.ErrorCodeUnavailable || !strings.HasPrefix(failed.Error.Message, failure) || !failed.Error.Truncated {
		t.Fatalf("overview lost the run failure: %+v", failed)
	}
	if complete.Turn != turns[8] || complete.Reply == nil || complete.Reply.Text != answer || complete.Reply.EntrySequence == nil || *complete.Reply.EntrySequence != finalReply.Sequence {
		t.Fatalf("overview lost the final public reply: %+v", complete.Reply)
	}
	lookup := func(turn protocol.TurnID, sequence uint64) string {
		return fmt.Sprintf(`{"session":%q,"turn":%q,"revision":%d,"entry_sequence":%d}`, session.ID.String(), turn.String(), head.Revision, sequence)
	}
	detail(read(lookup(intent.Turn, *intent.EntrySequence)), firstInput.Sequence, firstInput.ID)
	detail(read(lookup(complete.Turn, *complete.Reply.EntrySequence)), finalReply.Sequence, finalReply.ID)
	if faultBody := read(fmt.Sprintf(`{"session":%q,"turn":%q,"revision":%d}`, session.ID.String(), failed.Turn.String(), head.Revision)); !strings.Contains(string(faultBody), failure+strings.Repeat("x", 600)) {
		t.Fatalf("run detail lost error evidence: %s", faultBody)
	}
	check := func(readCtx context.Context, caller AgentHistorySource, arguments string, want protocol.ErrorCode) {
		t.Helper()
		_, err := queryAgentHistoryFixture(readCtx, storage, node, caller, arguments)
		var failure *protocol.Fault
		if !errors.As(err, &failure) || failure.Code != want {
			t.Fatalf("history arguments %s returned %v, want %v", arguments, err, want)
		}
	}
	check(ctx, source, lookup(complete.Turn, hiddenReply.Sequence), protocol.ErrorCodeNotFound)
	check(ctx, source, lookup(complete.Turn, firstInput.Sequence), protocol.ErrorCodeNotFound)
	check(ctx, source, fmt.Sprintf(`{"session":%q,"mode":"overview","before":%q}`, session.ID.String(), head.NextBefore.String()), protocol.ErrorCodeInvalidRequest)
	check(ctx, source, fmt.Sprintf(`{"session":%q,"mode":"overview","before":%q,"revision":%d}`, session.ID.String(), sourceTurn.String(), head.Revision), protocol.ErrorCodeWrongTarget)

	next := fmt.Sprintf(`{"session":%q,"mode":"overview","before":%q,"revision":%d,"limit":100}`, session.ID.String(), head.NextBefore.String(), head.Revision)
	var older referenceOverview
	if err := json.Unmarshal(read(next), &older); err != nil {
		t.Fatal(err)
	}
	if older.NextBefore != nil || older.InitialIntent != nil || len(older.Turns) != 8 {
		t.Fatalf("wrong overview continuation: %+v", older)
	}
	for i, turn := range older.Turns {
		want := 7 - i
		if turn.Turn != turns[want] || turn.Reply == nil || turn.Reply.Text != fmt.Sprintf("Final reply %d", want) {
			t.Errorf("older turn %d = %+v", want, turn)
		}
	}
	for _, args := range []string{
		fmt.Sprintf(`{"session":%q,"mode":"overview"}`, session.ID.String()),
		fmt.Sprintf(`{"session":%q,"mode":"usage","turn":%q}`, session.ID.String(), complete.Turn.String()),
	} {
		wrong := source
		wrong.Caller[0] ^= 1
		check(ctx, wrong, args, protocol.ErrorCodePermissionDenied)
		check(WithUser(ctx, other), source, args, protocol.ErrorCodePermissionDenied)
	}
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		_, _, err := rewindConversation(ctx, db, protocol.CommandRewindConversationPayload{
			Session: session.ID, Through: &turns[7], ExpectedHead: turns[9], ExpectedRevision: head.Revision,
		}, false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	check(ctx, source, next, protocol.ErrorCodeRevisionConflict)
	check(ctx, source, lookup(complete.Turn, finalReply.Sequence), protocol.ErrorCodeRevisionConflict)
	check(ctx, source, fmt.Sprintf(`{"session":%q,"mode":"usage","turn":%q,"revision":%d}`, session.ID.String(), complete.Turn.String(), head.Revision), protocol.ErrorCodeRevisionConflict)
	check(ctx, source, fmt.Sprintf(`{"session":%q,"mode":"usage","turn":%q}`, session.ID.String(), complete.Turn.String()), protocol.ErrorCodeWrongTarget)
}

func TestAgentReferenceTurnUsageWithoutRevision(t *testing.T) {
	t.Parallel()
	storage, node, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	var sourceTurn protocol.TurnID
	var entries []protocol.ConversationEntry
	var requestIDs []string
	var expectedBoundary *protocol.ConversationResponsesBoundary
	tokens := []canonical.Usage{
		{Input: ptr(uint64(40)), Output: ptr(uint64(8)), CacheRead: ptr(uint64(6)), CacheWrite: ptr(uint64(9)), Reasoning: ptr(uint64(2)), Total: ptr(uint64(48))},
		{Input: ptr(uint64(12)), Output: ptr(uint64(2)), CacheRead: ptr(uint64(0))},
		{Input: ptr(uint64(10)), Output: ptr(uint64(5)), CacheRead: ptr(uint64(1)), CacheWrite: ptr(uint64(3)), Total: ptr(uint64(15))},
		{Input: ptr(uint64(500)), Total: ptr(uint64(500))},
		{},
	}
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		input := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "Measure this turn")), now)
		input.Provenance.Author = "user"
		if _, _, err := AppendCanonical(ctx, db, session.ID, input); err != nil {
			return err
		}
		for i, usage := range tokens {
			message := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Unrelated to usage projection"))
			message.Model = ptr("fixture-model")
			message.Usage = &usage
			record := canonical.NewRecord(turn, "message", &message, now.Add(time.Duration(i+1)*time.Second))
			record.Provenance.Author = "assistant"
			if i < 2 {
				id := protocol.NewRequestID().String()
				requestIDs = append(requestIDs, id)
				request := protocol.DefaultConversationObservationRequest()
				request.ID, request.Turn, request.Model, request.TimestampMs = id, turn, *message.Model, record.Created.UnixMilli()
				attempt := protocol.DefaultConversationObservationAttempt()
				attempt.Index, attempt.Transport, attempt.Outcome = 1, "http", protocol.ConversationObservationOutcomeSucceeded
				if i == 0 {
					attempt.Categories = []protocol.ConversationObservationCategory{
						{Kind: "system", Characters: ptr(uint64(77)), Tokens: ptr(uint64(20)), Method: ptr("private fixture method")},
						{Kind: "skills", Characters: ptr(uint64(11)), Tokens: ptr(uint64(3))},
						{Kind: "results", Characters: ptr(uint64(0))},
						{Kind: "injected", Tokens: ptr(uint64(7))},
					}
				}
				if i == 1 {
					expectedBoundary = &protocol.ConversationResponsesBoundary{
						PreviousRequestID: requestIDs[0], PreviousAttempt: 1, PreviousCachedInput: tokens[0].CacheRead, PreviousInputTokens: tokens[0].Input,
						CacheKeyState: "equal", InputItemBytes: &protocol.ConversationResponsesFieldBytes{Previous: 95, Current: 192}, SharedInputBytes: ptr(uint64(95)),
						InstructionsEqual: true, ToolsEqual: true, CacheOptionsEqual: true, OtherFieldsEqual: true,
						SharedInputItems: 2, PreviousInputItems: 2, InputItems: 4,
					}
					attempt.ResponsesBoundary = expectedBoundary
				}
				request.Attempts = []protocol.ConversationObservationAttempt{attempt}
				record.Metadata.Execution = &canonical.Execution{Observation: &request}
			}
			switch i {
			case 1:
				record.Metadata.Execution.CacheProbe = true
				runtime := canonical.DefaultRuntime()
				runtime.UserVisible, runtime.AgentVisible = false, false
				record.Metadata.Runtime = &runtime
			case 2:
				record.Kind = "compaction"
				record.Data = &canonical.Compaction{Boundary: input.ID, Summary: message, Start: now, End: now}
				record.Provenance.Author = "system"
			}
			entry, _, err := AppendCanonical(ctx, db, session.ID, record)
			if err != nil {
				return err
			}
			entries = append(entries, entry)
			if i == 1 {
				for _, measured := range []bool{false, true} {
					observation, err := readAgentContextObservation(ctx, db, session.ID, measured)
					if err != nil {
						return err
					}
					if observation == nil || observation.sequence != entries[0].Sequence {
						return fmt.Errorf("cache probe replaced context baseline (measured=%t)", measured)
					}
				}
			}
		}
		if _, _, err := FinishTurn(ctx, db, turn, protocol.ConversationStatusCompleted, nil, now.Add(time.Minute)); err != nil {
			return err
		}
		var err error
		sourceTurn, err = delegationFixtureParent(ctx, db, node, session, now.Add(time.Minute))
		if err != nil {
			return err
		}
		message := canonical.NewMessage(canonical.Assistant)
		message.Usage = &canonical.Usage{Input: ptr(uint64(1100)), Output: ptr(uint64(99))}
		other := canonical.NewRecord(sourceTurn, "message", &message, now.Add(time.Minute))
		other.Provenance.Author = "assistant"
		_, _, err = AppendCanonical(ctx, db, session.ID, other)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	source := AgentHistorySource{Caller: node, Session: session.ID, Turn: sourceTurn}
	read := func(arguments string) referenceUsage {
		t.Helper()
		body, err := queryAgentHistoryFixture(ctx, storage, node, source, arguments)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(body), "Unrelated to usage projection") || strings.Contains(string(body), "private fixture method") {
			t.Fatalf("usage included message or diagnostic text: %s", body)
		}
		var result referenceUsage
		if err := json.Unmarshal(body, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	got := read(fmt.Sprintf(`{"session":%q,"mode":"usage","turn":%q,"limit":2}`, session.ID.String(), turn.String()))
	want := referenceUsageTokens{Input: ptr(uint64(562)), Output: ptr(uint64(15)), CachedInput: ptr(uint64(7)), CacheWrite: ptr(uint64(12)), Reasoning: ptr(uint64(2)), ReportedTotal: ptr(uint64(563))}
	if got.Session != session.ID || got.Turn != turn || got.Status != protocol.ConversationStatusCompleted || got.Revision == 0 || got.ReportedResponses != 4 || got.MeasuredResponses != 3 || !reflect.DeepEqual(got.Usage, want) {
		t.Fatalf("turn usage returned %+v, want totals %+v", got, want)
	}
	if len(got.Requests) != 2 || got.NextBefore == nil || *got.NextBefore != entries[2].Sequence {
		t.Fatalf("usage head did not return two recent requests and a cursor: %+v", got)
	}
	older := read(fmt.Sprintf(`{"session":%q,"mode":"usage","turn":%q,"before_entry":%d,"revision":%d}`, session.ID.String(), turn.String(), *got.NextBefore, got.Revision))
	if len(older.Requests) != 2 || older.NextBefore != nil || older.ReportedResponses != got.ReportedResponses || !reflect.DeepEqual(older.Usage, got.Usage) {
		t.Fatalf("usage continuation lost requests or changed the turn totals: %+v", older)
	}
	for i, row := range append(got.Requests, older.Requests...) {
		index := 3 - i
		usage := tokens[index]
		want := referenceUsageTokens{Input: usage.Input, Output: usage.Output, CachedInput: usage.CacheRead, CacheWrite: usage.CacheWrite, Reasoning: usage.Reasoning, ReportedTotal: usage.Total}
		if row.EntrySequence != entries[index].Sequence || row.EntryPublic != (index != 1) || row.TimestampMs != now.Add(time.Duration(index+1)*time.Second).UnixMilli() || row.Model != "fixture-model" || !reflect.DeepEqual(row.Usage, want) {
			t.Errorf("request %d returned %+v, want sequence %d and usage %+v", index, row, entries[index].Sequence, want)
		}
		if row.CacheProbe != (index == 1) {
			t.Errorf("request %d cache probe = %t", index, row.CacheProbe)
		}
		var characters map[protocol.ConversationObservationCategoryKind]uint64
		if index == 0 {
			characters = map[protocol.ConversationObservationCategoryKind]uint64{"system": 77, "skills": 11, "results": 0}
		}
		if !reflect.DeepEqual(row.InputCharacters, characters) {
			t.Errorf("request %d input characters = %v, want %v", index, row.InputCharacters, characters)
		}
		if index == 1 {
			if row.InputRelation != "appended" || row.InputDelta == nil || *row.InputDelta != -28 || row.CachedInputDelta == nil || *row.CachedInputDelta != -6 {
				t.Errorf("usage continuation lost the measured comparison: %+v", row)
			}
		} else if row.InputRelation != "" || row.InputDelta != nil || row.CachedInputDelta != nil {
			t.Errorf("request %d invented a comparison from other usage rows", index)
		}
		if index < 2 {
			if row.RequestID != requestIDs[index] || row.Attempt != 1 || index == 0 && row.ResponsesBoundary != nil || index == 1 && !reflect.DeepEqual(row.ResponsesBoundary, expectedBoundary) {
				t.Errorf("request %d lost its measured adjacency: %+v", index, row)
			}
		} else if row.RequestID != "" || row.Attempt != 0 || row.ResponsesBoundary != nil {
			t.Errorf("request %d invented observation fields: %+v", index, row)
		}
	}
	_, err := queryAgentHistoryFixture(ctx, storage, node, source, fmt.Sprintf(`{"session":%q,"mode":"usage","turn":%q,"before_entry":%d}`, session.ID.String(), turn.String(), *got.NextBefore))
	var invalidQuery *protocol.Fault
	if !errors.As(err, &invalidQuery) || invalidQuery.Code != protocol.ErrorCodeInvalidRequest {
		t.Fatalf("usage cursor without revision returned %v", err)
	}
}

func TestAgentReferenceTurnUsageResponsesRestart(t *testing.T) {
	t.Parallel()
	storage, node, session, previous, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	var turn protocol.TurnID
	first, next := protocol.NewRequestID().String(), protocol.NewRequestID().String()
	boundaries := []protocol.ConversationResponsesBoundary{
		{AfterRestart: true, PreviousTurn: previous, PreviousRequestID: protocol.NewRequestID().String(), PreviousAttempt: 2,
			PreviousInputTokens: ptr(uint64(40)), PreviousCachedInput: ptr(uint64(0)), SharedInputItems: 2, PreviousInputItems: 2, InputItems: 3,
			Transport: &protocol.ConversationResponsesTransport{RouteEqual: true, AffinityEqual: true, PreviousStatus: 200}},
		{PreviousRequestID: first, PreviousAttempt: 1, SharedInputItems: 3, PreviousInputItems: 3, InputItems: 4},
		{PreviousRequestID: next, PreviousAttempt: 1, SharedInputItems: 4, PreviousInputItems: 4, InputItems: 4},
	}
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		if _, _, err := FinishTurn(ctx, db, previous, protocol.ConversationStatusCompleted, nil, now); err != nil {
			return err
		}
		var err error
		turn, err = delegationFixtureParent(ctx, db, node, session, now.Add(time.Second))
		if err != nil {
			return err
		}
		for i, id := range []string{first, next, next} {
			message := canonical.NewMessage(canonical.Assistant)
			message.Usage = &canonical.Usage{Input: ptr(uint64(50)), CacheRead: ptr(uint64(8))}
			record := canonical.NewRecord(turn, "message", &message, now.Add(time.Duration(i+2)*time.Second))
			record.Provenance.Author = "assistant"
			request := protocol.DefaultConversationObservationRequest()
			request.ID, request.Turn, request.Model, request.TimestampMs = id, turn, "fixture", record.Created.UnixMilli()
			attempt := protocol.DefaultConversationObservationAttempt()
			attempt.Index, attempt.Transport, attempt.Outcome = 1, "http", protocol.ConversationObservationOutcomeSucceeded
			switch i {
			case 1:
				attempt.Outcome = protocol.ConversationObservationOutcomeFailed
			case 2:
				attempt.Index = 2
			}
			attempt.ResponsesBoundary = &boundaries[i]
			request.Attempts = []protocol.ConversationObservationAttempt{attempt}
			record.Metadata.Execution = &canonical.Execution{Observation: &request}
			if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	source := AgentHistorySource{Caller: node, Session: session.ID, Turn: turn}
	body, err := queryAgentHistoryFixture(ctx, storage, node, source, fmt.Sprintf(`{"session":%q,"mode":"usage","turn":%q}`, session.ID.String(), turn.String()))
	if err != nil {
		t.Fatal(err)
	}
	var result referenceUsage
	if err := json.Unmarshal(body, &result); err != nil || len(result.Requests) != len(boundaries) {
		t.Fatalf("usage = %s, error = %v", body, err)
	}
	for i, row := range result.Requests {
		if !reflect.DeepEqual(row.ResponsesBoundary, &boundaries[len(boundaries)-1-i]) {
			t.Fatalf("request %d boundary = %+v", i, row.ResponsesBoundary)
		}
	}
	if retry := result.Requests[0]; retry.RequestID != next || retry.Attempt != 2 {
		t.Fatalf("lost retry identity: %+v", retry)
	}
	// Same-turn and retry boundaries must omit both keys, not emit zero values.
	if strings.Count(string(body), `"after_restart"`) != 1 || strings.Count(string(body), `"previous_turn"`) != 1 {
		t.Fatalf("expected restart evidence only on the first request: %s", body)
	}
}

func queryAgentHistoryFixture(ctx context.Context, storage *Store, node protocol.NodeID, source AgentHistorySource, arguments string) (json.RawMessage, error) {
	var body json.RawMessage
	err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		body, err = ReadAgentReference(ctx, db, node, source, "read_session", json.RawMessage(arguments))
		return err
	})
	return body, err
}

func TestReadSessionFiltersToolsByDefaultAndSupportsIncludeTools(t *testing.T) {
	t.Parallel()
	storage, node, sourceSession, sourceTurn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	source := AgentHistorySource{Caller: node, Session: sourceSession.ID, Turn: sourceTurn}
	var session protocol.Session
	var turn protocol.TurnID
	var toolResultEntry protocol.ConversationEntry
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		output, _, err := createSession(ctx, db, node, "", protocol.CommandCreateSessionPayload{Config: &sourceSession.Config})
		if err != nil {
			return err
		}
		session = output.Data.(protocol.Session)
		turn, err = delegationFixtureParent(ctx, db, node, session, now)
		if err != nil {
			return err
		}
		user := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "Check the files")), now)
		user.Provenance.Author = "user"
		if _, _, err = AppendCanonical(ctx, db, session.ID, user); err != nil {
			return err
		}
		// Thinking + tool_call only entry (should be skipped when include_tools is false).
		call := canonical.ToolRequest{ID: "call-1", Name: "fixture_tool", Arguments: json.RawMessage(`{"path":"SECRET_TOOL_ARG"}`)}
		toolOnly := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant,
			canonical.Block{Index: 0, Kind: "thinking", Data: &canonical.Thinking{Text: "PRIVATE_THOUGHT"}},
			canonical.Block{Index: 1, Kind: "tool_request", Data: &call},
		), now.Add(time.Second))
		toolOnly.Provenance.Author = "assistant"
		if _, _, err = AppendCanonical(ctx, db, session.ID, toolOnly); err != nil {
			return err
		}
		payload, err := encode(map[string]any{"output": "RAW_TOOL_OUTPUT_NOISE"})
		if err != nil {
			return err
		}
		toolResultEntry, err = appendActivityFixtureToolResult(ctx, db, session.ID, turn, payload, now.Add(2*time.Second))
		if err != nil {
			return err
		}
		final := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant,
			canonical.Block{Index: 0, Kind: "thinking", Data: &canonical.Thinking{Text: "FINAL_THOUGHT"}},
			canonical.Text(1, "Clean final answer"),
		), now.Add(3*time.Second))
		final.Provenance.Author = "assistant"
		if _, _, err = AppendCanonical(ctx, db, session.ID, final); err != nil {
			return err
		}
		_, _, err = FinishTurn(ctx, db, turn, protocol.ConversationStatusCompleted, nil, now.Add(4*time.Second))
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Default detail read omits tool_call, tool_result, thinking, and empty entries.
	body, err := queryAgentHistoryFixture(ctx, storage, node, source, fmt.Sprintf(`{"session":%q}`, session.ID.String()))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, "Check the files") || !strings.Contains(text, "Clean final answer") {
		t.Fatalf("default detail read lost conversation text: %s", text)
	}
	for _, forbidden := range []string{"SECRET_TOOL_ARG", "RAW_TOOL_OUTPUT_NOISE", "PRIVATE_THOUGHT", "FINAL_THOUGHT", `"tool_call"`, `"tool_result"`, `"thinking"`} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("default detail read leaked %s: %s", forbidden, text)
		}
	}
	var filtered struct {
		Page struct {
			Revision uint64           `json:"revision"`
			Entries  []map[string]any `json:"entries"`
		} `json:"page"`
	}
	if err := json.Unmarshal(body, &filtered); err != nil {
		t.Fatal(err)
	}
	if len(filtered.Page.Entries) != 2 {
		t.Fatalf("default detail read returned %d entries, want 2 (user + final assistant): %s", len(filtered.Page.Entries), text)
	}

	// Explicit include_tools: true includes raw tool calls, results, and thinking.
	withTools, err := queryAgentHistoryFixture(ctx, storage, node, source, fmt.Sprintf(`{"session":%q,"include_tools":true}`, session.ID.String()))
	if err != nil {
		t.Fatal(err)
	}
	withToolsText := string(withTools)
	for _, expected := range []string{"SECRET_TOOL_ARG", "RAW_TOOL_OUTPUT_NOISE", "PRIVATE_THOUGHT", "Clean final answer"} {
		if !strings.Contains(withToolsText, expected) {
			t.Fatalf("include_tools:true read missed %s: %s", expected, withToolsText)
		}
	}

	// Explicit entry_sequence lookup still returns full tool entry details by default.
	exact, err := queryAgentHistoryFixture(ctx, storage, node, source, fmt.Sprintf(`{"session":%q,"turn":%q,"revision":%d,"entry_sequence":%d}`, session.ID.String(), turn.String(), filtered.Page.Revision, toolResultEntry.Sequence))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(exact), "RAW_TOOL_OUTPUT_NOISE") {
		t.Fatalf("entry_sequence lookup omitted tool payload: %s", string(exact))
	}
}

func TestChildResponseFallsBackToTextOnToolCallingTurnLimitStep(t *testing.T) {
	t.Parallel()
	storage, node, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		call := canonical.ToolRequest{ID: "last-call", Name: "read_file", Arguments: json.RawMessage(`{"path":"a.go"}`)}
		record := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant,
			canonical.Block{Index: 0, Kind: "thinking", Data: &canonical.Thinking{Text: "Internal reasoning"}},
			canonical.Text(1, "Progress summary before turn limit"),
			canonical.Block{Index: 2, Kind: "tool_request", Data: &call},
		), now)
		record.Provenance.Author = "assistant"
		_, _, err := AppendCanonical(ctx, db, session.ID, record)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var got *string
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		got, err = childResponse(ctx, db, turn)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got == nil || *got != "Progress summary before turn limit" {
		t.Fatalf("childResponse fallback = %v, want %q", got, "Progress summary before turn limit")
	}
	_ = node
}
