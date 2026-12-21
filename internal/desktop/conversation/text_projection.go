package conversation

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// Only mounted rows retain a snapshot. The memo compares its identity, not
// mutable host slices. Limit the work even for exceptionally large replies.
const maxProjectedItems = 256

type textProjection struct {
	presentation textPresentation
	blocks       []projectedBlock
	changes      *Changes
}

type projectedBlock struct {
	kind                      BlockKind
	text, source, label, role string
}

type textPresentation struct {
	generation, invalidation, catalog                      uint64
	speakers                                               SpeakerMode
	user                                                   string
	sent, finished                                         time.Time
	elapsed                                                time.Duration
	controls                                               Controls
	reading, compact, last, notice                         bool
	older                                                  int
	loadingOlder, failed, readonly, hideMenus, hideChanges bool
	connection                                             Connection
}

func (m *sessionMount) completedText(i int, prev *textProjection) *textProjection {
	s := m.session
	if i < 0 || s == nil || s.Loading || s.Diagnostic != nil || s.RenderTurnResult != nil || s.ReplyFooter != nil || m.state.SearchOpenIn(m.id) {
		return nil
	}
	t := &m.turns[i]
	r := &t.Reply
	if r.Status != Completed || r.Phase != PhaseNone || r.Waiting != 0 || r.LoginRecovery || r.PhaseElapsed != 0 ||
		t.InputOnly || t.Arriving || t.Delivery != NoDelivery || t.Editing != nil || t.Compaction != nil || t.Marker != nil || t.ExternalSender != nil || t.Origin != nil ||
		len(t.Segments)+len(t.Images)+len(t.Files)+len(r.Citations) != 0 || len(r.Blocks) == 0 || len(r.Blocks) > maxProjectedItems ||
		t.User != "" && len(m.state.turnReferences(m.id, s, t.ID)) != 0 || m.state.work["work-"+t.ID] {
		return nil
	}
	ch := r.Changes
	if ch != nil && (len(ch.Files) > maxProjectedItems || len(ch.Undone) > maxProjectedItems) {
		return nil
	}
	var generation, catalog uint64
	docked := m.slot != m.id
	if !docked {
		feed, ok := m.actions.(interface{ TranscriptGeneration() uint64 })
		if !ok || s.DefaultSpeaker != "" || s.DefaultSpeakerAvatar != nil || s.Speakers != SpeakersOff {
			return nil
		}
		generation = feed.TranscriptGeneration()
	} else {
		// Only an explicitly named speaker uses the catalog rather than a
		// caller-supplied avatar. Inline links open through the latest slot frame.
		feed, ok := m.actions.(interface{ DockedTextGeneration() (uint64, uint64) })
		if !ok || !s.HideTurnMenus || !s.HideTurnChanges || ch != nil || len(r.Blocks) != 1 || r.Blocks[0].Kind != TextBlock || r.Blocks[0].Label == "" {
			return nil
		}
		generation, catalog = feed.DockedTextGeneration()
	}
	if generation == 0 {
		return nil
	}
	reading := m.state.reading == t.ID
	if active := m.state.ReaderActive; active != nil {
		reading = active(t.ID)
	}
	presentation := textPresentation{
		generation: generation, invalidation: m.invalidation, catalog: catalog, speakers: s.speakerMode(), user: t.User,
		sent: t.Sent, finished: r.Finished, elapsed: r.Elapsed, controls: t.Controls, notice: r.Notice,
		reading: reading, compact: m.state.CompactDisplay, last: i == len(m.turns)-1,
		older: s.Older, loadingOlder: s.LoadingOlder, failed: s.OlderFailed, readonly: s.ReadOnly, connection: s.Connection,
		hideMenus: s.HideTurnMenus, hideChanges: s.HideTurnChanges,
	}
	if prev != nil && prev.presentation == presentation && prev.sameBlocks(r.Blocks) && prev.sameChanges(ch) {
		return prev
	}
	// Classify Markdown only on a miss. In ordinary sessions link decorations
	// and embeds may change independently of the feed, as can mixed avatars.
	if !docked && hasAnySpeaker(r.Blocks) {
		if speaker, _ := replySpeaker(r.Blocks); speaker == "" {
			return nil
		}
	}
	for i := range r.Blocks {
		b := &r.Blocks[i]
		if !projectableBlock(b) {
			return nil
		}
		if b.Kind == TextBlock {
			if !docked && (strings.Contains(b.Text, "[") || strings.Contains(b.Text, "://")) || !inlineReply(b.Text) {
				return nil
			}
		}
	}
	next := &textProjection{presentation: presentation, blocks: make([]projectedBlock, len(r.Blocks))}
	for i := range r.Blocks {
		next.blocks[i] = projectBlock(&r.Blocks[i])
	}
	if ch != nil {
		// The disclosure builds its extra rows lazily. Give it the same stable
		// snapshot, not a slice or map the host may recycle after replacement.
		next.changes = &Changes{Files: slices.Clone(ch.Files), Undone: maps.Clone(ch.Undone)}
	}
	return next
}

func (p *textProjection) sameChanges(ch *Changes) bool {
	if ch == nil || p.changes == nil {
		return ch == p.changes
	}
	return slices.Equal(p.changes.Files, ch.Files) && maps.Equal(p.changes.Undone, ch.Undone)
}

// partitionReply never renders these work details when folded. A terminal
// suffix, however, spills into the answer. Check that boundary on every
// delivery without walking tool payloads. Opening work always reprojects.
func projectableBlock(b *Block) bool {
	switch b.Kind {
	case TextBlock, ReasoningBlock, ProgressBlock, ChildrenBlock, CompactionBlock, RetryBlock, SearchBlock:
		return true
	case ToolsBlock:
		return len(b.Calls) != 0 && !b.Calls[len(b.Calls)-1].Terminal
	}
	return false
}

func projectBlock(b *Block) projectedBlock {
	return projectedBlock{kind: b.Kind, text: b.Text, source: b.SourceTurn, label: b.Label, role: b.SpeakerRole}
}

func (p *textProjection) sameBlocks(blocks []Block) bool {
	if len(p.blocks) != len(blocks) {
		return false
	}
	for i := range blocks {
		if !projectableBlock(&blocks[i]) || p.blocks[i] != projectBlock(&blocks[i]) {
			return false
		}
	}
	return true
}

// Standalone links can turn into file cards independently of the transcript.
// Leave images, custom code blocks and ambiguous markup to the embed resolver.
func inlineReply(text string) bool {
	if strings.Contains(text, "![") || strings.Contains(text, "```") || strings.Contains(text, "~~~") {
		return false
	}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		// A comparison in prose or a table is not an autolink or HTML.
		for rest := line; ; {
			_, after, found := strings.Cut(rest, "<")
			if !found {
				break
			}
			if !strings.HasPrefix(after, " ") {
				return false
			}
			rest = after
		}
		if strings.HasPrefix(line, "[") {
			_, dest, ok := strings.Cut(line, "](")
			if !ok || !strings.Contains(dest, ")") || strings.HasSuffix(line, ")") {
				return false
			}
		}
	}
	return true
}
