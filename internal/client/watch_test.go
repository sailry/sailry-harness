package client

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"maps"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

type clientSubscription struct {
	updates  chan protocol.Update
	failures chan error
	closed   chan struct{}
	once     sync.Once
	failure  error
}

func testSubscription(initial protocol.Snapshot) *clientSubscription {
	subscription := &clientSubscription{updates: make(chan protocol.Update, 8), closed: make(chan struct{})}
	subscription.updates <- protocol.Update{Kind: "snapshot", Data: initial}
	return subscription
}

func (subscription *clientSubscription) Next(ctx context.Context) (protocol.Update, error) {
	if subscription.failure != nil {
		return protocol.Update{}, subscription.failure
	}
	select {
	case update := <-subscription.updates:
		return update, nil
	case err := <-subscription.failures:
		return protocol.Update{}, err
	case <-ctx.Done():
		return protocol.Update{}, ctx.Err()
	case <-subscription.closed:
		return protocol.Update{}, context.Canceled
	}
}

func (subscription *clientSubscription) Close() error {
	subscription.once.Do(func() { close(subscription.closed) })
	return nil
}

type clientTransport struct {
	open          func(context.Context, protocol.StreamID) (link.Stream, error)
	mu            sync.Mutex
	requests      []protocol.Request
	subscriptions []*clientSubscription
	snapshot      protocol.Snapshot
	dispatch      func(protocol.Request) (link.Admission, error)
}

func (transport *clientTransport) Target() protocol.NodeID { return protocol.NodeID{1} }
func (transport *clientTransport) WatchConnection(ctx context.Context, changed func(link.ConnectionInfo)) error {
	return link.NewLocal(transport.Target(), transport.Target(), nil).WatchConnection(ctx, changed)
}

func (transport *clientTransport) Dispatch(_ context.Context, request protocol.Request) (link.Admission, error) {
	transport.mu.Lock()
	transport.requests = append(transport.requests, request)
	dispatch := transport.dispatch
	snapshot := transport.snapshot
	transport.mu.Unlock()
	if dispatch != nil {
		return dispatch(request)
	}
	completion := make(chan link.Response, 1)
	completion <- link.Response{Output: protocol.Output{Kind: "snapshot", Data: snapshot}}
	return link.Admission{Receipt: protocol.Receipt{ID: request.ID, Durable: request.Command.Durable()}, Completion: completion}, nil
}

func (transport *clientTransport) Subscribe(_ context.Context, topic protocol.Topic) (link.Subscription, error) {
	transport.mu.Lock()
	defer transport.mu.Unlock()
	if topic.Kind != "node" {
		return nil, fault(protocol.ErrorCodeInvalidRequest, "Node topic expected")
	}
	if len(transport.subscriptions) == 0 {
		return nil, fault(protocol.ErrorCodeUnavailable, "no fixture subscription")
	}
	subscription := transport.subscriptions[0]
	transport.subscriptions = transport.subscriptions[1:]
	return subscription, nil
}

