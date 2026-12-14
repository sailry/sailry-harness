package live

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type mountedResult struct {
	key  string
	card view.ActionCard
}

// The tool observer publishes after the transcript frame, sometimes after
// fetching details. Keep the loading dock until the first result layout can
// include those rows. Once visible, never gate streaming or history updates.
func (m *windowDockedConversation) awaitingFirstResults(c *ui.Context, body ui.Element, cv *viewmodel.Conversation) bool {
	tools := m.spec.Tools
	if tools == nil || m.tools == nil || cv.Session.Loading || len(cv.Turns) == 0 || m.session == (protocol.SessionID{}) {
		return false
	}
	if m.readOnlyHistory {
		if tools.PresentReadOnly == nil {
			return false
		}
	} else if tools.Present == nil && tools.PresentRunning == nil && tools.PresentApproval == nil {
		return false
	}
	until := ui.Local(body, "first-results", func() time.Time {
		// A tool can be hidden in the transcript and still produce a card.
		page := m.runtime.conversationCache[m.session].state.Snapshot.Page
		for _, entry := range page.Entries {
			for _, part := range entry.Parts {
				if part.Kind == "tool_call" || part.Kind == "tool_result" {
					// A slow or unavailable detail must not block the transcript.
					return c.Now().Add(250 * time.Millisecond)
				}
			}
		}
		return time.Time{}
	})
	if until.IsZero() {
		return false
	}
	if m.resultSession != m.session || m.resultReadOnly != m.readOnlyHistory {
		if left := until.Sub(c.Now()); left > 0 {
			c.After(left)
			return true
		}
	}
	*until = time.Time{}
	return false
}

func (m *windowDockedConversation) projectResults(history view.ConversationToolHistory, present func(view.ConversationToolCall) *view.ActionCard) {
	m.results, m.resultSession = nil, protocol.SessionID{}
	if m.closed || history.Session == nil || *history.Session != m.session {
		return
	}
	m.resultSession, m.resultReadOnly = m.session, m.readOnlyHistory
	for _, call := range history.Calls {
		if call.Turn == "" {
			continue
		}
		var card *view.ActionCard
		switch {
		case call.Sequence != nil && present != nil:
			card = present(call)
		case call.Sequence == nil && call.State == "running" && call.Approval == "" && history.Connected &&
			!m.readOnlyHistory && !m.spec.ReadOnly && m.spec.Tools != nil && m.spec.Tools.PresentRunning != nil:
			card = m.spec.Tools.PresentRunning(call)
		case call.Sequence == nil && call.Approval != "" && !m.readOnlyHistory && !m.spec.ReadOnly && m.spec.Tools != nil && m.spec.Tools.PresentApproval != nil:
			card = m.spec.Tools.PresentApproval(call, m.toolDecision(call.Approval, composer.Allow), m.toolDecision(call.Approval, composer.Deny))
		}
		if card != nil {
			if m.results == nil {
				m.results = make(map[string][]mountedResult)
			}
			m.results[call.Turn] = append(m.results[call.Turn], mountedResult{key: call.Key, card: *card})
		}
	}
}

func (m *windowDockedConversation) renderResults(c *ui.Context, turn string) {
	if m.closed || m.resultSession != m.session || m.resultReadOnly != m.readOnlyHistory {
		return
	}
	for results := m.results[turn]; len(results) > 0; {
		first := &results[0]
		kind := first.card.GeneratedMedia
		if kind != "image" && kind != "video" {
			first.card.Render(c.Key(first.key))
			results = results[1:]
			continue
		}
		n := 1
		for n < len(results) && results[n].card.GeneratedMedia == kind {
			n++
		}
		// Anchor even a single card to the first call as the row grows.
		row := results[:n]
		key := "generated-media:" + turn + ":" + kind + ":" + first.key
		// Own both keys here: the kit and card body can set their own root keys.
		ui.Column(c.Key(key)).FillWidth().MinWidth(0).Shrink(0).Children(func() {
			kit.GeneratedMediaRow(c, kind, n, func(c *ui.Context, i int) {
				ui.Column(c.Key(row[i].key)).FillWidth().MinWidth(0).AlignItems(ui.Start).Children(func() {
					row[i].card.Render(c)
				})
			})
		})
		results = results[n:]
	}
}

// toolDecision shares the composer's pending request and uncertain-receipt handling.
func (m *windowDockedConversation) toolDecision(approval string, choice composer.Decision) func() {
	owner, session := m.runtime, m.session
	return func() {
		if m.closed || m.runtime != owner || m.readOnlyHistory || m.session != session {
			return
		}
		owner.enqueue(func(c *ui.Context) {
			if !m.available() || m.runtime != owner || m.readOnlyHistory || m.session != session {
				return
			}
			if m.spec.CanSend != nil && !m.spec.CanSend() {
				return
			}
			target := m.target()
			if target == nil || target.ID != session.String() {
				return
			}
			action := conversationActions{c: c, r: owner, cv: target}
			action.Decide(approval, choice, "")
		})
	}
}
