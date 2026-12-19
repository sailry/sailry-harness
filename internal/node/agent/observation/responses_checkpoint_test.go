package observation

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const checkpointBody = `{"input":[{"role":"developer","content":"private-policy"},{"role":"user","content":"private-message"}],"tools":[{"name":"private-a"},{"name":"private-b"}],"prompt_cache_key":"private-key","instructions":"private-meter"}`

func checkpointFixture(t *testing.T, history *ResponsesHistory, now time.Time) (protocol.SessionID, protocol.ConversationObservationRequest) {
	t.Helper()
	session, turn := protocol.NewSessionID(), protocol.NewTurnID()
	ctx, trace := history.Start(t.Context(), session, turn)
	_, shape := trace.Prepare([]byte(checkpointBody), &Inventory{RuntimeMeter: "private-meter"})
	transport := trace.ObserveTransport("private-route", "private-affinity", 200, 2, nil)
	transport.TurnStateReceived = new(true)
	id := protocol.NewRequestID().String()
	trace.RecordHTTPUsage(id, 2, new(uint64(300)), new(uint64(200)), shape, transport)
	history.CompleteAt(ctx, now)
	trace.Clear()
	return session, protocol.ConversationObservationRequest{ID: id, Turn: turn, Attempts: []protocol.ConversationObservationAttempt{{Index: 2, Transport: "http", Status: new(uint16(200)), Outcome: protocol.ConversationObservationOutcomeSucceeded, CacheReported: true, Usage: &protocol.ConversationUsage{Input: 300, CachedInput: 200}}}}
}

func TestResponsesCheckpointComparison(t *testing.T) {
	now := time.Now().UTC()
	for _, change := range []string{"meter", "tool order", "input", "key", "route", "affinity"} {
		t.Run(change, func(t *testing.T) {
			var source, restored, replay ResponsesHistory
			session, prior := checkpointFixture(t, &source, now)
			dir := t.TempDir()
			c := NewResponsesCheckpoint(dir, [32]byte{1})
			c.Save(&source, now)
			path := filepath.Join(dir, checkpointName)
			info, err := os.Stat(path)
			if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
				t.Fatalf("private file: %v %v", info, err)
			}
			data, err := os.ReadFile(path)
			if err != nil || bytes.Contains(data, []byte(prior.ID)) || bytes.Contains(data, []byte(session.String())) {
				t.Fatal("checkpoint missing or unencrypted")
			}
			raw, err := c.box.Open(nil, nil, data, nil)
			if err != nil || bytes.Contains(raw, []byte("private-")) || bytes.Contains(raw, []byte("TurnState")) {
				t.Fatal("invalid or sensitive checkpoint payload")
			}
			c = NewResponsesCheckpoint(dir, [32]byte{1})
			c.Restore(&restored, now)
			c.Save(&restored, now)
			c.Restore(&replay, now)
			if _, err = os.Stat(path); !os.IsNotExist(err) || len(replay.recent) != 0 {
				t.Fatal("unused receipt survived another restart")
			}
			_, trace := restored.Start(t.Context(), session, protocol.NewTurnID())
			if !trace.RestartPending() {
				t.Fatal("missing receipt")
			}
			trace.ConfirmRestart(&prior, now.Add(time.Minute))
			body, route, affinity := checkpointBody, "private-route", "private-affinity"
			switch change {
			case "meter":
				body = strings.Replace(body, "private-meter", "new-meter", 1)
			case "tool order":
				body = strings.Replace(body, `{"name":"private-a"},{"name":"private-b"}`, `{"name":"private-b"},{"name":"private-a"}`, 1)
			case "input":
				body = strings.Replace(body, "private-message", "replacement", 1)
			case "key":
				body = strings.Replace(body, "private-key", "new-key", 1)
			case "route":
				route = "new-route"
			case "affinity":
				affinity = "new-affinity"
			}
			_, shape := trace.Prepare([]byte(body), &Inventory{RuntimeMeter: "new-meter"})
			b := trace.RecordHTTPUsage("next", 1, nil, nil, shape, trace.ObserveTransport(route, affinity, 200, 1, nil))
			if b == nil || !b.AfterRestart || b.PreviousRequestID != prior.ID || b.PreviousAttempt != 2 || b.PreviousTurn != prior.Turn || *b.PreviousInputTokens != 300 || *b.PreviousCachedInput != 200 || b.Transport == nil || b.Transport.TurnStateReceived != nil || b.Transport.PreviousHTTPMajor != 2 {
				t.Fatalf("restart boundary = %+v", b)
			}
			if b.RuntimeMeterOnly != (change == "meter") || b.InstructionsEqual != (change != "meter") || b.ToolsEqual != (change != "tool order") || b.CacheOptionsEqual != (change != "key") || (b.CacheKeyState == "changed") != (change == "key") || b.Transport.RouteEqual != (change != "route") || b.Transport.AffinityEqual != (change != "affinity") || !b.OtherFieldsEqual {
				t.Fatalf("wrong difference: %+v", b)
			}
			if change == "input" {
				if b.SharedInputItems != 1 || b.FirstInputDifference == nil || b.FirstInputDifference.PreviousKind != protocol.ConversationResponsesInputUser {
					t.Fatalf("wrong divergence: %+v", b)
				}
			} else if b.SharedInputItems != 2 || *b.SharedInputBytes != b.InputItemBytes.Previous {
				t.Fatalf("lost input prefix: %+v", b)
			}
			if retry := trace.Record("next", 2, nil, shape); retry == nil || retry.AfterRestart || retry.PreviousRequestID != "next" || retry.PreviousAttempt != 1 || retry.PreviousTurn != (protocol.TurnID{}) {
				t.Fatalf("retry = %+v", retry)
			}
		})
	}
}

