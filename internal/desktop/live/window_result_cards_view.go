package live

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type dockedResultState struct {
	resultVersion *ui.Signal[uint64]
	firstSession  protocol.SessionID
	firstBody     uint64
	firstUntil    time.Time
}

func (m *windowDockedConversation) resultsChanged() {
	if v := m.resultVersion; v != nil {
		v.Set(v.Peek() + 1)
	}
}

// A publish-only observer delivers tool history outside the transcript.
// Installing an empty result renderer would make every row depend on an
// opaque callback, even though this mount cannot produce inline cards.
func (m *windowDockedConversation) presentsToolResults() bool {
	t := m.spec.Tools
	if t == nil {
		return false
	}
	if m.readOnlyHistory {
		return t.PresentReadOnly != nil
	}
	return t.Present != nil || t.PresentRunning != nil || t.PresentApproval != nil
}

// Only the first layout waits for tool details. Neither streaming nor a
// subsequent history read renews the deadline for this mounted transcript.
func (m *windowDockedConversation) awaitingFirstResults(c *ui.Context, body ui.Element, cv *viewmodel.Conversation) bool {
	if !m.presentsToolResults() || m.tools == nil || cv.Session.Loading || len(cv.Turns) == 0 || m.session == (protocol.SessionID{}) {
		return false
	}
	if m.firstSession != m.session || m.firstBody != body.ID() {
		m.firstSession, m.firstBody, m.firstUntil = m.session, body.ID(), time.Time{}
	search:
		for _, entry := range m.runtime.conversationCache[m.session].state.Snapshot.Page.Entries {
			for _, part := range entry.Parts {
				if part.Kind == "tool_call" || part.Kind == "tool_result" {
					m.firstUntil = c.Now().Add(250 * time.Millisecond)
					break search
				}
			}
		}
	}
	if m.resultSession != m.session || m.resultReadOnly != m.readOnlyHistory {
		if left := m.firstUntil.Sub(c.Now()); left > 0 {
			m.runtime.wakeAfter(c, left)
			return true
		}
	}
	m.firstUntil = time.Time{}
	return false
}

type resultRow struct{ first, kind string }

// Static cards and approval actions must bind the newly presented closures.
// Only generated media bodies own a long-lived player or preview: they render
// the call inputs and observe subsequent player state through their own signals.
type resultRenderKey struct {
	binding                         *resultBinding
	owner                           *Runtime
	session                         protocol.SessionID
	readOnly, completed             bool
	kind, id, name, state, sequence string
	arguments, result               string
	timestamp                       int64
}

func (m *windowDockedConversation) resultRenderKey(result mountedResult) resultRenderKey {
	call := result.mediaCall
	if call == nil {
		return resultRenderKey{binding: result.resultBinding}
	}
	return resultRenderKey{
		owner: m.runtime, session: m.resultSession, readOnly: m.resultReadOnly,
		kind: result.card.GeneratedMedia, id: result.card.ID, name: call.Name, state: call.State,
		completed: call.Sequence != nil, sequence: workspaceString(call.Sequence),
		arguments: string(call.Arguments), result: string(call.Result), timestamp: call.TimestampMs,
	}
}

func (m *windowDockedConversation) renderResults(c *ui.Context, turn string) {
	m.resultSlots(turn, func(_ ui.Element, result mountedResult) { result.card.Render(c) })
}

// Keep a slot per tool call. Adding another image adjusts only its siblings'
// width; mounted media, including a player, must not restart on each append.
func (m *windowDockedConversation) resultSlots(turn string, render func(ui.Element, mountedResult)) {
	if m.resultVersion == nil {
		m.resultVersion = ui.NewSignal(uint64(0))
	}
	type layout struct {
		order []resultRow
		rows  map[resultRow][]string
		cards map[string]mountedResult
	}
	items := ui.NewMemoFunc(func() layout {
		m.resultVersion.Get()
		if m.closed || m.resultSession != m.session || m.resultReadOnly != m.readOnlyHistory {
			return layout{}
		}
		out := layout{rows: make(map[resultRow][]string), cards: make(map[string]mountedResult)}
		var row resultRow
		for _, result := range m.results[turn] {
			kind := result.card.GeneratedMedia
			if kind != "image" && kind != "video" {
				kind = ""
			}
			if kind == "" || row.kind != kind {
				row = resultRow{result.key, kind}
				out.order = append(out.order, row)
			}
			out.rows[row] = append(out.rows[row], result.key)
			out.cards[result.key] = result
		}
		return out
	}, nil)
	bind := func(slot ui.Element, key string) {
		ui.DynamicOn(func() resultRenderKey { return m.resultRenderKey(items.Get().cards[key]) }, func(resultRenderKey) {
			if result, ok := items.Peek().cards[key]; ok {
				render(slot, result)
			}
		})
	}
	ui.For(func() []resultRow { return items.Get().order }, func(r resultRow) resultRow { return r }, func(row resultRow) {
		list := func() []string { return items.Get().rows[row] }
		if row.kind == "" {
			bind(ui.Element{}, row.first)
			return
		}
		const gap = 10
		strip := ui.Row().Key(row).Style(s.Width(s.Fill), s.MinWidth(0), s.Shrink(0), s.Align(s.Start), s.Overflow(s.ScrollX), s.Gap(gap)).Scrollbars(false)
		size := strip.Size()
		width := ui.NewMemo(func() float32 {
			cols := float32(max(1, min(4, len(list()))))
			minimum := float32(136)
			if row.kind == "video" {
				minimum = 176
			}
			if cols == 1 {
				minimum = 0
			}
			w := size.Get().Width
			if w <= 0 {
				w = 720
			}
			return max(minimum, (w-gap*(cols-1))/cols)
		})
		strip.Children(func() {
			ui.For(list, func(k string) string { return k }, func(k string) {
				slot := ui.Column().Key(k).Style(s.Width(width), s.MinWidth(0), s.Align(s.Start), s.Shrink(0))
				slot.Children(func() { bind(slot, k) })
			})
		})
	})
}
