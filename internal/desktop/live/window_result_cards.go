package live

import (
	"github.com/egoist/mygo/ui"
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
	m.resultSession = m.session
	for _, call := range history.Calls {
		if call.Sequence == nil || call.Turn == "" {
			continue
		}
		if card := present(call); card != nil {
			if m.results == nil {
				m.results = make(map[string][]mountedResult)
			}
			m.results[call.Turn] = append(m.results[call.Turn], mountedResult{key: call.Key, card: *card})
		}
	}
}

func (m *windowDockedConversation) renderResults(c *ui.Context, turn string) {
	if m.closed || m.resultSession != m.session {
		return
	}
	for _, result := range m.results[turn] {
		result.card.Render(c.Key(result.key))
	}
}