func waitForCursor(t *testing.T, controller *Client, changes <-chan struct{}, cursor uint64) {
	t.Helper()
	for controller.Snapshot().Cursor != cursor {
		<-changes
		if err := controller.Err(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRecoverAfterReset(t *testing.T) {
	t.Parallel()
	t.Run("conversation_watch_history_and_removal", testConversationWatchRecovery)
	t.Run("watch_reset_gap_refresh_and_copy", func(t *testing.T) {
		initial := projectionSnapshot(0)
		session := projectionSession(1, 1)
		session.Config.Options = map[string]map[string]json.RawMessage{"fixture": {"option": json.RawMessage(`{"value":1}`)}}
		initial.Sessions = []protocol.Session{session}
		initial.Worktrees = []protocol.Worktree{{ID: session.Worktree}}
		first := testSubscription(initial)
		second := testSubscription(projectionSnapshot(2))
		transport := &clientTransport{subscriptions: []*clientSubscription{first, second}, snapshot: projectionSnapshot(3)}
		controller := New(transport)
		t.Cleanup(func() {
			if err := controller.Close(); err != nil {
				t.Error(err)
			}
		})
		changes := make(chan struct{}, 16)
		unsubscribe := controller.OnChange(func() {
			select {
			case changes <- struct{}{}:
			default:
			}
		})
		defer unsubscribe()
		if err := controller.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !controller.Connected() {
			t.Fatal("Client did not establish its initial snapshot")
		}
		read := controller.Snapshot()
		read.Sessions[0].Config.Options["fixture"]["option"][0] = 'x'
		if !json.Valid(controller.Snapshot().Sessions[0].Config.Options["fixture"]["option"]) {
			t.Fatal("nested snapshot read changed shared state")
		}
		first.updates <- projectionEvent(1, "defaults_changed", protocol.Defaults{Revision: 1})
		waitForCursor(t, controller, changes, 1)
		first.updates <- protocol.Update{Kind: "reset_required"}
		waitForCursor(t, controller, changes, 3)
		transport.mu.Lock()
		requestCount := len(transport.requests)
		requestKind := ""
		if requestCount > 0 {
			requestKind = transport.requests[0].Command.Kind
		}
		transport.mu.Unlock()
		if requestCount != 1 || requestKind != "snapshot" {
			t.Fatal("reset did not perform exactly one snapshot read")
		}
		// Sync replaces the subscription generation and accepts a restored cursor.
		if err := controller.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
		if controller.Snapshot().Cursor != 2 {
			t.Fatal("refresh did not use its new initial snapshot")
		}
		first.updates <- projectionEvent(99, "defaults_changed", protocol.Defaults{Revision: 99})
		second.updates <- projectionEvent(3, "defaults_changed", protocol.Defaults{Revision: 4})
		waitForCursor(t, controller, changes, 3)
		if controller.Snapshot().Defaults.Revision != 4 {
			t.Fatal("retired subscription changed the new projection")
		}
		transport.mu.Lock()
		transport.snapshot = projectionSnapshot(5)
		transport.mu.Unlock()
		second.updates <- projectionEvent(5, "defaults_changed", protocol.Defaults{Revision: 5})
		waitForCursor(t, controller, changes, 5)
		if err := controller.Close(); err != nil {
			t.Fatal(err)
		}
		if controller.Connected() {
			t.Fatal("closed Client remained connected")
		}
	})
	t.Run("refresh_failure_keeps_an_observation_owner", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			lost := &clientSubscription{closed: make(chan struct{}), failure: fault(protocol.ErrorCodeUnavailable, "link dropped")}
			restored := testSubscription(projectionSnapshot(2))
			transport := &clientTransport{subscriptions: []*clientSubscription{testSubscription(projectionSnapshot(0)), lost, restored}}
			controller := New(transport)
			if err := controller.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			// The first read of the replacement fails after the old owner joined.
			if err := controller.Refresh(t.Context()); faultCode(err) != protocol.ErrorCodeUnavailable || controller.Connected() || controller.Revision() != 1 {
				t.Fatalf("failed refresh = %v, connected %v, revision %d", err, controller.Connected(), controller.Revision())
			}
			time.Sleep(250 * time.Millisecond)
			synctest.Wait()
			if !controller.Connected() || controller.Err() != nil || controller.Snapshot().Cursor != 2 || controller.Revision() != 2 {
				t.Fatalf("failed refresh was not retried: %v, revision %d", controller.Err(), controller.Revision())
			}
			// A replacement that cannot be opened leaves the current owner in place.
			if err := controller.Refresh(t.Context()); faultCode(err) != protocol.ErrorCodeUnavailable || !controller.Connected() {
				t.Fatalf("unopened refresh = %v, connected %v", err, controller.Connected())
			}
			restored.updates <- projectionEvent(3, "defaults_changed", protocol.Defaults{Revision: 3})
			synctest.Wait()
			if controller.Snapshot().Cursor != 3 || controller.Revision() != 3 {
				t.Fatal("unopened refresh retired the current observation")
			}
			// A permanent failure ends observation, as it does while observing.
			transport.mu.Lock()
			transport.subscriptions = []*clientSubscription{{closed: make(chan struct{}), failure: fault(protocol.ErrorCodePermissionDenied, "peer revoked access")}, testSubscription(projectionSnapshot(9))}
			transport.mu.Unlock()
			if err := controller.Refresh(t.Context()); faultCode(err) != protocol.ErrorCodePermissionDenied {
				t.Fatalf("revoked refresh = %v", err)
			}
			time.Sleep(time.Minute)
			synctest.Wait()
			// Only projection changes advance the revision, never connection state.
			if controller.Connected() || faultCode(controller.Err()) != protocol.ErrorCodePermissionDenied || controller.Snapshot().Cursor != 3 || controller.Revision() != 3 {
				t.Fatal("permanent refresh failure was retried")
			}
			if err := controller.Close(); err != nil {
				t.Fatal(err)
			}
		})
	})
	t.Run("first_observation_retries", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			// The Node is unreachable when the controller opens.
			transport := &clientTransport{}
			controller := New(transport)
			if err := controller.Start(t.Context()); faultCode(err) != protocol.ErrorCodeUnavailable || controller.Connected() || faultCode(controller.Err()) != protocol.ErrorCodeUnavailable {
				t.Fatalf("offline start = %v, connected %v, error %v", err, controller.Connected(), controller.Err())
			}
			observer, err := controller.Watch(t.Context(), "watch", nil)
			if err != nil {
				t.Fatal(err)
			}
			view := func() (state struct {
				Connected bool            `json:"connected"`
				Error     *protocol.Fault `json:"error"`
			}) {
				t.Helper()
				encoded, err := observer.Next(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(encoded, &state); err != nil {
					t.Fatal(err)
				}
				return state
			}
			synctest.Wait()
			if state := view(); state.Connected || state.Error == nil || state.Error.Code != protocol.ErrorCodeUnavailable {
				t.Fatalf("offline view = %#v", state)
			}
			// A second Start and the view's own start join the one owner.
			if err := controller.Start(t.Context()); err != nil {
				t.Fatalf("second start = %v", err)
			}
			time.Sleep(time.Second)
			synctest.Wait()
			restored := testSubscription(projectionSnapshot(4))
			later := testSubscription(projectionSnapshot(9))
			transport.mu.Lock()
			transport.subscriptions = []*clientSubscription{restored, later}
			transport.mu.Unlock()
			time.Sleep(5 * time.Second)
			synctest.Wait()
			if !controller.Connected() || controller.Err() != nil || controller.Snapshot().Cursor != 4 {
				t.Fatalf("first observation was not retried: connected %v, error %v", controller.Connected(), controller.Err())
			}
			if state := view(); !state.Connected || state.Error != nil {
				t.Fatalf("restored view = %#v", state)
			}
			time.Sleep(time.Minute)
			synctest.Wait()
			transport.mu.Lock()
			unused := len(transport.subscriptions)
			transport.mu.Unlock()
			if unused != 1 || controller.Snapshot().Cursor != 4 {
				t.Fatalf("a second owner observed: %d subscriptions left, cursor %d", unused, controller.Snapshot().Cursor)
			}
			if err := observer.Close(); err != nil {
				t.Fatal(err)
			}
			if err := controller.Close(); err != nil {
				t.Fatal(err)
			}
			<-restored.closed

			// A permanent failure is not retried and leaves no owner behind.
			revoked := &clientSubscription{closed: make(chan struct{}), failure: fault(protocol.ErrorCodePermissionDenied, "peer revoked access")}
			transport = &clientTransport{subscriptions: []*clientSubscription{revoked, testSubscription(projectionSnapshot(2))}}
			controller = New(transport)
			if err := controller.Start(t.Context()); faultCode(err) != protocol.ErrorCodePermissionDenied {
				t.Fatalf("revoked start = %v", err)
			}
			time.Sleep(time.Minute)
			synctest.Wait()
			if controller.Connected() || controller.Snapshot().Cursor != 0 || faultCode(controller.Err()) != protocol.ErrorCodePermissionDenied {
				t.Fatal("permanent first failure was retried")
			}
			if err := controller.Start(t.Context()); err != nil || !controller.Connected() || controller.Err() != nil || controller.Snapshot().Cursor != 2 {
				t.Fatalf("explicit start after restored access = %v, connected %v, error %v", err, controller.Connected(), controller.Err())
			}
			if err := controller.Close(); err != nil {
				t.Fatal(err)
			}
			// Closing during the wait between attempts ends the retry.
			transport = &clientTransport{}
			controller = New(transport)
			if err := controller.Start(t.Context()); faultCode(err) != protocol.ErrorCodeUnavailable {
				t.Fatalf("offline start = %v", err)
			}
			if err := controller.Close(); err != nil {
				t.Fatal(err)
			}
			transport.mu.Lock()
			transport.subscriptions = []*clientSubscription{testSubscription(projectionSnapshot(2))}
			transport.mu.Unlock()
			time.Sleep(time.Minute)
			synctest.Wait()
			if controller.Connected() {
				t.Fatal("a closed Client kept retrying")
			}
		})
	})
	t.Run("close_interrupts_startup", func(t *testing.T) {
		stalled := &clientSubscription{updates: make(chan protocol.Update), closed: make(chan struct{})}
		transport := &clientTransport{subscriptions: []*clientSubscription{stalled}}
		controller := New(transport)
		started := make(chan error, 1)
		go func() { started <- controller.Start(context.Background()) }()
		for pending := 1; pending > 0; runtime.Gosched() {
			transport.mu.Lock()
			pending = len(transport.subscriptions)
			transport.mu.Unlock()
		}
		closed := make(chan error, 1)
		go func() { closed <- controller.Close() }()
		select {
		case err := <-closed:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("Close waited for the initial read")
		}
		if err := <-started; err == nil {
			t.Fatal("startup outlived Close")
		}
		<-stalled.closed
	})
	t.Run("uncertain_outcome_resolved_by_request", func(t *testing.T) {
		stored := protocol.Output{Kind: "notifications_updated"}
		conflict := protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "session changed"}
		unconfirmed := protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "Host update was started but reconnection could not be confirmed"}
		completed := func(value protocol.Result[protocol.Output, protocol.Fault]) *protocol.RequestOutcome {
			return &protocol.RequestOutcome{Kind: "completed", Data: value}
		}
		for _, test := range []struct {
			name     string
			outcome  *protocol.RequestOutcome // nil: the query itself fails
			state    Settled
			code     protocol.ErrorCode // "" for success
			released bool
			opaqueID bool
		}{
			{"applied", completed(protocol.Result[protocol.Output, protocol.Fault]{Ok: &stored}), RequestApplied, "", false, false},
			{"failed", completed(protocol.Result[protocol.Output, protocol.Fault]{Err: &conflict}), RequestFailed, protocol.ErrorCodeConflict, false, false},
			{"recorded as unconfirmed", completed(protocol.Result[protocol.Output, protocol.Fault]{Err: &unconfirmed}), RequestUnknown, protocol.ErrorCodeOutcomeUnknown, true, false},
			{"interrupted by a restart", &protocol.RequestOutcome{Kind: "unknown"}, RequestUnknown, protocol.ErrorCodeOutcomeUnknown, true, false},
			{"no retained record", &protocol.RequestOutcome{Kind: "unrecorded"}, RequestUnknown, protocol.ErrorCodeOutcomeUnknown, true, false},
			{"never admitted", &protocol.RequestOutcome{Kind: "not_admitted"}, RequestAbsent, protocol.ErrorCodeUnavailable, true, false},
			{"legacy missing record", &protocol.RequestOutcome{Kind: "not_admitted"}, RequestUnknown, protocol.ErrorCodeOutcomeUnknown, true, true},
			{"still running", &protocol.RequestOutcome{Kind: "admitted"}, RequestPending, protocol.ErrorCodeOutcomeUnknown, false, false},
			{"forward can be replayed", &protocol.RequestOutcome{Kind: "replayable", Data: &unconfirmed}, RequestReplayable, protocol.ErrorCodeOutcomeUnknown, false, false},
			{"Node unreachable", nil, RequestPending, protocol.ErrorCodeOutcomeUnknown, false, false},
		} {
			// The reply is lost, or the Node answers a duplicate that it will not run again.
			for _, loss := range []string{"lost reply", "duplicate retry"} {
				t.Run(test.name+"/"+loss, func(t *testing.T) {
					transport := &clientTransport{}
					controller := New(transport)
					command := protocol.Command{Kind: "rename_session", Data: &protocol.CommandRenameSessionPayload{Session: protocol.SessionID{1}, Title: "Changed"}}
					if test.state == RequestReplayable {
						command = protocol.Command{Kind: "create_session_at", Data: &protocol.CommandCreateSessionAtPayload{Target: protocol.NodeID{2}}}
					}
					request := controller.Prepare(command)
					if test.opaqueID {
						request.ID = protocol.NewRequestID()
					}
					mutations := 0
					transport.dispatch = func(actual protocol.Request) (link.Admission, error) {
						completion := make(chan link.Response, 1)
						switch {
						case actual.Command.Kind != "inspect_request":
							mutations++
							if loss == "duplicate retry" {
								completion <- link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "request is still running"}}
							}
							close(completion)
						case test.outcome == nil:
							return link.Admission{}, fault(protocol.ErrorCodeUnavailable, "Node is unreachable")
						default:
							completion <- link.Response{Output: protocol.Output{Kind: "request_outcome", Data: protocol.OutputRequestOutcomePayload{ID: request.ID, Outcome: *test.outcome}}}
						}
						return link.Admission{Receipt: protocol.Receipt{ID: actual.ID, Durable: true}, Completion: completion}, nil
					}
					output, err := controller.Settle(context.Background(), request)
					if test.code == "" {
						if err != nil || output.Kind != stored.Kind {
							t.Fatalf("applied request = %#v, %v", output, err)
						}
					} else if faultCode(err) != test.code || Released(err) != test.released || Retained(err) != (test.code == protocol.ErrorCodeOutcomeUnknown && !test.released) {
						t.Fatalf("error = %v, released %t, retained %t", err, Released(err), Retained(err))
					}
					if test.state == RequestUnknown && test.outcome.Kind == "completed" && !strings.Contains(err.Error(), unconfirmed.Message) {
						t.Fatalf("the recorded reason was lost: %v", err)
					}
					if mutations != 1 {
						t.Fatalf("the mutation was sent %d times", mutations)
					}
					if test.outcome != nil {
						resolution, err := controller.Resolve(context.Background(), request)
						if err != nil || resolution.State != test.state {
							t.Fatalf("resolution = %#v, %v", resolution, err)
						}
						// A flow that keeps its request reads the same answer.
						answer, failure := resolution.Result()
						if (failure == nil) != (test.code == "") || failure != nil && faultCode(failure) != test.code || Released(failure) != test.released || (failure == nil) != (answer.Kind == stored.Kind) {
							t.Fatalf("result = %#v, %v, released %t", answer, failure, Released(failure))
						}
					}
				})
			}
		}
	})
	t.Run("captured_request_outcome_without_replay", func(t *testing.T) {
		transport := &clientTransport{}
		controller := New(transport)
		draft := protocol.CommandRenameSessionPayload{Session: protocol.SessionID{1}, ExpectedRevision: 3, Title: "Changed"}
		request := controller.Prepare(protocol.Command{Kind: "rename_session", Data: &draft})
		draft.Title = "Later draft"
		captured, err := payload[protocol.CommandRenameSessionPayload](request.Command.Data)
		if err != nil || captured.Title != "Changed" {
			t.Fatal("prepared request retained mutable draft data")
		}
		body, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		digest := blake3.Sum256(body)
		transport.dispatch = func(actual protocol.Request) (link.Admission, error) {
			completion := make(chan link.Response, 1)
			if actual.Command.Kind == "rename_session" {
				if !reflect.DeepEqual(actual, request) {
					t.Error("Execute changed the prepared request")
				}
				close(completion)
			} else {
				query, err := payload[protocol.CommandInspectRequestPayload](actual.Command.Data)
				if err != nil || query.ID != request.ID || query.Digest != hex.EncodeToString(digest[:]) {
					t.Errorf("wrong reconciliation query: %v, %v", query, err)
				}
				completion <- link.Response{Output: protocol.Output{Kind: "request_outcome", Data: protocol.OutputRequestOutcomePayload{ID: request.ID, Outcome: protocol.RequestOutcome{Kind: "unknown"}}}}
			}
			return link.Admission{Receipt: protocol.Receipt{ID: actual.ID, Durable: true}, Completion: completion}, nil
		}
		if _, err := controller.Execute(context.Background(), request); faultCode(err) != protocol.ErrorCodeOutcomeUnknown {
			t.Fatalf("lost completion: %v", err)
		}
		outcome, err := controller.Outcome(context.Background(), request)
		if err != nil || outcome.Kind != "unknown" {
			t.Fatalf("outcome: %v, %v", outcome, err)
		}
		if len(transport.requests) != 2 || transport.requests[1].Command.Kind != "inspect_request" {
			t.Fatal("reconciliation replayed the mutation")
		}
		request.Target = protocol.NodeID{2}
		if _, err := controller.Execute(context.Background(), request); faultCode(err) != protocol.ErrorCodeWrongTarget {
			t.Fatalf("wrong target: %v", err)
		}
		if len(transport.requests) != 2 {
			t.Fatal("wrong-target request reached the transport")
		}
		if _, err := controller.Outcome(context.Background(), controller.Prepare(protocol.Command{Kind: "snapshot"})); faultCode(err) != protocol.ErrorCodeInvalidRequest {
			t.Fatalf("non-durable outcome: %v", err)
		}
		// An abandoned wait is uncertain only for a request with a stored outcome.
		transport.dispatch = func(actual protocol.Request) (link.Admission, error) {
			return link.Admission{Receipt: protocol.Receipt{ID: actual.ID}, Completion: make(chan link.Response)}, nil
		}
		abandoned, abandon := context.WithCancel(context.Background())
		abandon()
		if _, err := controller.Do(abandoned, protocol.Command{Kind: "snapshot"}); faultCode(err) != protocol.ErrorCodeCancelled {
			t.Fatalf("abandoned read: %v", err)
		}
		request.Target = controller.Target()
		if _, err := controller.Execute(abandoned, request); faultCode(err) != protocol.ErrorCodeOutcomeUnknown {
			t.Fatalf("abandoned mutation: %v", err)
		}
	})
	t.Run("activity_before_invalidations_coalesce", func(t *testing.T) {
		snapshot := projectionSnapshot(0)
		session := projectionSession(1, 1)
		run := protocol.DefaultConversationRun()
		run.Turn, run.Status, run.Sequence = protocol.TurnID{1}, protocol.ConversationStatusRunning, 1
		session.Activity.Run = &run
		snapshot.Sessions = []protocol.Session{session}
		var feed activityFeed
		feed.observe(snapshot)
		waiting := protocol.ActivityWaitingApproval
		snapshot.Cursor = 1
		snapshot.Sessions[0].Activity.Waiting = &waiting
		feed.observe(snapshot)
		snapshot.Cursor = 2
		snapshot.Sessions[0].Activity.Waiting = nil
		feed.observe(snapshot)
		if len(feed.notices) != 1 || feed.notices[0].Kind != "approval" {
			t.Fatal("brief approval attention disappeared before presentation")
		}
		controller := New(&clientTransport{})
		controller.feed = feed
		id := feed.notices[0].ID
		controller.MarkAttentionRead(id)
		if !controller.Notices()[0].Read {
			t.Fatal("controller attention did not become read")
		}
		controller.DismissAttention([]NoticeID{id})
		if len(controller.Notices()) != 0 {
			t.Fatal("dismissed controller attention remained visible")
		}
		if LaneOf(snapshot.Sessions[0]) != LaneRunning {
			t.Fatal("running activity lane was lost")
		}
		snapshot.Sessions[0].Activity.Attention.Unread = true
		completed := run
		completed.Status = protocol.ConversationStatusCompleted
		snapshot.Sessions[0].Activity.Run = &completed
		if LaneOf(snapshot.Sessions[0]) != LaneCompleted {
			t.Fatal("finished-unread lane was lost")
		}
	})
}

