package client

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A successful Link inspection may have used a different path than an old
// subscription. Only reads still blocked after the change need attention. No
// heartbeat, command, transfer or shared connection is involved in this check.
// All fields are guarded by retryMu.
type networkRecovery struct {
	reads       map[*networkRead]bool
	timer       *time.Timer
	next        time.Time
	nodePending bool // covers the interval between applying an update and the next read
}

type networkRead struct {
	interrupt context.CancelFunc
	probe     func()
	done      chan struct{}
}

// NetworkChanged wakes reconnect waits like Retry and additionally checks
// silent subscriptions. It never waits for a route or takes lifecycle. A burst
// cannot move the deadline out or interrupt a read which has since progressed.
func (client *Client) NetworkChanged() {
	client.retryMu.Lock()
	defer client.retryMu.Unlock()
	if client.closing.Err() != nil {
		return
	}
	client.retryLocked()
	n := &client.network
	n.nodePending = true
	for read := range n.reads {
		n.reads[read] = true
	}
	if len(n.reads) != 0 {
		client.scheduleNetworkCheck()
	}
}

// retryMu is held. Repeated foreground signals have a trailing check, but
// can't continuously replace idle streams or postpone an outstanding one.
func (client *Client) scheduleNetworkCheck() {
	n := &client.network
	if n.timer == nil {
		n.timer = time.AfterFunc(max(time.Second, time.Until(n.next)), client.checkNetworkReads)
	}
}

func (client *Client) checkNetworkReads() {
	client.retryMu.Lock()
	defer client.retryMu.Unlock()
	n := &client.network
	n.timer = nil
	n.next = time.Now().Add(5 * time.Second)
	if client.closing.Err() != nil {
		return
	}
	for read, pending := range n.reads {
		if !pending {
			continue
		}
		delete(n.reads, read)
		if read.probe == nil {
			read.interrupt()
			continue
		}
		read.done = make(chan struct{})
		go func() {
			defer close(read.done)
			read.probe()
			read.interrupt()
		}()
	}
}

func (client *Client) stopNetworkChecks() {
	client.retryMu.Lock()
	defer client.retryMu.Unlock()
	if timer := client.network.timer; timer != nil {
		timer.Stop()
	}
}

var errNetworkChanged = fault(protocol.ErrorCodeUnavailable, "subscription path changed")

// nextUpdate only interrupts an outstanding Next, not its owner. A node probe
// may stage a replacement before that interruption, but never publishes it.
// If the original read wins it cancels and joins the probe before returning.
func (client *Client) nextUpdate(ctx context.Context, stream link.Subscription, probe func(context.Context)) (protocol.Update, error) {
	readCtx, cancel := context.WithCancel(ctx)
	read := &networkRead{interrupt: cancel}
	if probe != nil {
		read.probe = func() { probe(readCtx) }
	}
	client.retryMu.Lock()
	if client.network.reads == nil {
		client.network.reads = make(map[*networkRead]bool)
	}
	pending := probe != nil && client.network.nodePending && client.closing.Err() == nil
	client.network.reads[read] = pending
	if pending {
		client.scheduleNetworkCheck()
	}
	client.retryMu.Unlock()

	update, err := stream.Next(readCtx)
	client.retryMu.Lock()
	_, active := client.network.reads[read]
	delete(client.network.reads, read)
	if probe != nil {
		client.network.nodePending = false
	}
	client.retryMu.Unlock()
	cancel()
	if read.done != nil {
		<-read.done
	}
	if !active && ctx.Err() == nil && interruptedRead(err) {
		return protocol.Update{}, errNetworkChanged
	}
	return update, err
}

// Cancellation may be surfaced as a wire-level Unavailable. Never turn a
// permission or validation error into a retry when a timeout races a reply.
func interruptedRead(err error) bool {
	return err != nil && (transient(err) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || faultCode(err) == protocol.ErrorCodeCancelled)
}

// nextObservation stages the first reply while the original path is still
// usable. Only observe can adopt it, and only after the old Next has joined.
func (client *Client) nextObservation(ctx context.Context, stream link.Subscription) (protocol.Update, *observation, error) {
	var candidate link.Subscription
	var initial protocol.Update
	var resuming bool
	var probeErr error
	var deadline time.Time
	update, err := client.nextUpdate(ctx, stream, func(read context.Context) {
		deadline = time.Now().Add(initialObservationTimeout)
		attempt, cancel := context.WithDeadline(read, deadline)
		defer cancel()
		// A busy dial slot or transient refusal is not proof that the old
		// stream died. Keep reading it during bounded, sequential attempts.
		for delay := 250 * time.Millisecond; attempt.Err() == nil; delay = min(delay*2, 3*time.Second) {
			candidate, resuming, probeErr = client.subscribeNode(attempt)
			if probeErr == nil {
				initial, probeErr = candidate.Next(attempt)
			}
			if probeErr == nil || !transient(probeErr) {
				break
			}
			if candidate != nil {
				_ = candidate.Close()
				candidate = nil
			}
			select {
			case <-attempt.Done():
			case <-time.After(delay):
			}
		}
		if attempt.Err() != nil && (probeErr == nil || interruptedRead(probeErr)) {
			probeErr = fault(protocol.ErrorCodeUnavailable, "observation handoff interrupted")
		}
	})
	if probeErr != nil && faultCode(probeErr) == protocol.ErrorCodePermissionDenied {
		err = probeErr
	}
	if err != errNetworkChanged || probeErr != nil || ctx.Err() != nil {
		if candidate != nil {
			_ = candidate.Close()
		}
		if err == errNetworkChanged {
			err = probeErr
			if ctx.Err() != nil {
				err = ctx.Err()
			}
		}
		return update, nil, err
	}
	attempt, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	replacement, err := client.acceptObservation(attempt, candidate, resuming, initial)
	if attempt.Err() != nil && ctx.Err() == nil && interruptedRead(err) {
		err = fault(protocol.ErrorCodeUnavailable, "observation handoff timed out")
	}
	return protocol.Update{}, replacement, err
}
