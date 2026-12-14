package live

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var errVoiceSession = errors.New("voice conversation is unavailable")

// voiceAgent captures the target on the UI thread. Each utterance uses the
// ordinary composer admission path with its own input, never the editable draft.
func (x *conversationActions) voiceAgent() func(context.Context, string, func(string) error) error {
	base := *x
	base.c = nil
	r := x.r
	session, invalid := protocol.ParseSessionID(x.cv.ID)
	node := r.controller.Target()
	return func(ctx context.Context, user string, emit func(string) error) error {
		if invalid != nil || strings.TrimSpace(user) == "" || emit == nil {
			return errVoiceSession
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(r.ctx, cancel)()
		if err := ctx.Err(); err != nil {
			return err
		}
		changed := make(chan struct{}, 1)
		release, err := r.controller.WatchRecentConversation(ctx, session, func() {
			select {
			case changed <- struct{}{}:
			default:
			}
		})
		if err != nil {
			return err
		}
		defer release()

		// A cancelled request can still receive its durable receipt. Stop the
		// exact acknowledged turn even when cancellation won the race with the UI.
		// The UI queue serializes cancellation and receipt delivery.
		var acknowledged protocol.TurnID
		abandoned := false
		stop := func() {
			if acknowledged != (protocol.TurnID{}) && r.controller.Target() == node {
				r.command(protocol.Command{Kind: "stop_turn", Data: protocol.CommandStopTurnPayload{Turn: acknowledged}}, "session_changed", nil)
				acknowledged = protocol.TurnID{}
			}
		}
		abandon := func() { r.enqueue(func(*ui.Context) { abandoned = true; stop() }) }
		accepted := make(chan protocol.TurnID, 1)
		r.enqueue(func(c *ui.Context) {
			sender := base
			sender.c = c
			var pending *conversationOutgoing
			sender.settled = func(ok bool) {
				var turn protocol.TurnID
				if ok && pending != nil && pending.request != (protocol.RequestID{}) {
					turn = pending.turn
					if turn == (protocol.TurnID{}) {
						if state, found := r.controller.Conversation(session); found {
							turn = r.outgoingTurn(pending, session.String(), state.Snapshot.Page)
						}
					}
				}
				acknowledged = turn
				if abandoned {
					stop()
					return
				}
				select {
				case accepted <- turn:
				default:
				}
			}
			sender.admitSubmission = func() bool {
				if ctx.Err() != nil || sender.cv.ID != session.String() || r.controller.Target() != node || sender.readonly() || !sender.sendAllowed() || sender.mounted != nil && sender.mounted.closed {
					return false
				}
				state, found := r.controller.Conversation(session)
				return found && state.Connected && !state.Removed && state.Snapshot.Page.Session == session && !state.Snapshot.Page.Queue.Paused && !pageBusy(state.Snapshot.Page) && (base.admitSubmission == nil || base.admitSubmission())
			}
			if ctx.Err() != nil || r.composerOutgoing[session.String()] != nil || !sender.admitSubmission() {
				sender.settled(false)
				return
			}
			sender.submit(sender.comp.Reply(r.models(), user), false, false, moduleMessageDraft)
			// submit stages a unique outgoing row synchronously. Its request and
			// turn are linked by the receipt or publication, never by message text.
			pending = r.composerOutgoing[session.String()]
		})
		var turn protocol.TurnID
		select {
		case <-ctx.Done():
			abandon()
			return ctx.Err()
		case turn = <-accepted:
		}
		if ctx.Err() != nil {
			abandon()
			return ctx.Err()
		}
		if turn == (protocol.TurnID{}) {
			return errVoiceSession
		}
		err = streamVoiceReply(ctx, r.controller, session, turn, changed, emit)
		if err != nil {
			abandon()
		}
		return err
	}
}

func streamVoiceReply(ctx context.Context, controller *client.Client, session protocol.SessionID, turn protocol.TurnID, changed <-chan struct{}, emit func(string) error) error {
	var state client.ConversationState
	var spoken string
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var ok bool
		state, ok = controller.ConversationView(session, state)
		if !ok || state.Removed {
			return errVoiceSession
		}
		if state.Err != nil {
			return state.Err
		}
		if state.Connected {
			text, done, err := voiceReply(state.Snapshot, session, turn)
			if err != nil {
				return err
			}
			if strings.HasPrefix(text, spoken) && len(text) > len(spoken) {
				if err := emit(text[len(spoken):]); err != nil {
					return err
				}
				spoken = text
			}
			if done {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

// voiceReply reads only visible assistant text. Reasoning, tool results,
// human messages and concurrently published turns never enter speech.
func voiceReply(snapshot protocol.ConversationSnapshot, session protocol.SessionID, turn protocol.TurnID) (string, bool, error) {
	page := snapshot.Page
	if page.Session != session || turn == (protocol.TurnID{}) {
		return "", false, errVoiceSession
	}
	done := false
	for _, run := range page.Runs {
		if run.Turn != turn {
			continue
		}
		if run.Session != session {
			return "", false, errVoiceSession
		}
		switch run.Status {
		case protocol.ConversationStatusCompleted, protocol.ConversationStatusContinued:
			done = true
		case protocol.ConversationStatusFailed, protocol.ConversationStatusInterrupted, protocol.ConversationStatusCancelled:
			return "", false, errors.New("voice reply did not complete")
		}
		break
	}
	var text strings.Builder
	add := func(parts []protocol.ConversationPart) {
		first := true
		for _, part := range parts {
			if part.Kind != "text" {
				continue
			}
			if value, ok := detail[string](part.Data); ok && value != "" {
				if first && text.Len() > 0 {
					text.WriteByte('\n')
				}
				first = false
				text.WriteString(value)
			}
		}
	}
	for _, entry := range page.Entries {
		if entry.Author == "assistant" && entry.Turn == turn {
			add(entry.Parts)
		}
	}
	if !done {
		for _, draft := range snapshot.Drafts {
			if draft.Author == "assistant" && draft.Turn == turn {
				add(draft.Parts)
			}
		}
	}
	return text.String(), done, nil
}