func (transport *clientTransport) Open(ctx context.Context, id protocol.StreamID) (link.Stream, error) {
	if transport.open != nil {
		return transport.open(ctx, id)
	}
	return nil, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "fixture stream is unavailable"}
}

func TestObservationSurvivesLostConnection(t *testing.T) {
	t.Run("lost_snapshot_reply_is_retried", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			first := testSubscription(projectionSnapshot(1))
			transport := &clientTransport{subscriptions: []*clientSubscription{first, testSubscription(projectionSnapshot(4))}}
			// The connection drops after the recovery read was sent.
			transport.dispatch = func(request protocol.Request) (link.Admission, error) {
				completion := make(chan link.Response)
				close(completion)
				return link.Admission{Receipt: protocol.Receipt{ID: request.ID}, Completion: completion}, nil
			}
			controller := New(transport)
			defer controller.Close()
			if err := controller.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			first.updates <- protocol.Update{Kind: "reset_required"}
			synctest.Wait()
			if controller.Connected() || faultCode(controller.Err()) != protocol.ErrorCodeUnavailable {
				t.Fatalf("lost snapshot reply = %v, connected %v", controller.Err(), controller.Connected())
			}
			time.Sleep(250 * time.Millisecond)
			synctest.Wait()
			if !controller.Connected() || controller.Err() != nil || controller.Snapshot().Cursor != 4 {
				t.Fatalf("observation did not reconnect: %v, cursor %d", controller.Err(), controller.Snapshot().Cursor)
			}
		})
	})
	t.Run("retry_ends_the_reconnect_wait", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			first := testSubscription(projectionSnapshot(1))
			first.failures = make(chan error, 1)
			transport := &clientTransport{subscriptions: []*clientSubscription{first}}
			controller := New(transport)
			defer controller.Close()
			if err := controller.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			first.failures <- fault(protocol.ErrorCodeUnavailable, "Link connection is unavailable")
			// Failed redials while away raise the backoff to its 5 s ceiling.
			time.Sleep(20 * time.Second)
			synctest.Wait()
			transport.mu.Lock()
			transport.subscriptions = []*clientSubscription{testSubscription(projectionSnapshot(3))}
			transport.mu.Unlock()
			controller.Retry()
			synctest.Wait()
			if !controller.Connected() || controller.Snapshot().Cursor != 3 {
				t.Fatalf("Retry did not redial at once: %v, cursor %d", controller.Err(), controller.Snapshot().Cursor)
			}
		})
	})
}

