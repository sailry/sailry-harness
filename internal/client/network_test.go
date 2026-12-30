package client

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNetworkChangeResumesSilentObservation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		initial := projectionSnapshot(1)
		initial.User = &protocol.User{ID: protocol.UserID{7}}
		first := testSubscription(initial)
		second := &clientSubscription{updates: make(chan protocol.Update, 2), closed: make(chan struct{})}
		second.updates <- protocol.Update{Kind: "events", Data: protocol.UpdateEventsPayload{Events: []protocol.EventEnvelope{
			{Node: initial.Node, Cursor: 2, Event: protocol.Event{Kind: "cursor"}},
		}}}
		transport := &resumeTestTransport{node: initial.Node, onSubscribe: func(topic protocol.Topic) (link.Subscription, error) {
			switch topic.Kind {
			case "node":
				return first, nil
			case "node_resume":
				resume := topic.Data.(protocol.NodeResumeTopic)
				if resume.Cursor != 1 || resume.User == nil || *resume.User != initial.User.ID {
					t.Error("resume lost the cursor or user")
				}
				return second, nil
			default:
				return nil, fault(protocol.ErrorCodeInvalidRequest, "unexpected subscription")
			}
		}}
		c := New(transport)
		defer c.Close()
		if err := c.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		c.Retry()
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(transport.topics) != 1 || !c.Connected() {
			t.Fatal("Retry replaced a live subscription")
		}
		for range 50 {
			c.NetworkChanged()
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if !c.Connected() || c.Snapshot().Cursor != 2 {
			t.Fatalf("blocked stream did not recover: %v cursor=%d", c.Err(), c.Snapshot().Cursor)
		}
		select {
		case <-first.closed:
		default:
			t.Fatal("old subscription not released")
		}
		first.updates <- projectionEvent(3, "cursor", nil)
		synctest.Wait()
		if c.Snapshot().Cursor != 2 {
			t.Fatal("retired subscription advanced projection")
		}
		second.updates <- projectionEvent(3, "cursor", nil)
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(transport.topics) != 2 || c.Snapshot().Cursor != 3 {
			t.Fatalf("expected one handoff, got %d subscriptions, cursor=%d", len(transport.topics), c.Snapshot().Cursor)
		}
	})
}

func TestNetworkChangeStagedHandoff(t *testing.T) {
	for _, outcome := range []string{"progress", "timeout", "close", "unchanged", "revoked"} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				first := testSubscription(projectionSnapshot(1))
				candidate := &clientSubscription{updates: make(chan protocol.Update, 1), failures: make(chan error, 1), closed: make(chan struct{})}
				attempts := 0
				transport := &resumeTestTransport{node: protocol.NodeID{1}, onSubscribe: func(topic protocol.Topic) (link.Subscription, error) {
					attempts++
					if attempts == 1 {
						return first, nil
					}
					if topic.Kind != "node_resume" {
						t.Errorf("unexpected full sync: %s", topic.Kind)
					}
					if attempts == 2 {
						return candidate, nil
					}
					return testSubscription(projectionSnapshot(3)), nil
				}}
				c := New(transport)
				defer c.Close()
				if err := c.Start(t.Context()); err != nil {
					t.Fatal(err)
				}
				before := c.Revision()
				// A change just after Start must not be lost before Next begins.
				c.NetworkChanged()
				time.Sleep(2 * time.Second)
				synctest.Wait()
				if attempts != 2 || !c.Connected() {
					t.Fatalf("candidate not staged: %d attempts, err=%v", attempts, c.Err())
				}
				select {
				case <-first.closed:
					t.Fatal("released old stream before replacement could answer")
				default:
				}
				switch outcome {
				case "progress":
					first.updates <- projectionEvent(2, "cursor", nil)
				case "close":
					start := time.Now()
					if err := c.Close(); err != nil || time.Since(start) != 0 {
						t.Fatalf("Close waited for a network deadline: %v", err)
					}
					c.NetworkChanged()
				case "revoked":
					candidate.failures <- fault(protocol.ErrorCodePermissionDenied, "revoked")
				case "unchanged":
					candidate.updates <- protocol.Update{Kind: "events", Data: protocol.UpdateEventsPayload{}}
				}
				time.Sleep(13 * time.Second)
				synctest.Wait()
				if outcome != "unchanged" {
					select {
					case <-candidate.closed:
					default:
						t.Fatal("abandoned stream not released")
					}
				}
				switch outcome {
				case "progress":
					if attempts != 2 || !c.Connected() || c.Snapshot().Cursor != 2 {
						t.Fatal("a healthy original stream lost to a stalled probe")
					}
				case "timeout":
					if attempts != 3 || !c.Connected() || c.Snapshot().Cursor != 3 {
						t.Fatalf("probe timeout stranded the owner: %v, attempts=%d", c.Err(), attempts)
					}
				case "close":
					if attempts != 2 || c.Connected() {
						t.Fatal("closed client resumed")
					}
				case "revoked":
					if attempts != 2 || c.Connected() || faultCode(c.Err()) != protocol.ErrorCodePermissionDenied {
						t.Fatalf("denied handoff did not stop: %v", c.Err())
					}
				case "unchanged":
					if attempts != 2 || !c.Connected() || c.Revision() != before {
						t.Fatal("empty resume forced a full snapshot notification")
					}
				}
			})
		})
	}
}

