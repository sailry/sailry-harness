package conversation

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui/markdown/parser"
)

// Only mounted rows retain a snapshot. The memo compares its identity, not
// mutable host slices. Limit the work even for exceptionally large replies.
const maxProjectedItems = 256

// A nonzero revision is an explicit host guarantee for dependencies not
// carried by a Turn: resource resolution, link decoration, and retained
// callbacks. It must change if those bindings change, but not on a delta
// in another turn. Without it, preserve the narrower generation-only path.
type transcriptResources interface {
	TranscriptResourceRevision() uint64
}

type textProjection struct {
	presentation  textPresentation
	usesResources bool
	blocks        []projectedBlock
	changes       *Changes
	input         projectedAttachments
	citations     []Citation
}

type projectedBlock struct {
	kind                      BlockKind
	text, source, label, role string
	attachments               *projectedAttachments
}

type textPresentation struct {
	generation, invalidation, catalog, resources           uint64
	target                                                 Actions
	speakers                                               SpeakerMode
	user, anchor                                           string
	sent, finished                                         time.Time
	elapsed                                                time.Duration
	controls                                               Controls
	reading, compact, last, notice, userExpanded           bool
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
		len(t.Segments) != 0 || len(r.Blocks) == 0 || len(r.Blocks) > maxProjectedItems || len(r.Citations) > maxProjectedItems ||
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
		anchor: m.state.anchorsMD[m.id], userExpanded: m.state.opened("user-more-" + t.ID),
	}
	if host, ok := m.actions.(transcriptResources); ok && !docked {
		presentation.resources = host.TranscriptResourceRevision()
		if presentation.resources != 0 {
			if !reflect.ValueOf(m.actions).Comparable() {
				return nil
			}
			// A notification can be unrelated to this row and a feed
			// generation can advance on a streaming sibling. Match the
			// actual action target and the row's value snapshot instead.
			presentation.target = m.actions
			presentation.generation, presentation.invalidation = 0, 0
		}
	}
	resources := presentation.resources != 0
	if !resources && (len(t.Images) != 0 || len(t.Files) != 0 || len(r.Citations) != 0) {
		return nil
	}
	if prev != nil {
		comparison := presentation
		if !prev.usesResources {
			comparison.resources = 0
		}
		if prev.presentation == comparison && prev.sameBlocks(r.Blocks) && prev.sameChanges(ch) &&
			slices.Equal(prev.citations, r.Citations) && prev.input.matches(t.Images, t.Files) {
			return prev
		}
	}
	// Classify Markdown only on a miss. In ordinary sessions link decorations
	// and embeds may change independently of the feed, as can mixed avatars.
	if !docked && hasAnySpeaker(r.Blocks) {
		if speaker, _ := replySpeaker(r.Blocks); speaker == "" {
			return nil
		}
	}
	items := len(t.Images) + len(t.Files)
	usesResources := items != 0 || len(r.Citations) != 0
	for i := range r.Blocks {
		b := &r.Blocks[i]
		if !projectableBlock(b) {
			return nil
		}
		switch b.Kind {
		case ImagesBlock, FilesBlock:
			usesResources = true
			items += len(b.Images) + len(b.Files)
			if !resources {
				return nil
			}
		case TextBlock:
			// A plain code fence has no host actions. Keep its editor mounted
			// when another row streams, but never freeze an opaque renderer.
			if resources {
				usesResources = usesResources || strings.ContainsAny(b.Text, "[<") || strings.Contains(b.Text, "://")
				if m.customFence(b.Text) {
					return nil
				}
				continue
			}
			if !docked && (strings.Contains(b.Text, "[") || strings.Contains(b.Text, "://")) || !inlineReply(b.Text) {
				return nil
			}
		}
	}
	if items > maxProjectedItems {
		return nil
	}
	if !usesResources {
		presentation.resources = 0
	}
	next := &textProjection{presentation: presentation, usesResources: usesResources, blocks: make([]projectedBlock, len(r.Blocks)), citations: slices.Clone(r.Citations)}
	if !next.input.capture(t.Images, t.Files) {
		return nil
	}
	for i := range r.Blocks {
		b := &r.Blocks[i]
		next.blocks[i] = projectBlock(b)
		if b.Kind == ImagesBlock || b.Kind == FilesBlock {
			group := &projectedAttachments{}
			if !group.capture(b.Images, b.Files) {
				return nil
			}
			next.blocks[i].attachments = group
		}
	}
	if ch != nil {
		// The disclosure builds its extra rows lazily. Give it the same stable
		// snapshot, not a slice or map the host may recycle after replacement.
		next.changes = &Changes{Files: slices.Clone(ch.Files), Undone: maps.Clone(ch.Undone)}
	}
	return next
}

// Check the parsed language, including fences nested in quotes or lists.
// This runs on a projection miss only, not on each incoming token.
func (m *sessionMount) customFence(text string) bool {
	if !strings.Contains(text, "```") && !strings.Contains(text, "~~~") {
		return false
	}
	d := parser.Parse(text)
	for i := range d.Len() {
		if b := d.Block(i); b.Kind == parser.CodeBlock {
			lang := b.Language()
			if lang == "card" || lang == "mermaid" || m.state.MarkdownBlocks[lang] != nil || m.session.MarkdownBlocks[lang] != nil {
				return true
			}
		}
	}
	return false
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
	case TextBlock, ImagesBlock, FilesBlock, ReasoningBlock, ProgressBlock, ChildrenBlock, CompactionBlock, RetryBlock, SearchBlock:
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
		b := &blocks[i]
		old := p.blocks[i]
		if group := old.attachments; group != nil {
			if !group.matches(b.Images, b.Files) {
				return false
			}
			old.attachments = nil
		}
		if !projectableBlock(b) || old != projectBlock(b) {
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
