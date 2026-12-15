package engine

import (
	"context"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestIdleStateHistoryBudget(t *testing.T) {
	r := &Runtime{ctx: t.Context()}
	save := func(id byte, size uint64) protocol.SessionID {
		session := protocol.SessionID{id}
		r.storeState(session, store.AgentState{Session: protocol.Session{ID: session}, HistoryBytes: size})
		return session
	}
	first := save(1, maxIdleHistoryBytes/2)
	r.idleState(first)
	second := save(2, maxIdleHistoryBytes/2)
	r.idleState(second)
	active := save(3, maxIdleHistoryBytes+1)
	if r.cachedState(first).Session.ID != first {
		t.Fatal("state at budget not retained")
	}
	third := save(4, maxIdleHistoryBytes/2)
	r.idleState(third)
	if r.cachedState(second).HistoryBytes != 0 || r.cachedState(first).Session.ID != first || r.cachedState(third).Session.ID != third {
		t.Fatal("idle budget did not keep the most recently used sessions")
	}
	if r.cachedState(active).Session.ID != active {
		t.Fatal("evicted an active history")
	}
	r.idleState(active)
	if r.cachedState(active).HistoryBytes != 0 || r.stateLRU.Len() != 2 || len(r.stateIndex) != 2 {
		t.Fatal("oversized history stayed cached after its turn")
	}
	save(1, maxIdleHistoryBytes*2)
	r.idleState(third)
	if r.cachedState(first).Session.ID != first {
		t.Fatal("reopened session treated as idle")
	}
	r.idleState(first)
	if r.cachedState(first).HistoryBytes != 0 || r.stateLRU.Len() != 1 {
		t.Fatal("updated history retained its old cost")
	}
}

func TestHistoryIsIdleBeforeTurnObservers(t *testing.T) {
	t.Parallel()
	f := newFixture(t, &scriptedModel{scripts: []script{response(text("First"), finish())}})
	observed := make(chan bool, 1)
	f.r.afterTurn = func(_ context.Context, inv *store.AgentInvocation, _ protocol.ConversationRun, _ TurnObservation) {
		// A successor can own this session while the previous observer is still running.
		f.r.stateMu.Lock()
		entry := f.r.stateIndex[inv.Session.ID]
		idle := entry != nil && entry.Value.(cachedAgentState).idle
		f.r.stateMu.Unlock()
		observed <- idle
	}
	f.start()
	f.waitRun(f.submit("First request"), protocol.ConversationStatusCompleted)
	select {
	case idle := <-observed:
		if !idle {
			t.Fatal("history remained active after releasing the session to its successor")
		}
	case <-f.ctx.Done():
		t.Fatal("missing turn observer")
	}
}