func TestRefreshRetriesAfterObservationEnded(t *testing.T) {
	for _, failedRefresh := range []bool{false, true} {
		name := "ended_stream"
		if failedRefresh {
			name = "rejected_refresh"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				first := testSubscription(projectionSnapshot(1))
				first.failures = make(chan error, 1)
				transport := &clientTransport{subscriptions: []*clientSubscription{first}}
				controller := New(transport)
				defer controller.Close()
				if err := controller.Start(t.Context()); err != nil {
					t.Fatal(err)
				}
				denied := fault(protocol.ErrorCodePermissionDenied, "peer revoked access")
				if failedRefresh {
					transport.mu.Lock()
					transport.subscriptions = []*clientSubscription{{closed: make(chan struct{}), failure: denied}}
					transport.mu.Unlock()
					if err := controller.Refresh(t.Context()); faultCode(err) != protocol.ErrorCodePermissionDenied {
						t.Fatal(err)
					}
				} else {
					first.failures <- denied
				}
				synctest.Wait()
				if controller.Connected() || faultCode(controller.Err()) != protocol.ErrorCodePermissionDenied {
					t.Fatalf("observation did not terminate on revocation: %v", controller.Err())
				}
				// Authorization was restored, but this explicit recovery cannot
				// open a stream yet. No connection event or caller retry follows.
				if err := controller.Refresh(t.Context()); faultCode(err) != protocol.ErrorCodeUnavailable {
					t.Fatalf("offline recovery = %v", err)
				}
				transport.mu.Lock()
				transport.subscriptions = []*clientSubscription{testSubscription(projectionSnapshot(2)), testSubscription(projectionSnapshot(9))}
				transport.mu.Unlock()
				time.Sleep(250 * time.Millisecond)
				synctest.Wait()
				if !controller.Connected() || controller.Err() != nil || controller.Snapshot().Cursor != 2 {
					t.Fatalf("explicit recovery was lost: connected %v, error %v, cursor %d", controller.Connected(), controller.Err(), controller.Snapshot().Cursor)
				}
				time.Sleep(time.Minute)
				synctest.Wait()
				transport.mu.Lock()
				unused := len(transport.subscriptions)
				transport.mu.Unlock()
				if unused != 1 {
					t.Fatalf("recovery created more than one observation owner: %d subscriptions left", unused)
				}
			})
		})
	}
}

