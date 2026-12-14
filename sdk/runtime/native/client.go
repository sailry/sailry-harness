// Package native adapts an existing Node's conversation service to a Runtime.
// The Node owns authentication, permissions, tools, models and session history.
package native

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/sdk/native/link"
	"github.com/sailry/sailry-harness/sdk/native/protocol"
	"github.com/sailry/sailry-harness/sdk/runtime"
)

// Node is the authenticated command and subscription API of an embedded
// sdk/native/node/runtime.Node. The host retains ownership of the Node.
type Node interface {
	ID() protocol.NodeID
	Dispatch(context.Context, protocol.NodeID, protocol.Request) (link.Admission, error)
	Subscribe(context.Context, protocol.NodeID, protocol.Topic) (link.Subscription, error)
}

var (
	ErrClosed = errors.New("native: runtime closed")
	ErrBusy   = errors.New("native: session already running")
	ErrModel  = errors.New("native: model differs from session configuration")
)

type Client struct {
	node   Node
	caller protocol.NodeID
	mu     sync.Mutex
	active map[protocol.SessionID]context.CancelCauseFunc
}

var _ runtime.Runtime = (*Client)(nil)

// New binds the adapter to a trusted caller identity provided by the host.
// Never take caller from prompt data. No Node or worker is started here.
func New(node Node, caller protocol.NodeID) (*Client, error) {
	if node == nil || caller == (protocol.NodeID{}) {
		return nil, errors.New("native: node and caller are required")
	}
	return &Client{node: node, caller: caller, active: make(map[protocol.SessionID]context.CancelCauseFunc)}, nil
}

// Close interrupts this client's turns. Each Run releases its subscription
// and requests a stop for its own pending turn before returning.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, cancel := range c.active {
		cancel(ErrClosed)
	}
	c.active = nil
	return nil
}

// Run submits text to an existing native session UUID. A nonempty Model must
// match that session. Concurrent turns on distinct sessions are independent.
func (c *Client) Run(ctx context.Context, req runtime.Request, emit runtime.Emit) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var id protocol.SessionID
	if err := id.UnmarshalText([]byte(req.SessionID)); err != nil || id == (protocol.SessionID{}) || strings.TrimSpace(req.Text) == "" || emit == nil {
		return errors.New("native: valid session UUID, text and receiver are required")
	}
	c.mu.Lock()
	if c.active == nil {
		c.mu.Unlock()
		return ErrClosed
	}
	if c.active[id] != nil {
		c.mu.Unlock()
		return ErrBusy
	}
	live, cancel := context.WithCancelCause(ctx)
	c.active[id] = cancel
	c.mu.Unlock()
	defer func() {
		cancel(nil)
		c.mu.Lock()
		delete(c.active, id)
		c.mu.Unlock()
	}()

	out, err := c.command(live, "read_session", &protocol.CommandReadSessionPayload{Session: id})
	if err != nil {
		return err
	}
	session, ok := payload[protocol.Session](out.Data)
	if out.Kind != "session" || !ok || session.ID != id {
		return errors.New("native: unexpected session response")
	}
	if req.Model != "" && req.Model != session.Config.Model {
		return ErrModel
	}

	// Subscribe before submitting so a fast turn cannot finish between the
	// command acknowledgment and the first live frame.
	topic := protocol.Topic{Kind: "conversation", Data: id}
	stream, err := c.node.Subscribe(live, c.caller, topic)
	if err != nil {
		return err
	}
	defer func() {
		if stream != nil {
			_ = stream.Close()
		}
	}()
	message := protocol.DefaultConversationInput()
	message.Text = req.Text
	out, err = c.command(live, "submit_turn", &protocol.CommandSubmitTurnPayload{Session: id, ExpectedRevision: session.Revision, Message: message})
	if err != nil {
		return err
	}
	turn, ok := payload[protocol.QueuedTurn](out.Data)
	if out.Kind != "queued_turn" || !ok || turn.Session != id || turn.ID == (protocol.TurnID{}) {
		return errors.New("native: unexpected turn response")
	}

	feed := newFeed(c.node.ID(), id, turn.ID, func(event runtime.Event) error {
		if live.Err() != nil {
			return context.Cause(live)
		}
		return emit(event)
	})
	for live.Err() == nil {
		var update protocol.Update
		update, err = stream.Next(live)
		if err != nil {
			break
		}
		if live.Err() != nil {
			break
		}
		if update.Kind == "reset_required" {
			_ = stream.Close()
			stream, err = c.node.Subscribe(live, c.caller, topic)
			if err != nil {
				break
			}
			feed.reset = true
			continue
		}
		var done bool
		done, err = feed.accept(update)
		if done {
			return err
		}
		if err != nil {
			break
		}
	}
	if live.Err() != nil {
		err = context.Cause(live)
	}
	// Retain the authenticated context values, but give stop_turn its own
	// bounded lifetime even after the prompt's deadline.
	stop, release := context.WithTimeout(context.WithoutCancel(live), 5*time.Second)
	defer release()
	if _, stopErr := c.command(stop, "stop_turn", &protocol.CommandStopTurnPayload{Turn: turn.ID}); stopErr != nil {
		return errors.Join(err, fmt.Errorf("native: stop turn %s: %w", turn.ID, stopErr))
	}
	return err
}

func (c *Client) command(ctx context.Context, kind string, data any) (protocol.Output, error) {
	var zero protocol.Output
	if ctx.Err() != nil {
		return zero, context.Cause(ctx)
	}
	req := protocol.NewRequest(c.node.ID(), protocol.Command{Kind: kind, Data: data})
	admission, err := c.node.Dispatch(ctx, c.caller, req)
	if err != nil {
		return zero, err
	}
	var response link.Response
	var ok bool
	select {
	case response, ok = <-admission.Completion:
	case <-ctx.Done():
		if kind != "submit_turn" {
			return zero, context.Cause(ctx)
		}
		// A durable submission can commit after cancellation. Recover its
		// exact turn ID before stopping it. Never submit the message twice.
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case response, ok = <-admission.Completion:
		case <-timer.C:
		}
	}
	if !ok {
		unknown := &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: fmt.Sprintf("native: inspect request %s before retrying", req.ID)}
		return zero, errors.Join(context.Cause(ctx), unknown)
	}
	if response.Fault != nil {
		return zero, response.Fault
	}
	return response.Output, nil
}

// Local commands can return values and decoded frames can contain pointers.
func payload[T any](data any) (T, bool) {
	switch value := data.(type) {
	case T:
		return value, true
	case *T:
		if value != nil {
			return *value, true
		}
	}
	var zero T
	return zero, false
}