func TestNetworkChangeRepairsConversationIndependently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		snapshot := projectionSnapshot(1)
		session := projectionSession(1, 1)
		snapshot.Sessions = []protocol.Session{session}
		snapshot.Worktrees = []protocol.Worktree{{ID: session.Worktree}}
		transport := &conversationTransport{node: testSubscription(snapshot), opened: make(chan *clientSubscription, 8)}
		c := New(transport)
		defer c.Close()
		if err := c.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			stop, err := c.WatchConversation(t.Context(), session.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer stop()
		}
		synctest.Wait()
		if err := c.LoadOlderConversation(t.Context(), session.ID); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		c.NetworkChanged()
		transport.node.updates <- projectionEvent(2, "cursor", nil)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		state, ok := c.Conversation(session.ID)
		if !ok || !state.Connected || state.Snapshot.Sequence != 12 || len(state.Snapshot.Page.Runs) != 3 || transport.count != 2 {
			t.Fatalf("conversation lost owner or history: connected=%v err=%v attempts=%d", state.Connected, state.Err, transport.count)
		}
		if !c.Connected() || c.Snapshot().Cursor != 2 {
			t.Fatal("conversation recovery replaced a healthy node stream")
		}
		for _, request := range transport.requests {
			if request.Command.Durable() {
				t.Error("recovery submitted a mutation")
			}
		}
	})
}

func TestNetworkChangeKeepsReadingWhileDialBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first := testSubscription(projectionSnapshot(1))
		transport := &resumeTestTransport{node: protocol.NodeID{1}, onSubscribe: func(topic protocol.Topic) (link.Subscription, error) {
			if topic.Kind == "node" {
				return first, nil
			}
			return nil, fault(protocol.ErrorCodeBusy, "busy")
		}}
		c := New(transport)
		defer c.Close()
		if err := c.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		c.NetworkChanged()
		time.Sleep(1100 * time.Millisecond)
		first.updates <- projectionEvent(2, "cursor", nil)
		time.Sleep(time.Minute)
		synctest.Wait()
		if !c.Connected() || c.Snapshot().Cursor != 2 || len(transport.topics) != 2 {
			t.Fatalf("transient handoff disrupted a healthy route: %v", c.Err())
		}
	})
}

func TestNetworkChangeBoundsFirstConversationFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		attempts := 0
		transport := &resumeTestTransport{node: protocol.NodeID{1}, onSubscribe: func(topic protocol.Topic) (link.Subscription, error) {
			attempts++
			stream := &clientSubscription{updates: make(chan protocol.Update, 1), closed: make(chan struct{})}
			if attempts != 2 {
				stream.updates <- protocol.Update{Kind: "conversation_snapshot", Data: conversationFixture()}
			}
			return stream, nil
		}}
		c := New(transport)
		defer c.Close()
		session := protocol.SessionID{1}
		stop, err := c.WatchConversation(t.Context(), session, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		synctest.Wait()
		c.NetworkChanged()
		time.Sleep(time.Minute)
		synctest.Wait()
		state, ok := c.Conversation(session)
		if !ok || !state.Connected || attempts != 3 {
			t.Fatalf("silent first conversation frame stalled recovery or idle stream churned: %v attempts=%d", state.Err, attempts)
		}
	})
}

func TestNetworkChangeRepairsBlockedTopic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first := &clientSubscription{updates: make(chan protocol.Update), closed: make(chan struct{})}
		second := &clientSubscription{updates: make(chan protocol.Update, 1), closed: make(chan struct{})}
		second.updates <- protocol.Update{Kind: "connections"}
		next := first
		transport := &resumeTestTransport{node: protocol.NodeID{1}, onSubscribe: func(protocol.Topic) (link.Subscription, error) {
			current := next
			next = second
			return current, nil
		}}
		c := New(transport)
		defer c.Close()
		stream, err := c.Subscribe(t.Context(), protocol.Topic{Kind: "connections"})
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := stream.Next(t.Context()); done <- err }()
		synctest.Wait()
		c.NetworkChanged()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		select {
		case err := <-done:
			if err != nil || len(transport.topics) != 2 {
				t.Fatalf("topic read not recovered: %v", err)
			}
		default:
			t.Error("topic still blocked on an old stream")
		}
	})
}

func TestNetworkChangeLeavesLoginAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		login := &clientSubscription{updates: make(chan protocol.Update, 1), closed: make(chan struct{})}
		transport := &resumeTestTransport{node: protocol.NodeID{1}, onSubscribe: func(protocol.Topic) (link.Subscription, error) { return login, nil }}
		c := New(transport)
		defer c.Close()
		stream, err := c.Subscribe(t.Context(), protocol.Topic{Kind: "connector_login"})
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := stream.Next(context.Background()); done <- err }()
		synctest.Wait()
		c.NetworkChanged()
		time.Sleep(time.Minute)
		login.updates <- protocol.Update{Kind: "connector_login"}
		if err := <-done; err != nil || len(transport.topics) != 1 {
			t.Fatalf("network change interrupted login: %v", err)
		}
	})
}

func TestNetworkChangeKeepsProgressAndPermanentFaults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first := testSubscription(projectionSnapshot(1))
		first.failures = make(chan error, 1)
		transport := &clientTransport{subscriptions: []*clientSubscription{first, testSubscription(projectionSnapshot(10))}}
		c := New(transport)
		defer c.Close()
		if err := c.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		c.NetworkChanged()
		first.updates <- projectionEvent(2, "cursor", nil)
		time.Sleep(time.Minute)
		synctest.Wait()
		if !c.Connected() || c.Snapshot().Cursor != 2 {
			t.Fatal("new traffic proved the original subscription healthy")
		}
		first.failures <- fault(protocol.ErrorCodePermissionDenied, "revoked")
		synctest.Wait()
		c.NetworkChanged()
		time.Sleep(time.Minute)
		synctest.Wait()
		if c.Connected() || faultCode(c.Err()) != protocol.ErrorCodePermissionDenied || len(transport.subscriptions) != 1 {
			t.Fatalf("network notification revived a revoked watch: %v", c.Err())
		}
	})
}
