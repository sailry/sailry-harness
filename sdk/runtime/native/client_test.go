package native

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/sdk/native/link"
	"github.com/sailry/sailry-harness/sdk/native/protocol"
	"github.com/sailry/sailry-harness/sdk/runtime"
)

var (
	target  = protocol.NodeID{1}
	caller  = protocol.NodeID{2}
	sid     = protocol.SessionID{3}
	turn    = protocol.TurnID{4}
	request = runtime.Request{SessionID: sid.String(), Text: "hello", Model: "model"}
)

type identity struct{}
type node struct {
	t        *testing.T
	commands []string
	streams  []*stream
	onSubmit func()
	fault    *protocol.Fault
}

func (*node) ID() protocol.NodeID { return target }
func (n *node) verify(ctx context.Context, id protocol.NodeID) {
	n.t.Helper()
	if id != caller || ctx.Value(identity{}) != "host" || ctx.Err() != nil {
		n.t.Fatalf("lost caller or context on %v", n.commands)
	}
}
func (n *node) Dispatch(ctx context.Context, id protocol.NodeID, r protocol.Request) (link.Admission, error) {
	n.verify(ctx, id)
	if r.Target != target {
		n.t.Fatal("wrong target")
	}
	n.commands = append(n.commands, r.Command.Kind)
	ch := make(chan link.Response, 1)
	var out protocol.Output
	switch r.Command.Kind {
	case "read_session":
		if r.Command.Data.(*protocol.CommandReadSessionPayload).Session != sid {
			n.t.Fatal("wrong read session")
		}
		out = protocol.Output{Kind: "session", Data: &protocol.Session{ID: sid, Revision: 9, Config: protocol.SessionConfig{Model: "model"}}}
	case "submit_turn":
		p := r.Command.Data.(*protocol.CommandSubmitTurnPayload)
		if p.Session != sid || p.ExpectedRevision != 9 || p.Message.Text != "hello" {
			n.t.Fatalf("incorrect submission: %+v", p)
		}
		if n.onSubmit != nil {
			n.onSubmit()
		}
		out = protocol.Output{Kind: "queued_turn", Data: protocol.QueuedTurn{ID: turn, Session: sid, Request: r.ID}}
	case "stop_turn":
		if r.Command.Data.(*protocol.CommandStopTurnPayload).Turn != turn {
			n.t.Fatal("stopped another turn")
		}
		out = protocol.Output{Kind: "run"}
	default:
		n.t.Fatalf("unexpected command %q", r.Command.Kind)
	}
	ch <- link.Response{Output: out, Fault: n.fault}
	close(ch)
	return link.Admission{Completion: ch}, nil
}
func (n *node) Subscribe(ctx context.Context, id protocol.NodeID, topic protocol.Topic) (link.Subscription, error) {
	n.verify(ctx, id)
	if topic.Kind != "conversation" || topic.Data != sid || len(n.streams) == 0 {
		n.t.Fatalf("unexpected subscription: %+v", topic)
	}
	n.commands = append(n.commands, "subscribe")
	s := n.streams[0]
	n.streams = n.streams[1:]
	return s, nil
}

type stream struct {
	updates []protocol.Update
	wait    func()
	closed  bool
}

func (s *stream) Next(ctx context.Context) (protocol.Update, error) {
	if len(s.updates) == 0 {
		if s.wait != nil {
			s.wait()
			<-ctx.Done()
			return protocol.Update{}, ctx.Err()
		}
		return protocol.Update{}, errors.New("unexpected end of fixture")
	}
	u := s.updates[0]
	s.updates = s.updates[1:]
	return u, nil
}
func (s *stream) Close() error { s.closed = true; return nil }

func fixture(t *testing.T, streams ...*stream) (context.Context, *Client, *node) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithValue(t.Context(), identity{}, "host"), 5*time.Second)
	t.Cleanup(cancel)
	n := &node{t: t, streams: streams}
	c, err := New(n, caller)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Close()
		for _, s := range streams {
			if !s.closed {
				t.Error("stream leaked")
			}
		}
	})
	return ctx, c, n
}
func frame(kind string, data any) protocol.Update {
	return protocol.Update{Kind: "conversation_frame", Data: &protocol.ConversationFrame{Node: target, Session: sid, Change: protocol.ConversationChange{Kind: kind, Data: data}}}
}
func run(status protocol.ConversationStatus) protocol.ConversationRun {
	return protocol.ConversationRun{Kind: "task", Session: sid, Turn: turn, Status: status}
}
func ignore(runtime.Event) error { return nil }

