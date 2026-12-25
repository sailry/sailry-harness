package client

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func activityEnvelope(cursor uint64, id protocol.SessionID, revision uint64) protocol.EventEnvelope {
	activity := protocol.DefaultActivitySummary()
	activity.Run = &protocol.ConversationRun{Session: id, Turn: protocol.TurnID{1}, Status: protocol.ConversationStatusRunning, Revision: revision}
	return protocol.EventEnvelope{Node: protocol.NodeID{1}, Cursor: cursor, Event: protocol.Event{Kind: "conversation_changed", Data: protocol.EventConversationChangedPayload{Session: id, Activity: &activity}}}
}

func TestActivitySnapshotSharing(t *testing.T) {
	s := projectionSnapshot(1)
	s.Sessions = []protocol.Session{projectionSession(1, 1), projectionSession(2, 2)}
	a, b := s.Sessions[0].ID, s.Sessions[1].ID
	p := NewProjection(s.Node, 1)
	mustApply(t, p, 1, protocol.Update{Kind: "snapshot", Data: s}, Applied)
	before := p.snapshot
	events := []protocol.EventEnvelope{activityEnvelope(2, a, 1), activityEnvelope(3, b, 1), activityEnvelope(4, a, 2)}
	mustApply(t, p, 1, protocol.Update{Kind: "events", Data: protocol.UpdateEventsPayload{Events: events}}, Applied)
	batch := p.snapshot
	if before.Sessions[0].Activity.Run != nil || before.Sessions[1].Activity.Run != nil || batch.Sessions[0].Activity.Run.Revision != 2 || batch.Sessions[1].Activity.Run.Revision != 1 {
		t.Fatal("batch lost updates or mutated the preceding snapshot")
	}
	mustApply(t, p, 1, protocol.Update{Kind: "event", Data: activityEnvelope(5, a, 2)}, Applied)
	if p.snapshot.Cursor != 5 || &p.snapshot.Sessions[0] != &batch.Sessions[0] {
		t.Error("identical activity must advance the cursor without copying the session list")
	}
	mustApply(t, p, 1, protocol.Update{Kind: "event", Data: activityEnvelope(6, a, 3)}, Applied)
	if p.snapshot.Sessions[0].Activity.Run.Revision != 3 || batch.Sessions[0].Activity.Run.Revision != 2 {
		t.Error("new activity must preserve published data")
	}
}

func BenchmarkProjectionActivity(b *testing.B) {
	for _, changed := range []bool{false, true} {
		name := "repeat"
		if changed {
			name = "batch"
		}
		b.Run(name, func(b *testing.B) {
			s := projectionSnapshot(1)
			for i := range 1000 {
				v := projectionSession(byte(i), uint64(i+1))
				v.ID[1] = byte(i >> 8)
				s.Sessions = append(s.Sessions, v)
			}
			p := NewProjection(s.Node, 1)
			if _, err := p.Apply(1, protocol.Update{Kind: "snapshot", Data: s}); err != nil {
				b.Fatal(err)
			}
			events := make([]protocol.EventEnvelope, 8)
			for i := range events {
				revision := uint64(1)
				if changed {
					revision = uint64(i + 1)
				}
				events[i] = activityEnvelope(0, s.Sessions[500].ID, revision)
			}
			update := protocol.Update{Kind: "events", Data: protocol.UpdateEventsPayload{Events: events}}
			b.ReportAllocs()
			for b.Loop() {
				for i := range events {
					events[i].Cursor = p.snapshot.Cursor + uint64(i+1)
				}
				if got, err := p.Apply(1, update); err != nil || got != Applied {
					b.Fatal(got, err)
				}
			}
		})
	}
}
