package client

import (
	"context"
	"errors"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type observation struct {
	subscription link.Subscription
	context      context.Context
	cancel       context.CancelFunc
	done         chan struct{}
	generation   uint64
}

// Start establishes the initial snapshot before returning to composition.
//
// It returns the first attempt's failure. After Unavailable or Busy (the
// controller or the Node is offline at open) the Client is started all the
// same: the one observation owner retries with the reconnect backoff until ctx
// ends or Close, so a caller that gives up on the error closes the Client.
// Any other failure leaves it unstarted.
func (client *Client) Start(ctx context.Context) error {
	return client.start(ctx, ctx)
}

func (client *Client) start(dialCtx, lifetimeCtx context.Context) error {
	client.lifecycle.Lock()
	if client.closed {
		client.lifecycle.Unlock()
		return fault(protocol.ErrorCodeUnavailable, "Client is closed")
	}
	if client.context != nil {
		client.lifecycle.Unlock()
		return nil
	}
	client.context, client.stop = context.WithCancel(lifetimeCtx)
	scoped, release := client.interruptible(dialCtx)
	watch, err := client.openObservation(scoped)
	release()
	if err != nil {
		client.mu.Lock()
		client.connected, client.err = false, err
		client.mu.Unlock()
	}
	if err != nil && transient(err) && dialCtx.Err() == nil && lifetimeCtx.Err() == nil && client.closing.Err() == nil {
		watch = client.retryObservation()
	}
	if watch == nil {
		client.stop()
		client.context, client.stop = nil, nil
	} else {
		client.watch = watch
		go client.observe(watch)
		client.connectionDone = make(chan struct{})
		go client.observeConnection(client.context, client.connectionDone)
	}
	client.lifecycle.Unlock()
	client.changed()
	return err
}

// Refresh replaces the Node subscription; it never starts a second Node owner.
func (client *Client) Refresh(ctx context.Context) error {
	client.lifecycle.Lock()
	if client.closed || client.context == nil {
		client.lifecycle.Unlock()
		return fault(protocol.ErrorCodeUnavailable, "Client observation is unavailable")
	}
	// A failed attempt to establish the fresh route does not discard an existing
	// valid observation. Its initial read is consumed only after the old owner joins.
	scoped, release := client.interruptible(ctx)
	defer release()
	subscription, err := client.transport.Subscribe(scoped, protocol.Topic{Kind: "node"})
	if err != nil {
		stopped := client.watch == nil
		if !stopped {
			select {
			case <-client.watch.done:
				stopped = true
			default:
			}
		}
		// Explicit recovery must survive a temporary connection failure even
		// when the previous owner ended on a permanent authorization fault.
		// A live owner keeps its subscription and its own recovery policy.
		retrying := stopped && transient(err) && ctx.Err() == nil && client.closing.Err() == nil
		if retrying {
			client.stopObservation()
			client.mu.Lock()
			client.connected, client.err = false, err
			client.mu.Unlock()
			client.watch = client.retryObservation()
			go client.observe(client.watch)
		}
		client.lifecycle.Unlock()
		if retrying {
			client.changed()
		}
		return err
	}
	client.stopObservation()
	watch, err := client.initializeObservation(scoped, subscription, false)
	if err != nil {
		client.mu.Lock()
		client.connected, client.err = false, err
		client.mu.Unlock()
		if transient(err) || ctx.Err() != nil {
			// The old owner has joined, so a new one retries as after any
			// transient loss; only a permanent failure ends observation.
			watch = client.retryObservation()
		}
	}
	if watch != nil {
		client.watch = watch
		go client.observe(watch)
	}
	client.lifecycle.Unlock()
	client.changed()
	return err
}

// retryObservation reuses the single owner's reconnect loop. lifecycle is held.
func (client *Client) retryObservation() *observation {
	watchContext, cancel := context.WithCancel(client.context)
	return &observation{context: watchContext, cancel: cancel, done: make(chan struct{})}
}

// interruptible bounds I/O performed under lifecycle by Close as well as by its
// caller, so Close never waits for the network behind that lock.
func (client *Client) interruptible(ctx context.Context) (context.Context, context.CancelFunc) {
	scoped, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(client.closing, cancel)
	return scoped, func() { stop(); cancel() }
}

func (client *Client) Close() error {
	client.abort()
	client.stopNetworkChecks()
	client.closePluginStatusObservers()
	client.lifecycle.Lock()
	if client.closed {
		client.lifecycle.Unlock()
		return nil
	}
	client.closed = true
	if client.stop != nil {
		client.stop()
	}
	err := client.stopObservation()
	client.closeTopics()
	client.closeForwards()
	client.closeConversations()
	client.closeWorkspaces()
	client.closeCommands()
	if client.connectionDone != nil {
		<-client.connectionDone
	}
	client.mu.Lock()
	client.connected = false
	client.mu.Unlock()
	client.usageCache.clear()
	if client.stopMemory != nil {
		client.stopMemory()
	}
	client.lifecycle.Unlock()
	client.changed()
	return err
}

func (client *Client) observeConnection(ctx context.Context, done chan struct{}) {
	defer close(done)
	_ = client.transport.WatchConnection(ctx, func(info link.ConnectionInfo) {
		client.mu.Lock()
		client.connection = copyValue(info)
		client.mu.Unlock()
		client.changed()
	})
}

// lifecycle is held while replacing or joining the sole observation owner.
func (client *Client) stopObservation() error {
	watch := client.watch
	client.watch = nil
	if watch == nil {
		return nil
	}
	watch.cancel()
	var err error
	if watch.subscription != nil {
		err = watch.subscription.Close()
	}
	<-watch.done
	return err
}

const initialObservationTimeout = 12 * time.Second

// SeedSnapshot installs a cached snapshot before observation connects so the
// first subscription can resume incrementally from its cursor.
func (client *Client) SeedSnapshot(snapshot protocol.Snapshot) error {
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.connected {
		return nil
	}
	return client.project.SeedSnapshot(snapshot)
}

func (client *Client) openObservation(ctx context.Context) (*observation, error) {
	// Bound the entire connect + inspect + subscribe + initial snapshot handshake
	// so stacked transport timeouts cannot stall startup for 30+ seconds.
	attemptCtx, cancel := context.WithTimeout(ctx, initialObservationTimeout)
	defer cancel()
	subscription, resuming, err := client.subscribeNode(attemptCtx)
	var watch *observation
	if err == nil {
		watch, err = client.initializeObservation(attemptCtx, subscription, resuming)
	}
	if attemptCtx.Err() != nil && ctx.Err() == nil && interruptedRead(err) {
		return nil, fault(protocol.ErrorCodeUnavailable, "observation handshake timed out")
	}
	return watch, err
}

func (client *Client) subscribeNode(attemptCtx context.Context) (link.Subscription, bool, error) {
	client.mu.RLock()
	cursor, user, canResume := client.project.ResumeState()
	skipResume := client.noResume
	client.mu.RUnlock()
	var subscription link.Subscription
	var err error
	resuming := false
	if canResume && !skipResume {
		subscription, err = client.transport.Subscribe(attemptCtx, protocol.Topic{
			Kind: "node_resume",
			Data: protocol.NodeResumeTopic{Cursor: cursor, User: user},
		})
		if err == nil {
			resuming = true
		} else {
			code := faultCode(err)
			if code == protocol.ErrorCodeNotConfigured || code == protocol.ErrorCodeInvalidRequest || code == protocol.ErrorCodePermissionDenied {
				client.mu.Lock()
				client.noResume = true
				client.mu.Unlock()
				subscription, err = client.transport.Subscribe(attemptCtx, protocol.Topic{Kind: "node"})
			}
		}
	} else {
		subscription, err = client.transport.Subscribe(attemptCtx, protocol.Topic{Kind: "node"})
	}
	return subscription, resuming, err
}

func (client *Client) initializeObservation(ctx context.Context, subscription link.Subscription, resuming bool) (*observation, error) {
	initialCtx, cancelInitial := context.WithTimeout(ctx, initialObservationTimeout)
	defer cancelInitial()
	update, err := subscription.Next(initialCtx)
	if err != nil {
		subscription.Close()
		if initialCtx.Err() != nil && ctx.Err() == nil && interruptedRead(err) {
			err = fault(protocol.ErrorCodeUnavailable, "initial snapshot timed out")
		}
		return nil, err
	}
	watch, err := client.acceptObservation(initialCtx, subscription, resuming, update)
	if initialCtx.Err() != nil && ctx.Err() == nil && interruptedRead(err) {
		err = fault(protocol.ErrorCodeUnavailable, "initial snapshot timed out")
	}
	return watch, err
}

func (client *Client) acceptObservation(ctx context.Context, subscription link.Subscription, resuming bool, update protocol.Update) (*observation, error) {
	var err error
	client.retryMu.Lock()
	client.network.nodePending = false
	client.retryMu.Unlock()
	client.mu.Lock()
	if client.project.generation == ^uint64(0) {
		client.mu.Unlock()
		subscription.Close()
		return nil, fault(protocol.ErrorCodeInternal, "subscription generation exhausted")
	}
	generation := client.project.generation + 1
	// A resume can return a full snapshot after a restore. Its cursor may
	// precede the cache, so only incremental replies retain the old cursor.
	unchanged := false
	if resuming && update.Kind == "events" {
		err = client.project.ReconnectResume(generation)
		// A foreground handoff at the same cursor must not serialize the
		// full projection to the UI or invalidate its in-memory edits.
		batch, decodeErr := payload[protocol.UpdateEventsPayload](update.Data)
		unchanged = client.connected && client.err == nil && decodeErr == nil && len(batch.Events) == 0
	} else {
		err = client.project.Reconnect(generation)
	}
	client.mu.Unlock()
	if err == nil && !unchanged {
		_, err = client.apply(ctx, generation, update)
	}
	if err != nil {
		subscription.Close()
		return nil, err
	}
	watchContext, cancel := context.WithCancel(client.context)
	client.resumeTopics()
	return &observation{subscription: subscription, context: watchContext, cancel: cancel, done: make(chan struct{}), generation: generation}, nil
}

func (client *Client) apply(ctx context.Context, generation uint64, update protocol.Update) (Apply, error) {
	client.mu.Lock()
	applied, err := client.project.Apply(generation, update)
	// A rejected or recovering update may have reduced part of the projection.
	if applied != Ignored || err != nil {
		client.revision++
	}
	client.mu.Unlock()
	if err != nil {
		return applied, err
	}
	if applied == Recover {
		// No Next is outstanding during gap repair. A lost read here must
		// also return control to the single reconnect owner.
		repair, cancel := context.WithTimeout(ctx, initialObservationTimeout)
		defer cancel()
		output, err := client.read(repair, protocol.Command{Kind: "snapshot"})
		if err != nil {
			if repair.Err() != nil && ctx.Err() == nil && interruptedRead(err) {
				err = fault(protocol.ErrorCodeUnavailable, "snapshot recovery timed out")
			}
			return applied, err
		}
		if output.Kind != "snapshot" {
			return applied, fault(protocol.ErrorCodeInternal, "snapshot response expected")
		}
		client.mu.Lock()
		applied, err = client.project.Apply(generation, protocol.Update{Kind: "snapshot", Data: output.Data})
		if applied != Ignored || err != nil {
			client.revision++
		}
		client.mu.Unlock()
		if err != nil {
			return applied, err
		}
	}
	if applied != Ignored {
		client.mu.Lock()
		if client.project.snapshot != nil {
			client.feed.observe(*client.project.snapshot)
		}
		client.connected, client.err = true, nil
		client.mu.Unlock()
		client.reconcileConversations()
	}
	return applied, nil
}

// observe owns one observation until it stops or fails permanently. Without a
// subscription it starts by reconnecting.
func (client *Client) observe(watch *observation) {
	subscription, generation := watch.subscription, watch.generation
	defer close(watch.done)
	defer func() {
		if subscription != nil {
			subscription.Close()
		}
		client.mu.Lock()
		client.connected = false
		client.mu.Unlock()
		client.usageCache.clear()
	}()
	delay := 250 * time.Millisecond
	wake := client.retried()
	for {
		var err error
		if subscription == nil {
			timer := time.NewTimer(delay)
			select {
			case <-watch.context.Done():
				timer.Stop()
				return
			case <-wake:
				timer.Stop()
				delay = 250 * time.Millisecond
			case <-timer.C:
				delay = min(delay*2, 3*time.Second)
			}
			wake = client.retried()
			var reconnected *observation
			if reconnected, err = client.openObservation(watch.context); err == nil {
				// Retain this observation's cancellation and completion ownership.
				reconnected.cancel()
				subscription, generation = reconnected.subscription, reconnected.generation
				delay = 250 * time.Millisecond
				client.changed()
				continue
			}
			if errors.Is(err, context.Canceled) {
				return
			}
		} else {
			wake = client.retried()
			var update protocol.Update
			var replacement *observation
			update, replacement, err = client.nextObservation(watch.context, subscription)
			if replacement != nil {
				_ = subscription.Close()
				replacement.cancel()
				subscription, generation = replacement.subscription, replacement.generation
				delay = 250 * time.Millisecond
				client.changed()
				continue
			}
			if err == nil {
				var applied Apply
				if applied, err = client.apply(watch.context, generation, update); err == nil {
					if applied != Ignored {
						delay = 250 * time.Millisecond
						client.changed()
					}
					continue
				}
			}
		}
		if watch.context.Err() != nil {
			return
		}
		client.mu.Lock()
		client.connected = faultCode(err) == protocol.ErrorCodeBusy && client.connected
		connected := client.connected
		client.err = err
		client.mu.Unlock()
		if !connected {
			client.usageCache.clear()
		}
		client.changed()
		if !transient(err) {
			return
		}
		if subscription != nil {
			subscription.Close()
			subscription = nil
		}
	}
}

// Retry ends every current reconnect wait of this Client, so each lost
// observation redials now with its backoff reset. It does not interrupt an
// active subscription; NetworkChanged additionally checks those reads.
func (client *Client) Retry() {
	client.retryMu.Lock()
	defer client.retryMu.Unlock()
	client.retryLocked()
}

func (client *Client) retryLocked() {
	if client.retry != nil {
		close(client.retry)
	}
	client.retry = make(chan struct{})
}

// retried returns the channel the next Retry closes. Reconnect loops take it
// before an attempt, so a Retry during that attempt also ends the next wait.
func (client *Client) retried() <-chan struct{} {
	client.retryMu.Lock()
	defer client.retryMu.Unlock()
	if client.retry == nil {
		client.retry = make(chan struct{})
	}
	return client.retry
}

func transient(err error) bool {
	code := faultCode(err)
	return code == protocol.ErrorCodeUnavailable || code == protocol.ErrorCodeBusy
}
