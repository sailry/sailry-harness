package live

import (
	"encoding/json"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRetryWaitBudgetProjectsItsOwnTerminalReason(t *testing.T) {
	for _, hadRetry := range []bool{false, true} {
		t.Run(map[bool]string{false: "before_first_retry", true: "after_retry"}[hadRetry], func(t *testing.T) {
			code := string(model.Unavailable)
			encoded, err := json.Marshal(canonical.ResponseError{Code: &code, Message: "provider busy", RetryWaitExhausted: true})
			if err != nil {
				t.Fatal(err)
			}
			var saved canonical.ResponseError
			if err := json.Unmarshal(encoded, &saved); err != nil {
				t.Fatal(err)
			}
			fault := model.Fault(&model.Failure{Kind: model.FailureKind(*saved.Code), Message: saved.Message,
				Exhausted: saved.RetryExhausted, WaitExhausted: saved.RetryWaitExhausted})
			snapshot := protocol.DefaultConversationSnapshot()
			snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 1
			snapshot.Page.Session, snapshot.Page.Revision = protocol.SessionID{2}, 1
			run := protocol.DefaultConversationRun()
			run.Worktree, run.Session, run.Turn = protocol.WorktreeID{3}, snapshot.Page.Session, protocol.TurnID{4}
			run.Sequence, run.Revision, run.Kind = 1, 1, protocol.ConversationRunKindTask
			run.Status, run.Error = protocol.ConversationStatusFailed, fault
			snapshot.Page.Runs = []protocol.ConversationRun{run}
			if hadRetry {
				entry := protocol.DefaultConversationEntry()
				entry.ID, entry.Sequence, entry.Turn, entry.Author = "retry", 1, run.Turn, "assistant"
				entry.Parts = []protocol.ConversationPart{{Kind: "resource", Data: json.RawMessage(`{"type":"model_retry","attempt":2,"limit":9,"delay_ms":1000,"error":"provider busy"}`)}}
				snapshot.Page.Entries = []protocol.ConversationEntry{entry}
			}
			// Exercise the public wire decoder before the projection, as a
			// reconnecting controller receiving this stored turn does.
			encoded, err = json.Marshal(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			var restored protocol.ConversationSnapshot
			if err := protocol.DecodeAs(protocol.PeerData, encoded, &restored); err != nil {
				t.Fatal(err)
			}
			turns, session, _, _ := Conversation(client.ConversationState{Connected: true, Snapshot: restored}, "en")
			if len(turns) != 1 || turns[0].Reply.Status != conversation.Failed || session.Diagnostic != nil {
				t.Fatalf("waiting budget lost its terminal presentation: turns=%+v diagnostic=%+v", turns, session.Diagnostic)
			}
			var retry *conversation.Retry
			var title string
			for _, block := range turns[0].Reply.Blocks {
				if block.Retry != nil {
					retry = block.Retry
				}
				if block.Kind == conversation.ErrorBlock {
					title = block.Label
					if len(block.Fields) != 1 || block.Fields[0] != [2]string{"code", string(fault.Code)} || block.Text != fault.Message {
						t.Fatalf("waiting budget lost its original failure: %+v", block)
					}
				}
			}
			if title != "chat_model_retry_wait_exhausted" {
				t.Fatalf("waiting budget was shown as another failure: %q", title)
			}
			if !hadRetry {
				if retry != nil {
					t.Fatal("a wait refused before the first retry invented a retry row")
				}
				return
			}
			if retry == nil || retry.Exhausted || !retry.Stopped || retry.Reason != title || retry.Attempt != 2 || retry.Limit != 9 {
				t.Fatalf("waiting budget changed the attempts or lost its reason: %+v", retry)
			}
		})
	}
}

func TestDelegatedChildRetryControls(t *testing.T) {
	parentSession := protocol.SessionID{1}
	childSession := protocol.SessionID{2}
	failedTurn := protocol.TurnID{10}
	completedTurn := protocol.TurnID{9}
	cancelledTurn := protocol.TurnID{11}
	origin := &protocol.Delegation{Session: parentSession, Turn: protocol.TurnID{1}}
	delegation := &origin
	session := protocol.Session{ID: childSession, Delegation: delegation}

	page := protocol.ConversationPage{
		Session: childSession,
		Runs: []protocol.ConversationRun{
			{Turn: completedTurn, Session: childSession, Kind: protocol.ConversationRunKindTask, Status: protocol.ConversationStatusCompleted},
			{Turn: failedTurn, Session: childSession, Kind: protocol.ConversationRunKindTask, Status: protocol.ConversationStatusFailed},
		},
	}
	facts := controlFacts(page)
	if facts.head != failedTurn || !facts.headRetryable {
		t.Fatalf("head = %v, headRetryable = %v", facts.head, facts.headRetryable)
	}
	disconnected := (&conversationActions{r: &Runtime{controller: &client.Client{}}}).controlsWith(session, facts, true)(failedTurn)
	if !disconnected.ReadOnly || !disconnected.NoEdit || !disconnected.NoFork || disconnected.Retryable {
		t.Fatalf("disconnected delegated controls = %+v", disconnected)
	}
	// Connected runtime enables Retryable ONLY on the latest failed/interrupted child turn.
	r, _, _ := readRecoveryFixture(t)
	connected := (&conversationActions{r: r}).controlsWith(session, facts, true)
	if ctl := connected(failedTurn); !ctl.ReadOnly || !ctl.NoEdit || !ctl.NoFork || !ctl.NoRewind || !ctl.NoWorktree || !ctl.Retryable {
		t.Fatalf("connected latest failed child controls = %+v", ctl)
	}
	if ctl := connected(completedTurn); !ctl.ReadOnly || ctl.Retryable {
		t.Fatalf("older completed child turn became retryable: %+v", ctl)
	}
	// A cancelled latest child turn must not become retryable.
	cancelledPage := protocol.ConversationPage{
		Session: childSession,
		Runs: []protocol.ConversationRun{
			{Turn: failedTurn, Session: childSession, Kind: protocol.ConversationRunKindTask, Status: protocol.ConversationStatusFailed},
			{Turn: cancelledTurn, Session: childSession, Kind: protocol.ConversationRunKindTask, Status: protocol.ConversationStatusCancelled},
		},
	}
	cancelledFacts := controlFacts(cancelledPage)
	if ctl := (&conversationActions{r: r}).controlsWith(session, cancelledFacts, true)(cancelledTurn); ctl.Retryable {
		t.Fatalf("cancelled child turn became retryable: %+v", ctl)
	}
}

func TestQuotaPauseProjectsResetWait(t *testing.T) {
	turn := protocol.TurnID{1}
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Page.Runs = []protocol.ConversationRun{{Turn: turn, Kind: "task", Status: "running"}}
	snapshot.Page.Entries = []protocol.ConversationEntry{{ID: "1", Turn: turn, Author: "assistant",
		Parts: []protocol.ConversationPart{{Kind: "resource", Data: json.RawMessage(`{"type":"model_retry","id":"request","attempt":1,"code":"quota","limit":10,"delay_ms":900000}`)}},
	}}
	turns, _, _, _ := Conversation(client.ConversationState{Connected: true, Snapshot: snapshot})
	blocks := turns[0].Reply.Blocks
	if len(blocks) != 1 || blocks[0].Retry == nil || blocks[0].Retry.Reason != "chat_model_quota_wait" || blocks[0].Retry.Stopped {
		t.Fatalf("missing active quota pause: %+v", blocks)
	}
}
