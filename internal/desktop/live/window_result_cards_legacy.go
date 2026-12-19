//go:build !mygo1

package live

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type dockedResultState struct{}

func (*windowDockedConversation) resultsChanged() {}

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
			m.runtime.wakeAfter(c, left)
			return true
		}
	}
	*until = time.Time{}
	return false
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