func TestResponsesCheckpointRequiresAdjacentObservation(t *testing.T) {
	now := time.Now().UTC()
	for _, scenario := range []string{"new session", "same turn", "user", "owner", "project", "worktree", "deleted", "id", "turn", "attempt", "failed", "http", "usage", "missing attempt", "expired", "clock rollback", "clear", "unmeasured", "already observed", "retry without first", "repeated id"} {
		t.Run(scenario, func(t *testing.T) {
			var source, restored ResponsesHistory
			session, prior := checkpointFixture(t, &source, now)
			c := NewResponsesCheckpoint(t.TempDir(), [32]byte{1})
			c.Save(&source, now)
			c.Restore(&restored, now)
			scope, turn := ResponsesScope{}, protocol.NewTurnID()
			when := now
			switch scenario {
			case "new session":
				session = protocol.NewSessionID()
			case "same turn":
				turn = prior.Turn
			case "user":
				scope.User = protocol.NewUserID()
			case "owner":
				scope.StorageUser = protocol.NewUserID()
			case "project":
				scope.Project = protocol.NewProjectID()
			case "worktree":
				scope.Worktree = protocol.NewWorktreeID()
			case "id":
				prior.ID = protocol.NewRequestID().String()
			case "turn":
				prior.Turn = protocol.NewTurnID()
			case "attempt":
				prior.Attempts[0].Index--
			case "failed":
				prior.Attempts[0].Outcome = protocol.ConversationObservationOutcomeFailed
			case "http":
				prior.Attempts[0].Status = new(uint16(503))
			case "usage":
				prior.Attempts[0].Usage.Input++
			case "missing attempt":
				prior.Attempts = nil
			case "expired":
				when = now.Add(checkpointLifetime)
			case "clock rollback":
				when = now.Add(-time.Second)
			}
			_, trace := restored.StartScoped(t.Context(), session, turn, scope)
			switch scenario {
			case "deleted":
				trace.ConfirmRestart(nil, when)
			case "clear":
				trace.Clear()
			case "unmeasured":
				trace.Record("missed", 1, nil, nil)
			case "already observed":
				if recordResponsesFixture(t, trace, "intervening", 1) != nil {
					t.Fatal("unconfirmed receipt used")
				}
			}
			trace.ConfirmRestart(&prior, when)
			id, attempt := "next", uint64(1)
			if scenario == "retry without first" {
				attempt = 2
			} else if scenario == "repeated id" {
				id = prior.ID
			}
			b := recordResponsesFixture(t, trace, id, attempt)
			if trace.RestartPending() {
				t.Fatal("retained pending handoff")
			}
			if scenario == "already observed" {
				if b == nil || b.PreviousRequestID != "intervening" || b.AfterRestart {
					t.Fatalf("lost intervening request: %+v", b)
				}
			} else if b != nil {
				t.Fatalf("incorrect predecessor: %+v", b)
			}
		})
	}
}