func TestActivityFeedUpdateClearsTaskDetailsSafely(t *testing.T) {
	t.Parallel()
	session := protocol.Session{ID: protocol.SessionID{1}}
	notificationID := protocol.NewNotificationID()
	entry := protocol.NotificationNotice{
		ID: notificationID, Sequence: 1,
		Content: protocol.NotificationDraft{
			Title: "Approval", Kind: protocol.NotificationKindWarning, Session: &session.ID,
			Details: &protocol.NotificationDetails{Kind: "task", Data: protocol.NotificationDetailsTask{Status: protocol.ConversationStatusRunning}},
		},
	}
	var feed activityFeed
	snap := projectionSnapshot(1)
	snap.Sessions = []protocol.Session{session}
	snap.Notifications = []protocol.NotificationNotice{entry}
	feed.observe(snap)
	if len(feed.notices) != 1 || feed.notices[0].Kind != "approval" {
		t.Fatalf("initial task notice = %+v", feed.notices)
	}
	// Updating the same notification with nil Details must recompute Kind and not panic.
	entry.Content.Details = nil
	entry.Read = true
	snap.Cursor = 2
	snap.Notifications = []protocol.NotificationNotice{entry}
	session.Activity = protocol.ActivitySummary{
		Run:     &protocol.ConversationRun{Sequence: 1, Status: protocol.ConversationStatusRunning},
		Waiting: new(protocol.ActivityWaitingApproval),
	}
	snap.Sessions = []protocol.Session{session}
	feed.observe(snap)
	var updated *Notice
	for i := range feed.notices {
		if feed.notices[i].ID.Target.Kind == "notification" && feed.notices[i].ID.Target.Notification == notificationID {
			updated = &feed.notices[i]
			break
		}
	}
	if updated == nil || updated.Kind != "notification" {
		t.Fatalf("updated notice retained stale kind: %+v", feed.notices)
	}
}

