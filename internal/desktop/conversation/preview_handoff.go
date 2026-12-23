package conversation

import (
	"strings"

	"github.com/egoist/mygo/ui/markdown/parser"
)

// Opening pages have no attachment registrations or writable plugin actions.
// Navigation follows the latest frame and each embed observes publication
// in its own paragraph. Decorations and custom fences capture their renderer
// at mount, so they still need a new binding on the first live page.
func (m *sessionMount) promotePreview(t *Turn, prev *publishedRow, resource uint64) bool {
	if t.ExternalSender != nil || len(t.Images)+len(t.Files)+len(t.Segments)+len(t.Reply.Citations) != 0 ||
		len(m.state.turnReferences(m.id, m.session, t.ID)) != 0 {
		return false
	}
	// The opening read omits tool calls. A newly arrived folded prefix
	// changes just the disclosure, unless some of it spills into the answer.
	blocks := t.Reply.Blocks
	start := AnswerFrom(blocks)
	if start > 0 {
		if t.Reply.Status != Completed || m.state.work["work-"+t.ID] {
			return false
		}
		parts := partitionReply(blocks, false)
		if len(parts.failures) != 0 || len(parts.answer) != len(blocks)-start || hasAnySpeaker(blocks[:start]) {
			return false
		}
	}
	if !compareBlocks(prev.blocks, blocks[start:], blockBindings{children: true}) {
		return false
	}
	for i := range prev.blocks {
		b := &prev.blocks[i]
		if b.Kind != TextBlock {
			return false
		}
		if !strings.Contains(b.Text, "```") && !strings.Contains(b.Text, "~~~") &&
			(len(m.state.LinkDecorations) == 0 || !strings.Contains(b.Text, ":")) {
			continue
		}
		d := parser.Parse(b.Text)
		for j := range d.Len() {
			block := d.Block(j)
			if block.Kind == parser.CodeBlock {
				if lang := block.Language(); lang == "card" || m.registeredFence(lang) {
					return false
				}
				continue
			}
			if len(m.state.LinkDecorations) == 0 {
				continue
			}
			for _, in := range d.Inlines(j) {
				if in.Kind != parser.Link {
					continue
				}
				scheme, _, ok := strings.Cut(strings.TrimSpace(in.Dest), ":")
				if ok && m.state.LinkDecorations[strings.ToLower(scheme)] != nil {
					return false
				}
			}
		}
	}
	return start == 0 || captureBlocks(&prev.blocks, blocks, resource)
}
