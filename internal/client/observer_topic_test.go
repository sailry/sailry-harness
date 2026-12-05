package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type topicScriptTransport struct {
	link.Transport
	mu      sync.Mutex
	node    protocol.NodeID
	streams []*topicScriptStream
	index   int
	errs    map[int]error
}

type topicScriptStream struct {
	updates []protocol.Update
	err     error
	pos     int
}

func (s *topicScriptStream) Next(ctx context.Context) (protocol.Update, error) {
	if s.pos < len(s.updates) {
		u := s.updates[s.pos]
		s.pos++
		return u, nil
	}
	if s.err != nil {
		return protocol.Update{}, s.err
	}
	<-ctx.Done()
	return protocol.Update{}, ctx.Err()
}

func (*topicScriptStream) Close() error { return nil }

func (t *topicScriptTransport) Target() protocol.NodeID { return t.node }
func (*topicScriptTransport) Open(context.Context, protocol.StreamID) (link.Stream, error) {
	return nil, errors.New("unexpected open")
}
func (*topicScriptTransport) Dispatch(context.Context, protocol.Request) (link.Admission, error) {
	return link.Admission{}, errors.New("unexpected dispatch")
}
func (t *topicScriptTransport) Subscribe(_ context.Context, topic protocol.Topic) (link.Subscription, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	idx := t.index
	t.index++
	if err := t.errs[idx]; err != nil {
		return nil, err
	}
	if idx < len(t.streams) {
		return t.streams[idx], nil
	}
	return &topicScriptStream{err: io.EOF}, nil
}

func TestWatchTopicDeliversUpdatesAndHandlesReset(t *testing.T) {
	t.Parallel()
	node := protocol.NodeID{7}
	termID := protocol.NewTerminalID()
	snap := protocol.TerminalSnapshot{
		Node: node,
		Info: protocol.TerminalInfo{ID: termID, Revision: 1, Status: protocol.TerminalStatus{Kind: "running"}},
	}
	transport := &topicScriptTransport{
		node: node,
		streams: []*topicScriptStream{
			{
				updates: []protocol.Update{
					{Kind: "terminal_snapshot", Data: snap},
					{Kind: "reset_required"},
				},
			},
			{
				updates: []protocol.Update{
					{Kind: "terminal_snapshot", Data: snap},
				},
				err: io.EOF,
			},
		},
	}
	controller := New(transport)
	defer controller.Close()

	arg, err := json.Marshal(protocol.Topic{Kind: "terminal", Data: termID})
	if err != nil {
		t.Fatal(err)
	}
	observer, err := controller.Watch(t.Context(), "watch_topic", arg)
	if err != nil {
		t.Fatalf("Watch(watch_topic): %v", err)
	}
	defer observer.Close()

	seen := 0
	for {
		raw, err := observer.Next(t.Context())
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		var view topicView
		if err := json.Unmarshal(raw, &view); err != nil {
			t.Fatalf("decode topicView: %v", err)
		}
		for _, u := range view.Updates {
			if u.Kind == "terminal_snapshot" {
				seen++
			}
		}
	}
	if seen == 0 {
		t.Fatal("expected at least one terminal_snapshot update from watch_topic")
	}
}

func TestWatchTopicPermanentFaultEndsObserver(t *testing.T) {
	t.Parallel()
	node := protocol.NodeID{8}
	termID := protocol.NewTerminalID()
	transport := &topicScriptTransport{
		node: node,
		errs: map[int]error{
			0: &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "terminal module is unavailable"},
		},
	}
	controller := New(transport)
	defer controller.Close()

	arg, _ := json.Marshal(protocol.Topic{Kind: "terminal", Data: termID})
	observer, err := controller.Watch(t.Context(), "watch_topic", arg)
	if err != nil {
		t.Fatalf("Watch(watch_topic): %v", err)
	}
	defer observer.Close()

	raw, err := observer.Next(t.Context())
	if err != nil {
		t.Fatalf("first Next should deliver final fault view, got err: %v", err)
	}
	var view topicView
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	if view.Error == nil || view.Error.Code != protocol.ErrorCodeNotConfigured {
		t.Fatalf("expected not_configured fault view, got %+v", view)
	}
	if _, err := observer.Next(t.Context()); err == nil {
		t.Fatal("expected second Next to fail with permanent fault")
	}
}
