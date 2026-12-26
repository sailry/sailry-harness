package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type fakeTurnBackend struct {
	id      string
	match   func(context.Context, contract.TurnContext) bool
	execute func(context.Context, contract.ExternalTurnRequest, contract.TurnSink) error
	steer   func(context.Context, protocol.SessionID, protocol.TurnID, string) error
	calls   atomic.Int32
}

func (b *fakeTurnBackend) ID() string { return b.id }
func (b *fakeTurnBackend) Match(ctx context.Context, tc contract.TurnContext) bool {
	if b.match != nil {
		return b.match(ctx, tc)
	}
	return true
}
func (b *fakeTurnBackend) Execute(ctx context.Context, req contract.ExternalTurnRequest, sink contract.TurnSink) error {
	b.calls.Add(1)
	return b.execute(ctx, req, sink)
}
func (b *fakeTurnBackend) Steer(ctx context.Context, sid protocol.SessionID, turn protocol.TurnID, text string) error {
	if b.steer != nil {
		return b.steer(ctx, sid, turn, text)
	}
	return contract.ErrSteerUnsupported
}

func TestExternalTurnBackendStreamingToolsAndUsage(t *testing.T) {
	t.Parallel()
	f := newFixture(t, &scriptedModel{scripts: []script{response(text("builtin"), finish())}})
	backend := &fakeTurnBackend{
		id: "fake-ext",
		execute: func(_ context.Context, req contract.ExternalTurnRequest, sink contract.TurnSink) error {
			if !strings.Contains(req.Prompt, "hello external") {
				return errors.New("missing prompt")
			}
			if err := sink.ReasoningDelta("thinking step"); err != nil {
				return err
			}
			if err := sink.ToolStarted(contract.ExternalToolCall{CallID: "tc1", Name: "lookup_record", Arguments: json.RawMessage(`{"id":"rec-1"}`)}); err != nil {
				return err
			}
			if err := sink.ToolFinished(contract.ExternalToolResult{CallID: "tc1", Status: "completed", Output: "verified"}); err != nil {
				return err
			}
			if err := sink.TextDelta("external reply complete"); err != nil {
				return err
			}
			sink.Usage(contract.ExternalUsage{InputTokens: 12, OutputTokens: 34})
			return nil
		},
	}
	f.r.externalBackends = []contract.TurnBackend{backend}
	turn := f.submit("hello external")
	f.start()
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	if backend.calls.Load() != 1 {
		t.Fatalf("expected 1 external call, got %d", backend.calls.Load())
	}
	state, err := f.r.load(f.ctx, f.session.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sawText, sawToolResp, sawUsage bool
	for _, rec := range state.Records {
		msg := rec.Message()
		if msg == nil {
			continue
		}
		if msg.Usage != nil && msg.Usage.Input != nil && *msg.Usage.Input == 12 {
			sawUsage = true
		}
		for _, blk := range msg.Content {
			if raw, err := json.Marshal(blk.Data); err == nil {
				if strings.Contains(string(raw), "external reply complete") {
					sawText = true
				}
				if strings.Contains(string(raw), "verified") && blk.Kind == "tool_response" {
					sawToolResp = true
				}
			}
		}
	}
	if !sawText || !sawToolResp || !sawUsage {
		t.Fatalf("missing persisted external artifacts: text=%v toolResp=%v usage=%v", sawText, sawToolResp, sawUsage)
	}
}

func TestExternalTurnBackendMatchFalseFallsBackToBuiltin(t *testing.T) {
	t.Parallel()
	f := newFixture(t, &scriptedModel{scripts: []script{response(text("from-builtin"), finish())}})
	backend := &fakeTurnBackend{
		id:    "skip-me",
		match: func(context.Context, contract.TurnContext) bool { return false },
		execute: func(context.Context, contract.ExternalTurnRequest, contract.TurnSink) error {
			return errors.New("should not run")
		},
	}
	f.r.externalBackends = []contract.TurnBackend{backend}
	turn := f.submit("use builtin")
	f.start()
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	if backend.calls.Load() != 0 {
		t.Fatalf("expected external backend skipped, got %d calls", backend.calls.Load())
	}
}

func TestExternalTurnBackendSteerAndCancel(t *testing.T) {
	t.Parallel()
	f := newFixture(t, &scriptedModel{})
	started := make(chan struct{})
	steered := make(chan string, 1)
	backend := &fakeTurnBackend{
		id: "steer-ext",
		steer: func(_ context.Context, _ protocol.SessionID, _ protocol.TurnID, text string) error {
			steered <- text
			return nil
		},
		execute: func(ctx context.Context, _ contract.ExternalTurnRequest, sink contract.TurnSink) error {
			close(started)
			select {
			case msg := <-steered:
				_ = sink.TextDelta("steered:" + msg)
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}
	f.r.externalBackends = []contract.TurnBackend{backend}
	turn := f.submit("start")
	f.start()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("external turn did not start")
	}
	f.r.GuideCommittedWithText(protocol.QueuedTurn{Session: f.session.ID}, turn, "pivot")
	f.waitRun(turn, protocol.ConversationStatusCompleted)
}

func TestExternalTurnBackendSteerUnsupportedInterruptsAndReplaysGuidance(t *testing.T) {
	t.Parallel()
	f := newFixture(t, &scriptedModel{})
	firstStarted := make(chan struct{})
	var mu sync.Mutex
	var prompts []string
	backend := &fakeTurnBackend{
		id: "no-steer-ext",
		execute: func(ctx context.Context, req contract.ExternalTurnRequest, sink contract.TurnSink) error {
			mu.Lock()
			attempt := len(prompts) + 1
			prompts = append(prompts, req.Prompt)
			mu.Unlock()
			if attempt == 1 {
				_ = sink.TextDelta("partial")
				close(firstStarted)
				<-ctx.Done()
				return ctx.Err()
			}
			_ = sink.TextDelta("replayed:" + req.Prompt)
			return nil
		},
	}
	f.r.externalBackends = []contract.TurnBackend{backend}
	turn := f.submit("initial task")
	f.start()
	select {
	case <-firstStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("first external attempt did not start")
	}
	f.command("guide_turn", &protocol.CommandGuideTurnPayload{
		Recipient:        turn,
		ExpectedRevision: f.session.Revision,
		Message:          protocol.ConversationInput{Text: "focus on tests"},
	})
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	mu.Lock()
	defer mu.Unlock()
	if len(prompts) != 2 || prompts[0] != "initial task" || !strings.Contains(prompts[1], "focus on tests") {
		t.Fatalf("unexpected guided prompts: %#v", prompts)
	}
	state, err := f.r.load(f.ctx, f.session.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sawReplayed bool
	for _, rec := range state.Records {
		if msg := rec.Message(); msg != nil {
			for _, blk := range msg.Content {
				if raw, err := json.Marshal(blk.Data); err == nil && strings.Contains(string(raw), "replayed:focus on tests") {
					sawReplayed = true
				}
			}
		}
	}
	if !sawReplayed {
		t.Fatal("expected replayed guidance reply persisted in canonical history")
	}
}

func TestExternalTurnBackendSystemPromptAndReadAttachment(t *testing.T) {
	t.Parallel()
	f := newFixture(t, &scriptedModel{})
	f.r.systemPrompt = "host-system-policy"
	f.r.attachment = func(_ context.Context, _ protocol.TurnID, id protocol.AttachmentID) (protocol.Attachment, bool, error) {
		return protocol.Attachment{ID: id}, true, nil
	}
	f.r.attachmentBytes = func(context.Context, protocol.Attachment) ([]byte, error) {
		return []byte("file-body"), nil
	}
	var gotSys string
	var gotCtx contract.TurnContext
	var rejectErr error
	backend := &fakeTurnBackend{
		id: "sys-ext",
		execute: func(ctx context.Context, req contract.ExternalTurnRequest, sink contract.TurnSink) error {
			gotSys = req.SystemPrompt
			gotCtx = req.Context
			_, _, rejectErr = req.ReadAttachment(ctx, protocol.NewAttachmentID())
			return sink.TextDelta("ok")
		},
	}
	f.r.externalBackends = []contract.TurnBackend{backend}
	turn := f.submit("check context")
	f.start()
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	if gotSys != "host-system-policy" {
		t.Fatalf("SystemPrompt = %q, want host-system-policy", gotSys)
	}
	if gotCtx.SessionID != f.session.ID || gotCtx.TurnID != turn {
		t.Fatalf("unexpected TurnContext: %+v", gotCtx)
	}
	if rejectErr == nil {
		t.Fatal("expected uncaptured attachment ID rejected")
	}
}

func TestExternalTurnBackendRequestPermissionBridgesApproval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		decision string
		wantOpt  string
	}{
		{name: "approve", decision: "approve", wantOpt: "allow-1"},
		{name: "deny", decision: "deny", wantOpt: "reject-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, &scriptedModel{})
			gotOpt := make(chan string, 1)
			backend := &fakeTurnBackend{
				id: "perm-ext",
				execute: func(ctx context.Context, _ contract.ExternalTurnRequest, sink contract.TurnSink) error {
					dec, err := sink.RequestPermission(ctx, contract.ExternalPermissionRequest{
						CallID:    "perm-call-1",
						ToolName:  "bash",
						Title:     "Run external tool",
						Kind:      "execute",
						Arguments: json.RawMessage(`{"cmd":"echo hi"}`),
						Options: []contract.ExternalPermissionOption{
							{ID: "allow-1", Label: "Allow", Kind: "allow_once"},
							{ID: "reject-1", Label: "Deny", Kind: "reject_once"},
						},
					})
					if err != nil {
						return err
					}
					gotOpt <- dec.OptionID
					return nil
				},
			}
			f.r.externalBackends = []contract.TurnBackend{backend}
			turn := f.submit("run tool")
			f.start()
			approval := f.waitingApproval()
			f.command("resolve_approval", &protocol.CommandResolveApprovalPayload{
				Session:  f.session.ID,
				Approval: approval.ID,
				Decision: protocol.ConversationDecision{Kind: tc.decision},
			})
			f.waitRun(turn, protocol.ConversationStatusCompleted)
			select {
			case got := <-gotOpt:
				if got != tc.wantOpt {
					t.Fatalf("decision option = %q, want %q", got, tc.wantOpt)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for permission result")
			}
		})
	}
}