func TestNativeStream(t *testing.T) {
	text, id := "hel", "tool"
	first := &stream{updates: []protocol.Update{
		{Kind: "conversation_snapshot", Data: protocol.ConversationSnapshot{Node: target, Page: protocol.ConversationPage{Session: sid}}},
		frame("run", protocol.ConversationRun{Turn: protocol.TurnID{9}, Status: protocol.ConversationStatusCompleted}),
		frame("run", run(protocol.ConversationStatusRunning)),
		frame("delta", &protocol.ConversationDraft{Turn: turn, ID: "assistant", Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: &text}}}),
		{Kind: "reset_required"},
	}}
	entry := protocol.ConversationEntry{ID: "assistant", Turn: turn, Author: "assistant", Parts: []protocol.ConversationPart{
		{Kind: "text", Data: "hello"},
		{Kind: "tool_call", Data: protocol.ConversationPartToolCallPayload{ID: &id, Name: "Read", Presentation: "summary", Grouping: "sequence"}},
	}}
	second := &stream{updates: []protocol.Update{
		{Kind: "conversation_snapshot", Data: &protocol.ConversationSnapshot{Node: target, Page: protocol.ConversationPage{Session: sid, Entries: []protocol.ConversationEntry{entry}, Runs: []protocol.ConversationRun{run(protocol.ConversationStatusRunning)}}}},
		frame("entry", entry), frame("run", run(protocol.ConversationStatusCompleted)),
	}}
	ctx, c, n := fixture(t, first, second)
	var events []string
	err := c.Run(ctx, request, func(e runtime.Event) error {
		if e.Kind != runtime.Text && !json.Valid(e.Data) {
			t.Errorf("missing data on %+v", e)
		}
		events = append(events, e.Kind+"/"+e.Name+"/"+e.Status+"/"+e.Text)
		return nil
	})
	want := []string{"update/run/running/", "text///hel", "text///lo", "tool/Read/tool_call/", "update/entry//", "update/run/running/", "done/run/completed/"}
	if err != nil || !reflect.DeepEqual(events, want) {
		t.Fatalf("events %v, err %v", events, err)
	}
	if !reflect.DeepEqual(n.commands, []string{"read_session", "subscribe", "submit_turn", "subscribe"}) {
		t.Fatalf("commands %v", n.commands)
	}
}

func TestNativeFaultsAndModel(t *testing.T) {
	t.Run("denied", func(t *testing.T) {
		ctx, c, n := fixture(t)
		n.fault = &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "denied"}
		if err := c.Run(ctx, request, ignore); err != n.fault || len(n.commands) != 1 {
			t.Fatalf("wrong failure: %v %v", err, n.commands)
		}
	})
	t.Run("model", func(t *testing.T) {
		ctx, c, n := fixture(t)
		r := request
		r.Model = "other"
		if err := c.Run(ctx, r, ignore); !errors.Is(err, ErrModel) || len(n.commands) != 1 {
			t.Fatalf("wrong failure: %v %v", err, n.commands)
		}
	})
	t.Run("failed", func(t *testing.T) {
		failed := run(protocol.ConversationStatusFailed)
		failed.Error = &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "provider unavailable"}
		ctx, c, n := fixture(t, &stream{updates: []protocol.Update{frame("run", failed)}})
		if err := c.Run(ctx, request, ignore); err != failed.Error || len(n.commands) != 3 {
			t.Fatalf("wrong failure: %v %v", err, n.commands)
		}
	})
}

func TestNativeCancellation(t *testing.T) {
	for _, mode := range []string{"admitted", "waiting", "close", "emit"} {
		t.Run(mode, func(t *testing.T) {
			s := &stream{}
			ctx, c, n := fixture(t, s)
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			want := context.Canceled
			emit := ignore
			switch mode {
			case "admitted":
				n.onSubmit = cancel
			case "waiting":
				s.wait = cancel
			case "close":
				want = ErrClosed
				s.wait = func() { _ = c.Close() }
			case "emit":
				s.updates = []protocol.Update{frame("run", run(protocol.ConversationStatusRunning))}
				want = errors.New("receiver failed")
				emit = func(runtime.Event) error { return want }
			}
			if err := c.Run(ctx, request, emit); !errors.Is(err, want) {
				t.Fatalf("got %v want %v", err, want)
			}
			if !reflect.DeepEqual(n.commands, []string{"read_session", "subscribe", "submit_turn", "stop_turn"}) {
				t.Fatalf("commands %v", n.commands)
			}
		})
	}
}

func TestApprovalsRemainWithHost(t *testing.T) {
	approval := protocol.ConversationApproval{Session: sid, Turn: turn, State: protocol.ConversationApprovalStatePending, Source: protocol.ConversationApprovalSourceUser}
	other := approval
	other.Turn = protocol.TurnID{8}
	q := protocol.ConversationQuestion{Session: sid, Turn: turn}
	q.State.Kind = "pending"
	ctx, c, n := fixture(t, &stream{updates: []protocol.Update{frame("approval", other), frame("approval", approval), frame("question", &q), frame("run", run(protocol.ConversationStatusCompleted))}})
	var names []string
	err := c.Run(ctx, request, func(e runtime.Event) error {
		if e.Kind == runtime.Update {
			if e.Status != "pending" {
				t.Fatalf("unexpected status %+v", e)
			}
			names = append(names, e.Name)
			if nested := c.Run(ctx, request, ignore); !errors.Is(nested, ErrBusy) {
				t.Fatalf("session re-entered: %v", nested)
			}
		}
		return nil
	})
	if err != nil || !reflect.DeepEqual(names, []string{"approval", "question"}) || len(n.commands) != 3 {
		t.Fatalf("events %v commands %v err %v", names, n.commands, err)
	}
	if err := c.Close(); err != nil || !errors.Is(c.Run(ctx, request, ignore), ErrClosed) {
		t.Fatal("expected closed adapter")
	}
}
