package conversation

import (
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Each consumed input owns its text and fold. Only the input containing
// the current occurrence expands while the user steps through matches.
type inputHighlight struct {
	spans  []ui.Span
	reveal bool
}
type inputMarks func() *inputHighlight

func bindInputMarks(c *ui.Context, text string, read func() searchMarks) inputMarks {
	if read == nil {
		return nil
	}
	p := theme.Of(c)
	return ui.NewMemo(func() *inputHighlight {
		h := read()
		if h.query == "" {
			return nil
		}
		parts := spans(text, h.query, h.current, p)
		if len(parts) < 2 {
			return nil
		}
		return &inputHighlight{parts, h.current >= 0 && h.current < len(parts)/2}
	}).Get
}

func afterInput(read func() searchMarks, text string) func() searchMarks {
	return ui.NewMemo(func() searchMarks {
		h := read()
		if h.current >= 0 && h.query != "" {
			h.current = max(-1, h.current-strings.Count(strings.ToLower(text), strings.ToLower(strings.TrimSpace(h.query))))
		}
		return h
	}).Get
}

func (m inputMarks) get() *inputHighlight {
	if m == nil {
		return nil
	}
	return m()
}

func (m inputMarks) revealed() bool {
	h := m.get()
	return h != nil && h.reveal
}

func (m inputMarks) clip(body, shown ui.Element, line float32, expanded func() bool) {
	folded := func() bool { return !m.revealed() && (expanded == nil || !expanded()) }
	body.Style(st.When(folded, st.MaxLines(collapsedLines+1)))
	shown.Style(st.When(folded, st.MaxHeight(collapsedLines*line)))
}

func inputText(c *ui.Context, text string, marks inputMarks, references []Reference) ui.Element {
	if len(references) > 0 {
		return referenceText(c, text, marks, references)
	}
	if marks == nil {
		return ui.Text(text)
	}
	return ui.Spans(func() []ui.Span {
		if h := marks(); h != nil {
			return h.spans
		}
		return []ui.Span{{Text: text}}
	})
}