func TestObserverCancelDoesNotStopStartedClient(t *testing.T) {
	t.Parallel()
	transport := &clientTransport{subscriptions: []*clientSubscription{testSubscription(projectionSnapshot(1))}}
	controller := New(transport)
	defer controller.Close()
	ctx1, cancel1 := context.WithCancel(t.Context())
	obs1, err := controller.Watch(ctx1, "watch", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := obs1.Next(t.Context()); err != nil {
		t.Fatal(err)
	}
	cancel1()
	_ = obs1.Close()
	if controller.context.Err() != nil {
		t.Fatal("closing first observer stopped shared Client observation")
	}
}

func TestWatchViewCarriesSessionLanes(t *testing.T) {
	t.Parallel()
	snapshot := projectionSnapshot(1)
	running := projectionSession(1, 1)
	running.Config.Mode, running.Config.Permission = protocol.WorkModeCode, protocol.PermissionAsk
	running.Config.Provider = protocol.ProviderID{1}
	snapshot.Sessions = []protocol.Session{running}
	snapshot.Worktrees = []protocol.Worktree{{ID: running.Worktree}}
	transport := &clientTransport{subscriptions: []*clientSubscription{testSubscription(snapshot)}}
	controller := New(transport)
	defer controller.Close()
	observer, err := controller.Watch(t.Context(), "watch", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	want := ProjectActivity(protocol.ActivityCatalog{Sessions: snapshot.Sessions}, nil).SessionLanes
	for {
		encoded, err := observer.Next(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var view struct {
			Connected bool                    `json:"connected"`
			Lanes     map[string]ActivityLane `json:"session_lanes"`
		}
		if err := json.Unmarshal(encoded, &view); err != nil {
			t.Fatal(err)
		}
		if view.Lanes == nil {
			t.Fatalf("view without session lanes: %s", encoded)
		}
		if view.Connected {
			if !maps.Equal(view.Lanes, want) || len(want) != 1 {
				t.Fatalf("session lanes = %v, want %v", view.Lanes, want)
			}
			return
		}
	}
}

func TestSmartPermissionSuppressesTransientApprovalNotice(t *testing.T) {
	t.Parallel()
	var feed activityFeed
	smartSess := projectionSession(1, 1)
	smartSess.Config.Permission = protocol.PermissionSmart
	askSess := projectionSession(2, 1)
	askSess.Config.Permission = protocol.PermissionAsk

	snap := projectionSnapshot(1)
	snap.Sessions = []protocol.Session{smartSess, askSess}
	feed.observe(snap)
	if len(feed.notices) != 0 {
		t.Fatalf("initial primed notices = %+v, want empty", feed.notices)
	}

	// 1. Smart Permission entering ActivityWaitingApproval emits no transient notice;
	// PermissionAsk entering ActivityWaitingApproval still emits an "approval" notice.
	snap.Cursor = 2
	smartSess.Activity = protocol.ActivitySummary{
		Run:     &protocol.ConversationRun{Sequence: 1, Status: protocol.ConversationStatusRunning},
		Waiting: new(protocol.ActivityWaitingApproval),
	}
	askSess.Activity = protocol.ActivitySummary{
		Run:     &protocol.ConversationRun{Sequence: 1, Status: protocol.ConversationStatusRunning},
		Waiting: new(protocol.ActivityWaitingApproval),
	}
	snap.Sessions = []protocol.Session{smartSess, askSess}
	feed.observe(snap)
	if len(feed.notices) != 1 || feed.notices[0].Kind != "approval" || feed.notices[0].Session == nil || *feed.notices[0].Session != askSess.ID {
		t.Fatalf("expected only PermissionAsk approval notice, got %+v", feed.notices)
	}

	// 2. Smart Permission entering ActivityWaitingInput still emits an "input" notice.
	snap.Cursor = 3
	smartSess.Activity = protocol.ActivitySummary{
		Run:     &protocol.ConversationRun{Sequence: 2, Status: protocol.ConversationStatusRunning},
		Waiting: new(protocol.ActivityWaitingInput),
	}
	snap.Sessions = []protocol.Session{smartSess, askSess}
	feed.observe(snap)
	foundSmartQuestion := false
	for _, n := range feed.notices {
		if n.Kind == "input" && n.Session != nil && *n.Session == smartSess.ID {
			foundSmartQuestion = true
			break
		}
	}
	if !foundSmartQuestion {
		t.Fatalf("expected Smart Permission question notice, got %+v", feed.notices)
	}
}