func TestResponsesCheckpointRejectsInvalidFiles(t *testing.T) {
	now := time.Now().UTC()
	for _, scenario := range []string{"no key", "no file", "wrong key", "other profile", "truncated", "tampered", "oversize", "symlink", "expired on save", "expired on load", "failed request", "malformed item", "duplicate session"} {
		t.Run(scenario, func(t *testing.T) {
			var history, restored ResponsesHistory
			checkpointFixture(t, &history, now)
			dir := t.TempDir()
			c := NewResponsesCheckpoint(dir, [32]byte{1})
			path := filepath.Join(dir, checkpointName)
			save, load := now, now
			switch scenario {
			case "no key":
				c = NewResponsesCheckpoint(dir, [32]byte{})
				if c != nil {
					t.Fatal("missing key enabled checkpoint")
				}
			case "expired on save":
				save = now.Add(checkpointLifetime)
			case "expired on load":
				load = now.Add(checkpointLifetime)
			case "failed request":
				history.recent[0].receipt.transport.status = 500
			}
			if scenario != "no file" {
				c.Save(&history, save)
			}
			if scenario == "no key" || scenario == "expired on save" || scenario == "failed request" {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("ineligible handoff written")
				}
			}
			if scenario == "wrong key" {
				c = NewResponsesCheckpoint(dir, [32]byte{2})
			}
			switch scenario {
			case "truncated", "tampered", "oversize", "symlink", "other profile", "malformed item", "duplicate session":
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				switch scenario {
				case "truncated":
					data = data[:10]
				case "tampered":
					data[len(data)-1] ^= 1
				case "oversize":
					data = make([]byte, checkpointLimit+1)
				case "malformed item", "duplicate session":
					raw, err := c.box.Open(nil, nil, data, nil)
					var entries []checkpointEntry
					if err != nil || json.Unmarshal(raw, &entries) != nil {
						t.Fatal("fixture decode")
					}
					if scenario == "malformed item" {
						entries[0].Items[36] = 255
					} else {
						entries = append(entries, entries[0])
					}
					raw, err = json.Marshal(entries)
					if err != nil {
						t.Fatal(err)
					}
					data = c.box.Seal(nil, nil, raw, nil)
				case "other profile":
					dir = t.TempDir()
					path = filepath.Join(dir, checkpointName)
					c = NewResponsesCheckpoint(dir, [32]byte{1})
				case "symlink":
					if err = os.Rename(path, path+".real"); err != nil {
						t.Fatal(err)
					}
					if err = os.Symlink(checkpointName+".real", path); err != nil {
						t.Skip(err)
					}
					c.Save(&history, now)
				}
				if scenario != "symlink" {
					if err = os.WriteFile(path, data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			c.Restore(&restored, load)
			if len(restored.recent) != 0 {
				t.Fatal("invalid handoff restored")
			}
			if scenario == "symlink" {
				if _, err := os.Stat(path); err != nil {
					t.Fatal("link or target removed")
				}
			} else if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("handoff not consumed")
			}
		})
	}
}

func TestResponsesCheckpointSessionLimit(t *testing.T) {
	now := time.Now().UTC()
	var history, restored ResponsesHistory
	first, _ := checkpointFixture(t, &history, now)
	for range maxResponsesSessions {
		checkpointFixture(t, &history, now)
	}
	c := NewResponsesCheckpoint(t.TempDir(), [32]byte{1})
	c.Save(&history, now)
	c.Restore(&restored, now)
	_, trace := restored.Start(t.Context(), first, protocol.NewTurnID())
	if len(restored.recent) != maxResponsesSessions || trace.RestartPending() {
		t.Fatal("did not restore the last 16 sessions")
	}
}
