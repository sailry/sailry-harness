package observation

import (
	"context"
	"crypto/rand"
	"slices"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const maxResponsesSessions = 16

// ResponsesHistory carries one receipt per recently completed session in memory.
// The engine serializes Start and Complete with turn claims and durable ends.
type ResponsesHistory struct {
	recent []responsesHandoff
}

// ResponsesScope keeps a profile's independently authorized histories apart.
type ResponsesScope struct {
	User        protocol.UserID     `json:",omitzero"`
	StorageUser protocol.UserID     `json:",omitzero"`
	Project     protocol.ProjectID  `json:",omitzero"`
	Worktree    protocol.WorktreeID `json:",omitzero"`
}

type responsesHandoff struct {
	completed time.Time
	scope     ResponsesScope
	session   protocol.SessionID
	key       [32]byte
	receipt   responsesReceipt
}

func (history *ResponsesHistory) Start(ctx context.Context, session protocol.SessionID, turn protocol.TurnID) (context.Context, *ResponsesTrace) {
	return history.StartScoped(ctx, session, turn, ResponsesScope{})
}

func (history *ResponsesHistory) StartScoped(ctx context.Context, session protocol.SessionID, turn protocol.TurnID, scope ResponsesScope) (context.Context, *ResponsesTrace) {
	trace := &ResponsesTrace{session: session, turn: turn, scope: scope}
	for i, prior := range history.recent {
		if prior.session == session {
			history.recent = slices.Delete(history.recent, i, i+1)
			if prior.receipt.turn != turn && prior.scope == scope {
				trace.key = prior.key // immutable once the trace is published
				if prior.receipt.restored {
					trace.pending = &prior
				} else {
					trace.previous = prior.receipt
				}
				return context.WithValue(ctx, responsesTraceKey{}, trace), trace
			}
			break
		}
	}
	rand.Read(trace.key[:])
	return context.WithValue(ctx, responsesTraceKey{}, trace), trace
}

// Complete hands off only a receipt observed by this execution. A turn with no
// measurable last attempt cannot forward the previous turn's receipt.
func (history *ResponsesHistory) Complete(ctx context.Context) {
	history.CompleteAt(ctx, time.Now())
}

func (history *ResponsesHistory) CompleteAt(ctx context.Context, now time.Time) {
	trace := ResponsesTraceFrom(ctx)
	if trace == nil {
		return
	}
	trace.mu.Lock()
	defer trace.mu.Unlock()
	receipt := trace.previous
	if receipt.shape == nil || receipt.turn != trace.turn {
		return
	}
	trace.previous = responsesReceipt{}
	if len(history.recent) == maxResponsesSessions {
		history.recent = slices.Delete(history.recent, 0, 1)
	}
	history.recent = append(history.recent, responsesHandoff{completed: now, session: trace.session, scope: trace.scope, key: trace.key, receipt: receipt})
}
