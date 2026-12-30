package client

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const topicMaxPendingUpdates = 256

// topicView is one delivery from a generic module topic subscription.
// Updates arrive in exact subscription order; Reset tells the reader that a
// new subscription (or backpressure recovery) started over.
type topicView struct {
	Updates    []protocol.Update `json:"updates,omitempty"`
	Reset      bool              `json:"reset,omitempty"`
	Connected  bool              `json:"connected"`
	Recovering bool              `json:"recovering"`
	Error      *protocol.Fault   `json:"error"`
}

// watchTopicView follows any Node topic stream. It reconnects on transient
// faults or reset_required, batches updates in FIFO order for pull-based
// readers, and applies bounded backpressure if the reader stalls.
func (client *Client) watchTopicView(ctx context.Context, topic protocol.Topic) *Observer {
	observer := newObserver(ctx)
	var state topicView
	var pending []protocol.Update
	reset := true
	var resume chan struct{}
	end := observer.ending(func() any {
		view := state
		if len(pending) > 0 {
			view.Updates = pending
			pending = nil
		}
		if reset {
			view.Reset = true
			reset = false
		}
		if resume != nil {
			close(resume)
			resume = nil
		}
		return view
	})
	observer.run(func() {
		scoped, release := client.interruptible(observer.ctx)
		defer release()
		err := client.reconnecting(scoped, func() (bool, error) {
			observer.mu.Lock()
			pending = nil
			reset = true
			taken := resume
			observer.mu.Unlock()
			if taken != nil {
				select {
				case <-taken:
				case <-scoped.Done():
					return false, nil
				}
			}
			stream, err := client.transport.Subscribe(scoped, topic)
			progressed := false
			for err == nil {
				var update protocol.Update
				if update, err = client.nextTopic(scoped, stream, topic.Kind); err != nil {
					break
				}
				observer.mu.Lock()
				if update.Kind == "reset_required" {
					pending = nil
					reset = true
					observer.mu.Unlock()
					break
				}
				if len(pending) >= topicMaxPendingUpdates {
					pending = nil
					reset = true
					if resume == nil {
						resume = make(chan struct{})
					}
					observer.mu.Unlock()
					break
				}
				pending = append(pending, update)
				state = topicView{Connected: true}
				observer.mu.Unlock()
				progressed = true
				observer.notify()
			}
			if stream != nil {
				_ = stream.Close()
			}
			if errors.Is(err, io.EOF) {
				return progressed, io.EOF
			}
			// Publish permanent faults only through end below. Notifying here
			// too lets a reader consume the final view before it is marked final.
			if scoped.Err() == nil && (err == nil || transient(err)) {
				observer.mu.Lock()
				state.Connected, state.Recovering, state.Error = false, true, observerFault(err)
				observer.mu.Unlock()
				observer.notify()
			}
			return progressed, err
		})
		observer.mu.Lock()
		state.Connected, state.Recovering = false, false
		if err != nil && !errors.Is(err, io.EOF) {
			state.Error = observerFault(err)
		}
		observer.mu.Unlock()
		end(err)
	})
	return observer
}

// reconnecting runs attempt until it fails with anything but a transient
// fault, and returns that failure, or nil once ctx ends. Attempts are 250 ms
// apart, doubling to 5 s; one that made progress or a Retry starts over at 250 ms.
func (client *Client) reconnecting(ctx context.Context, attempt func() (progressed bool, err error)) error {
	delay := 250 * time.Millisecond
	for {
		wake := client.retried()
		progressed, err := attempt()
		if ctx.Err() != nil {
			return nil
		}
		if err != nil && !transient(err) {
			return err
		}
		if progressed {
			delay = 250 * time.Millisecond
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-wake:
			timer.Stop()
			delay = 250 * time.Millisecond
			continue
		case <-timer.C:
		}
		delay = min(delay*2, 5*time.Second)
	}
}
