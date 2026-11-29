package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type mountedResult struct {
	key  string
	card view.ActionCard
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
	for _, result := range m.results[turn] {
		result.card.Render(c.Key(result.key))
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
