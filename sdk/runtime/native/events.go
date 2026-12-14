package native

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/sdk/native/protocol"
	"github.com/sailry/sailry-harness/sdk/runtime"
)

// Each feed is consumed synchronously by one Run. Only the submitted turn's
// events may reach the caller, including after a subscription replay reset.
type feed struct {
	node      protocol.NodeID
	session   protocol.SessionID
	turn      protocol.TurnID
	emit      runtime.Emit
	reset     bool
	drafts    map[string]*strings.Builder
	committed map[string]bool
}

func newFeed(node protocol.NodeID, session protocol.SessionID, turn protocol.TurnID, emit runtime.Emit) *feed {
	return &feed{node: node, session: session, turn: turn, emit: emit, drafts: make(map[string]*strings.Builder), committed: make(map[string]bool)}
}

func (f *feed) accept(u protocol.Update) (bool, error) {
	switch u.Kind {
	case "conversation_snapshot":
		s, ok := payload[protocol.ConversationSnapshot](u.Data)
		if !ok || s.Node != f.node || s.Page.Session != f.session {
			return false, errors.New("native: invalid conversation snapshot")
		}
		return f.snapshot(s)
	case "conversation_frame":
		frame, ok := payload[protocol.ConversationFrame](u.Data)
		if !ok || frame.Node != f.node || frame.Session != f.session {
			return false, errors.New("native: invalid conversation frame")
		}
		change := frame.Change
		switch change.Kind {
		case "run":
			if run, ok := payload[protocol.ConversationRun](change.Data); ok && run.Turn == f.turn {
				return f.run(run)
			}
		case "entry", "revealed":
			if entry, ok := payload[protocol.ConversationEntry](change.Data); ok {
				return false, f.entry(entry)
			}
		case "delta":
			if d, ok := payload[protocol.ConversationDraft](change.Data); ok && d.Turn == f.turn {
				if d.Author == "assistant" {
					if err := f.text(d.ID, d.Parts, true); err != nil {
						return false, err
					}
					if len(d.Parts) == 1 && d.Parts[0].Kind == "text" {
						return false, nil
					}
				}
				return false, f.detail(runtime.Event{Kind: runtime.Update, Name: "delta", ID: d.ID}, d)
			}
		case "approval":
			if a, ok := payload[protocol.ConversationApproval](change.Data); ok {
				return false, f.approval(a)
			}
		case "question":
			if q, ok := payload[protocol.ConversationQuestion](change.Data); ok {
				return false, f.question(q)
			}
		}
	}
	return false, nil
}

func (f *feed) snapshot(s protocol.ConversationSnapshot) (bool, error) {
	if slices.Contains(s.Missing, f.turn) {
		return false, errors.New("native: incomplete turn snapshot")
	}
	for _, e := range s.Page.Entries {
		if err := f.entry(e); err != nil {
			return false, err
		}
	}
	for _, d := range s.Drafts {
		if d.Turn == f.turn && d.Author == "assistant" {
			if err := f.text(d.ID, d.Parts, false); err != nil {
				return false, err
			}
		}
	}
	for _, a := range s.Page.Approvals {
		if err := f.approval(a); err != nil {
			return false, err
		}
	}
	for _, q := range s.Page.Questions {
		if err := f.question(q); err != nil {
			return false, err
		}
	}
	for _, run := range s.Page.Runs {
		if run.Turn == f.turn {
			return f.run(run)
		}
	}
	// The initial snapshot predates submission. A later snapshot must
	// contain the submitted run or the observer has lost its cursor.
	if f.reset {
		return false, errors.New("native: submitted turn missing from replay")
	}
	return false, nil
}

func (f *feed) detail(event runtime.Event, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	event.Data = b
	return f.emit(event)
}

func (f *feed) approval(a protocol.ConversationApproval) error {
	if a.Session != f.session || a.Turn != f.turn {
		return nil
	}
	return f.detail(runtime.Event{Kind: runtime.Update, Name: "approval", ID: a.ID.String(), Status: string(a.State)}, a)
}
func (f *feed) question(q protocol.ConversationQuestion) error {
	if q.Session != f.session || q.Turn != f.turn {
		return nil
	}
	return f.detail(runtime.Event{Kind: runtime.Update, Name: "question", ID: q.ID.String(), Status: q.State.Kind}, q)
}

func (f *feed) run(r protocol.ConversationRun) (bool, error) {
	if r.Session != f.session {
		return false, errors.New("native: run belongs to another session")
	}
	e := runtime.Event{Kind: runtime.Update, Name: "run", ID: f.turn.String(), Status: string(r.Status)}
	switch r.Status {
	case protocol.ConversationStatusQueued, protocol.ConversationStatusRunning, protocol.ConversationStatusStopping:
		return false, f.detail(e, r)
	case protocol.ConversationStatusCompleted:
		e.Kind = runtime.Done
		return true, f.detail(e, r)
	default:
		if r.Error != nil {
			return true, r.Error
		}
		if r.Status == protocol.ConversationStatusCancelled {
			return true, context.Canceled
		}
		return true, fmt.Errorf("native: turn %s ended with status %q", f.turn, r.Status)
	}
}

// A delta contains only the new text. Snapshots and committed entries carry
// the entire text for that entry. Emit only a missing suffix on reconciliation.
func (f *feed) text(id string, parts []protocol.ConversationPart, delta bool) error {
	if f.committed[id] {
		return nil
	}
	var value string
	if len(parts) == 1 && parts[0].Kind == "text" {
		value, _ = payload[string](parts[0].Data)
	} else {
		var b strings.Builder
		for _, p := range parts {
			if p.Kind == "text" {
				s, _ := payload[string](p.Data)
				b.WriteString(s)
			}
		}
		value = b.String()
	}
	if value == "" {
		return nil
	}
	buf := f.drafts[id]
	if buf == nil {
		buf = &strings.Builder{}
		f.drafts[id] = buf
	}
	if !delta {
		rest, ok := strings.CutPrefix(value, buf.String())
		if !ok {
			buf.Reset()
			buf.WriteString(value)
			return f.emit(runtime.Event{Kind: runtime.Update, Name: "replace_text", ID: id, Text: value})
		}
		value = rest
	}
	if value == "" {
		return nil
	}
	buf.WriteString(value)
	return f.emit(runtime.Event{Kind: runtime.Text, ID: id, Text: value})
}

func (f *feed) entry(e protocol.ConversationEntry) error {
	if e.Turn != f.turn || f.committed[e.ID] {
		return nil
	}
	if e.Author == "assistant" {
		if err := f.text(e.ID, e.Parts, false); err != nil {
			return err
		}
	}
	delete(f.drafts, e.ID)
	f.committed[e.ID] = true
	for _, p := range e.Parts {
		var id *string
		event := runtime.Event{Kind: runtime.Tool, Status: p.Kind}
		switch p.Kind {
		case "tool_call":
			call, ok := payload[protocol.ConversationPartToolCallPayload](p.Data)
			if !ok {
				return errors.New("native: invalid tool call")
			}
			event.Name, id = call.Name, call.ID
		case "tool_result":
			result, ok := payload[protocol.ConversationPartToolResultPayload](p.Data)
			if !ok {
				return errors.New("native: invalid tool result")
			}
			event.Name, id = result.Name, result.ID
		default:
			continue
		}
		if id != nil {
			event.ID = *id
		}
		if err := f.detail(event, p); err != nil {
			return err
		}
	}
	return f.detail(runtime.Event{Kind: runtime.Update, Name: "entry", ID: e.ID}, e)
}
