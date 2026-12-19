package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A binding identifies one presentation, even if a call disappears and later
// returns with the same key and approval ID.
type resultBinding struct {
	turn, key, approval string
}

type mountedResult struct {
	*resultBinding
	card      view.ActionCard
	mediaCall *view.ConversationToolCall
}

func (m *windowDockedConversation) projectResults(history view.ConversationToolHistory, present func(view.ConversationToolCall) *view.ActionCard) {
	defer m.resultsChanged()
	m.results, m.resultSession = nil, protocol.SessionID{}
	if m.closed || history.Session == nil || *history.Session != m.session {
		return
	}
	m.resultSession, m.resultReadOnly = m.session, m.readOnlyHistory
	for _, call := range history.Calls {
		if call.Turn == "" {
			continue
		}
		binding := resultBinding{turn: call.Turn, key: call.Key, approval: call.Approval}
		var card *view.ActionCard
		switch {
		case call.Sequence != nil && present != nil:
			card = present(call)
		case call.Sequence == nil && call.State == "running" && call.Approval == "" && history.Connected &&
			!m.readOnlyHistory && !m.spec.ReadOnly && m.spec.Tools != nil && m.spec.Tools.PresentRunning != nil:
			card = m.spec.Tools.PresentRunning(call)
		case call.Sequence == nil && call.Approval != "" && !m.readOnlyHistory && !m.spec.ReadOnly && m.spec.Tools != nil && m.spec.Tools.PresentApproval != nil:
			card = m.spec.Tools.PresentApproval(call, m.toolDecision(&binding, composer.Allow), m.toolDecision(&binding, composer.Deny))
		}
		if card != nil {
			if m.results == nil {
				m.results = make(map[string][]mountedResult)
			}
			result := mountedResult{resultBinding: &binding, card: *card}
			if call.Approval == "" && card.Body != nil && (card.GeneratedMedia == "image" || card.GeneratedMedia == "video") {
				result.mediaCall = &call
			}
			m.results[call.Turn] = append(m.results[call.Turn], result)
		}
	}
}

func (m *windowDockedConversation) toolDecision(binding *resultBinding, choice composer.Decision) func() {
	owner, session := m.runtime, m.session
	current := func() bool {
		if owner == nil || m.closed || m.runtime != owner || m.readOnlyHistory || m.spec.ReadOnly ||
			m.session != session || m.resultSession != session || m.resultReadOnly {
			return false
		}
		results := m.results[binding.turn]
		for i := range results {
			if results[i].resultBinding == binding {
				return true
			}
		}
		return false
	}
	return func() {
		if !current() {
			return
		}
		owner.enqueue(func(c *ui.Context) {
			if !current() || !m.available() || m.runtime != owner {
				return
			}
			if m.spec.CanSend != nil && !m.spec.CanSend() {
				return
			}
			target := m.target()
			if target == nil || target.ID != session.String() || !current() {
				return
			}
			action := conversationActions{c: c, r: owner, cv: target}
			action.Decide(binding.approval, choice, "")
		})
	}
}
