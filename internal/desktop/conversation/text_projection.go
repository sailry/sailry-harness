package conversation

import (
	"iter"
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
	paged         bool
	presentation  textPresentation
	usesResources bool
	plainLinks    bool
	directImages  bool
	boundWork     bool
	boundEmbeds   bool
	fences        []string
	imageSources  []any
	blocks        []projectedBlock
	input         projectedAttachments
	guidance      guidanceSnapshot
	citations     []Citation
}

type projectedBlock struct {
	kind                      BlockKind
	text, source, label, role string
	attachments               *projectedAttachments
}

type textPresentation struct {
	generation, invalidation, catalog, resources uint64
	target                                       Actions
	docked                                       dockedIdentity
	speakers                                     SpeakerMode
	user, anchor                                 string
	sent, finished                               time.Time
	elapsed                                      time.Duration
	compact, notice                              bool
	hideMenus, hideChanges                       bool
	preview                                      bool
	editing                                      bool
	edit                                         string
}

// A standalone preview may omit session chrome entirely. Its rows still
// have comparable content. Use the default options for projection only,
// leaving the mount without navigation or other session controls.
func (m *sessionMount) rowSession() *Session {
	if m.session == nil && m.slot == m.id {
		return &Session{}
	}
	return m.session
}

func (m *sessionMount) completedText(i int, prev *textProjection) *textProjection {
	s := m.rowSession()
	if i < 0 || s == nil || s.Loading || m.opaqueTurnDetails(s) {
		return nil
	}
	t := &m.turns[i]
	r := &t.Reply
	if r.Status != Completed || r.Phase != PhaseNone || r.Waiting != 0 || r.LoginRecovery || r.PhaseElapsed != 0 ||
		t.InputOnly || t.Arriving || t.Delivery != NoDelivery || t.Editing != nil || t.Compaction != nil || t.Marker != nil || t.ExternalSender != nil || t.Origin != nil ||
		len(t.Segments) > maxProjectedItems || len(r.Blocks) > maxProjectedItems || len(r.Citations) > maxProjectedItems ||
		t.User != "" && len(m.state.turnReferences(m.id, s, t.ID)) != 0 {
		return nil
	}
	var generation uint64
	var panel dockedProjection
	docked := m.slot != m.id
	if !docked {
		feed, ok := m.actions.(interface{ TranscriptGeneration() uint64 })
		if s.DefaultSpeaker != "" || s.DefaultSpeakerAvatar != nil || s.Speakers != SpeakersOff {
			return nil
		}
		if ok {
			generation = feed.TranscriptGeneration()
			if generation == 0 {
				if _, published := m.actions.(publishedTranscript); !published {
					return nil
				}
				// Keep the opening page on one projection through the first
				// publication, including rows that could use the text shortcut.
				if preview, ok := m.actions.(previewTranscript); ok && preview.TranscriptPreviewRevision() != 0 {
					return nil
				}
			}
		}
	} else {
		panel = m.dockedProjection(t)
		generation = panel.generation
		if generation == 0 {
			return nil
		}
	}
	presentation := m.presentation(i)
	presentation.generation = generation
	var sources []any
	if docked {
		// A delta in the tail advances the feed generation for every row.
		// Compare this reply by its values, catalog and resource owner.
		presentation.generation = 0
		if panel.resource != 0 && reflect.ValueOf(m.actions).Comparable() {
			// An in-place notice can target a different turn or pane.
			// Compare the action owner and row data, not the notice count.
			presentation.target, presentation.invalidation = m.actions, 0
		}
		presentation.docked, presentation.catalog, presentation.resources = panel.identity, panel.catalog, panel.resource
	} else {
		if host, ok := m.actions.(transcriptResources); ok && generation != 0 {
			presentation.resources = host.TranscriptResourceRevision()
		}
		if presentation.resources == 0 || prev != nil && len(prev.imageSources) != 0 {
			sources = m.provisionalImageSources(t.Images, r.Blocks)
		}
		if generation == 0 || presentation.resources != 0 || len(sources) != 0 {
			// Provisional pages lack a general resource guarantee. Only
			// retain plain replies and independently identified images.
			// Guidance inputs and their boundaries are captured below, even
			// when the host is still waiting for its first publication.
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
	// Only a published feed can refresh hidden tool loaders independently.
	// The simple projection excludes terminal tails and error blocks whose
	// position relative to the answer can change on disclosure.
	_, published := m.actions.(publishedTranscript)
	boundWork := published && !docked || docked && panel.resource != 0
	if !boundWork && m.state.work["work-"+t.ID] {
		return nil
	}
	resources := presentation.resources != 0
	// During opening the host may lose its image version or gain a
	// Markdown resolver. Unversioned tiles subscribe individually. Plain
	// links dispatch via the current frame until a host decorates them.
	directImages := !docked && generation == 0 && len(sources) == 0 && s.ResolveImage != nil
	plainLinks := !docked && presentation.target != nil && s.Embed == nil && m.state.Embed == nil &&
		m.state.SessionLink == nil && len(m.state.LinkDecorations) == 0
	canResolveImages := directImages || len(sources) != 0
	if !resources && (len(t.Images) != 0 && !canResolveImages || len(t.Files) != 0 || len(r.Citations) != 0) {
		return nil
	}
	// A resolved paragraph can refresh independently of a neighboring
	// table. Keep row-owned attachments and segmented senders on the
	// resource key until their resolvers are bound separately too.
	bindEmbeds := published && !docked && resources && s.Embed != nil && len(t.Images)+len(t.Files)+len(r.Citations)+len(t.Segments) == 0
	if prev != nil {
		comparison := presentation
		if prev.boundEmbeds && bindEmbeds {
			comparison.resources = prev.presentation.resources
		}
		if !prev.usesResources || len(prev.imageSources) != 0 {
			comparison.resources = 0
		}
		if (!prev.boundEmbeds || bindEmbeds) && prev.boundWork == boundWork && prev.presentation == comparison && (!prev.directImages || directImages) &&
			(!prev.plainLinks || plainLinks) && !slices.ContainsFunc(prev.fences, m.registeredFence) &&
			slices.Equal(prev.imageSources, sources) && prev.sameBlocks(r.Blocks) &&
			slices.Equal(prev.citations, r.Citations) && prev.input.matches(t.Images, t.Files) && prev.guidance.matchesInputs(m, t, !boundWork) {
			if resources && len(prev.imageSources) != 0 {
				// The same resolver survived first publication. Subsequent
				// changes must follow the normal resource revision again.
				prev.presentation.resources, prev.imageSources = presentation.resources, nil
			}
			return prev
		}
	}
	// Classify Markdown only on a miss. In ordinary sessions link decorations
	// and embeds may change independently of the feed, as can mixed avatars.
	if !docked && hasAnySpeaker(r.Blocks) {
		if len(t.Segments) != 0 {
			return nil
		}
		if speaker, _ := replySpeaker(r.Blocks); speaker == "" {
			return nil
		}
	}
	var fences []string
	var hasPlainLinks bool
	items := len(t.Images) + len(t.Files)
	usesResources := items != 0 || len(r.Citations) != 0
	for i := range r.Blocks {
		b := &r.Blocks[i]
		if !projectableBlock(b) {
			return nil
		}
		switch b.Kind {
		case ImagesBlock, FilesBlock:
			bindEmbeds = false
			usesResources = true
			items += len(b.Images) + len(b.Files)
			if !resources && (!canResolveImages || b.Kind != ImagesBlock || len(b.Files) != 0) {
				return nil
			}
		case TextBlock:
			// A plain code fence has no host actions. Keep its editor mounted
			// when another row streams, but never freeze an opaque renderer.
			if resources {
				// Embeds use the current frame. A decorated URI can also
				// capture the host's icon, preview or interaction policy.
				if strings.Contains(b.Text, ":") {
					bindEmbeds = false
				}
				usesResources = usesResources || strings.ContainsAny(b.Text, "[<") || strings.Contains(b.Text, "://")
				for lang := range fenceLanguages(b.Text) {
					if lang == "card" || lang == "mermaid" || m.registeredFence(lang) {
						return nil
					}
					if lang != "" {
						fences = append(fences, lang)
					}
				}
				continue
			}
			if !docked && (strings.Contains(b.Text, "[") || strings.Contains(b.Text, "://")) {
				if !plainLinks || strings.Contains(b.Text, "![") || strings.Contains(b.Text, "```") || strings.Contains(b.Text, "~~~") {
					return nil
				}
				hasPlainLinks = true
				continue
			}
			if !inlineReply(b.Text) {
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
	next := &textProjection{boundWork: boundWork, presentation: presentation, usesResources: usesResources, fences: fences, blocks: make([]projectedBlock, len(r.Blocks)), citations: slices.Clone(r.Citations)}
	next.boundEmbeds = usesResources && bindEmbeds
	if !resources {
		next.imageSources = sources
		next.directImages = directImages && items != 0
		next.plainLinks = hasPlainLinks
	}
	if !next.input.capture(t.Images, t.Files) || !next.guidance.capture(m, t) {
		return nil
	}
	// Folded work omits mutable tool payloads. An expanded segment must
	// observe those payloads just like an expanded single-part answer.
	for _, segment := range next.guidance {
		if !boundWork && segment.open {
			return nil
		}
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
	// A partial turn may start with just the end of a paragraph. Mount
	// that suffix before the first page containing pictures arrives.
	partial := t.User == "" && len(t.Images)+len(t.Files) == 0
	if !docked && resources && len(t.Segments) == 0 && len(r.Citations) == 0 && pagedAnswer(r.Blocks, partial) {
		next.paged = true
		if prev != nil && prev.paged && prev.input.matches(t.Images, t.Files) {
			comparison := presentation
			if !prev.usesResources {
				comparison.resources = 0
			}
			if prev.presentation == comparison && prev.retainsSuffix(r.Blocks, partial) {
				*prev = *next
				return prev
			}
		}
	}
	return next
}

// The feed joins adjacent text fragments from one speaker. Only the
// leading text block can gain a prefix without changing the rest of the row.
func (p *textProjection) retainsSuffix(blocks []Block, partial bool) bool {
	offset := len(blocks) - len(p.blocks)
	if offset < 0 {
		return false
	}
	suffix := blocks[offset:]
	if partial && len(suffix) > 0 && suffix[0].Kind == TextBlock && p.blocks[0].kind == TextBlock {
		first := suffix[0]
		old := p.blocks[0]
		if !strings.HasSuffix(first.Text, old.text) {
			return false
		}
		first.Text = old.text
		tail := textProjection{blocks: p.blocks[1:]}
		return projectBlock(&first) == old && tail.sameBlocks(suffix[1:])
	}
	return offset > 0 && p.sameBlocks(suffix)
}

// Only independent text and image blocks can be prepended without changing
// the partition, speaker, or availability of the copy and read actions.
func pagedAnswer(blocks []Block, partial bool) bool {
	var picture, text bool
	for _, b := range blocks {
		switch b.Kind {
		case TextBlock:
			if b.Label != "" || strings.TrimSpace(b.Text) == "" {
				return false
			}
			text = true
		case ImagesBlock:
			picture = true
		default:
			return false
		}
	}
	return (partial || picture) && text
}

// The disclosure builds extra rows lazily, after the host can recycle its
// backing array or map.
func snapshotChanges(ch *Changes) *Changes {
	if ch == nil {
		return nil
	}
	return &Changes{Files: slices.Clone(ch.Files), Undone: maps.Clone(ch.Undone)}
}

// Check the parsed language, including fences nested in quotes or lists.
// This runs on a projection miss only, not on each incoming token.
func fenceLanguages(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		if !strings.Contains(text, "```") && !strings.Contains(text, "~~~") {
			return
		}
		d := parser.Parse(text)
		for i := range d.Len() {
			if b := d.Block(i); b.Kind == parser.CodeBlock && !yield(b.Language()) {
				return
			}
		}
	}
}

func (m *sessionMount) customFence(text string) bool {
	for lang := range fenceLanguages(text) {
		if lang == "card" || lang == "mermaid" || m.registeredFence(lang) {
			return true
		}
	}
	return false
}

func (m *sessionMount) registeredFence(lang string) bool {
	return m.state.MarkdownBlocks[lang] != nil || m.session != nil && m.session.MarkdownBlocks[lang] != nil
}

func sameChanges(previous, ch *Changes) bool {
	if ch == nil || previous == nil {
		return ch == previous
	}
	return slices.Equal(previous.Files, ch.Files) && maps.Equal(previous.Undone, ch.Undone)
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

// inlineReply classifies one line at a time. On append, recheck the open
// line (including any partial link or fence) and the new lines only.
func (m *sessionMount) dockedInlineText(text string) bool {
	if v := m.stream; v != nil && v.shape.speakers != SpeakersOff {
		previous := v.text.Peek()
		if text == previous {
			return true
		}
		if strings.HasPrefix(text, previous) {
			text = text[strings.LastIndexByte(previous, '\n')+1:]
		}
	}
	return inlineReply(text)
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

// A published live generation owns the immutable message payload, including
// expanded tools and replies too large for the per-block snapshot. Compare
// local controls separately. The changes card has its own binding.
// Embedded feeds identify their resources separately from the main session.
type publishedTranscript interface {
	TranscriptGeneration() uint64
	TranscriptPageRevision() uint64
	transcriptResources
}

type previewTranscript interface {
	TranscriptPreviewRevision() uint64
}

type publishedRow struct {
	fences      []string
	outgoing    bool
	staticInput bool
	directInput bool
	compaction  *Compaction
	extras      inputExtras
	history     bool
	blocks      []Block
	citations   []Citation
	bound       bool
	boundWork   bool
	status      RunStatus
	input       projectedAttachments
	guidance    guidanceSnapshot

	key      textPresentation
	revision uint64
}

func (m *sessionMount) publishedSnapshot(i int, revision uint64, prev *publishedRow) *publishedRow {
	host, ok := m.actions.(publishedTranscript)
	s := m.rowSession()
	if i < 0 || s == nil || s.Loading || m.opaqueTurnDetails(s) || !reflect.ValueOf(m.actions).Comparable() {
		return nil
	}
	t := &m.turns[i]
	key := m.presentation(i)
	key.target = m.actions
	var direct bool
	var directInput bool
	if m.slot != m.id && t.InputOnly && t.Delivery != NoDelivery {
		// A draft can precede its first published feed. A plain outgoing
		// message only needs the action owner, text and live delivery label.
		if _, ok := m.actions.(dockedFeed); !ok || t.Compaction != nil || t.Editing != nil ||
			t.ExternalSender != nil || t.Origin != nil || t.Marker != nil || len(t.Segments)+len(t.Images)+len(t.Files) != 0 ||
			len(m.state.turnReferences(m.id, s, t.ID)) != 0 {
			return nil
		}
		key.invalidation = 0
		key.docked.readonly = s.ReadOnly
	} else if m.slot != m.id {
		// The embedded owner can be a different panel on the same session.
		// Only its own published resources authorize retaining live callbacks.
		if t.Arriving || t.Delivery != NoDelivery {
			return nil
		}
		// Finished panel rows can share the history snapshot. The built-in
		// card and Mermaid views use the mounted resource owner. A callback
		// registered by a host can change independently of that owner.
		if t.Compaction == nil && !t.Reply.Status.Active() && (t.Reply.Phase != PhaseNone || t.Reply.LoginRecovery || t.Reply.Waiting != 0 ||
			t.Reply.PhaseElapsed != 0) {
			return nil
		}
		if prev != nil && slices.ContainsFunc(prev.fences, m.registeredFence) {
			prev = nil
		}
		// An opening page may include a running turn frozen as Unsynced.
		// Its scoped preview owns the row until a live feed takes over.
		panel := m.dockedPublication(t.Editing == nil && (!t.Reply.Status.Active() || t.Reply.Status == Unsynced))
		if panel.resource == 0 {
			return nil
		}
		key.preview = panel.generation == 0
		key.docked, key.resources = panel.identity, panel.resource
		key.generation, key.catalog = panel.generation, panel.catalog
	} else if s.DefaultSpeakerAvatar != nil || s.DefaultSpeaker != "" || s.Speakers != SpeakersOff {
		return nil
	} else if ok && t.Compaction == nil {
		key.generation, key.catalog = host.TranscriptGeneration(), host.TranscriptPageRevision()
		key.resources = host.TranscriptResourceRevision()
		if key.generation == 0 && key.catalog == 0 && !t.InputOnly && !t.Arriving && t.Delivery == NoDelivery &&
			(t.Reply.Status == Unsynced || !t.Reply.Status.Active() && t.Reply.Phase == PhaseNone) {
			// A read-only preview can own links and tools before the feed
			// exists. Its revision is scoped to this action owner and must
			// never compare equal to a live resource revision.
			if preview, ok := host.(previewTranscript); ok {
				key.resources = preview.TranscriptPreviewRevision()
				key.preview = key.resources != 0
			}
		}
	}
	// Before the first page, use the same value snapshots as a standalone
	// view. No callback from an earlier publication may be reused here.
	if m.slot == m.id && t.Compaction == nil && !key.preview && (key.generation == 0 || key.catalog == 0) {
		directInput = t.InputOnly && !t.Arriving && t.Delivery == NoDelivery &&
			(len(t.Images) == 0 || s.ResolveImage != nil) &&
			t.Editing == nil && t.Marker == nil && t.Origin == nil && t.ExternalSender == nil &&
			len(t.Segments)+len(t.Files) == 0 && len(t.Images) <= maxProjectedItems && len(m.state.turnReferences(m.id, s, t.ID)) == 0
		if ok && (t.Delivery != NoDelivery || !t.InputOnly && t.Reply.Status.Active()) {
			pending := t.InputOnly && t.Delivery != NoDelivery && len(t.Segments) == 0 &&
				t.ExternalSender == nil && t.Origin == nil && t.Marker == nil && len(m.state.turnReferences(m.id, s, t.ID)) == 0
			live := !t.InputOnly && t.Reply.Status.Active() && len(t.Segments) <= maxProjectedItems
			if (!pending && !live) || hasFilePreview(t.Files) {
				return nil
			}
			if pending {
				key.invalidation = 0
			}
		} else if !directInput && !m.dataReply(t) {
			if !m.directHistory(t, prev) {
				return nil
			}
			// A partial feed cannot vouch for a tool loader yet.
			key.resources = 0
			direct = true
		}
	}
	// A fresh description of the same edit leaves the field mounted.
	// The editor follows its submission state separately.
	if t.Editing != nil {
		key.editing, key.edit = true, t.Editing.Text
	}
	// The outer row owns the input, selection and session chrome. The
	// individual blocks below subscribe to the live reply separately.
	if t.Compaction != nil {
		// This row renders only the compaction and session chrome. The
		// running label owns the clock, even when the host updates in place.
		k := *t.Compaction
		key.elapsed, key.generation, key.catalog, key.resources, key.invalidation = 0, 0, 0, 0, 0
		if k.State == CompactionRunning && k.Summary == "" && t.Reply.Status.Active() {
			k.Elapsed = 0
		}
		if prev != nil && prev.compaction != nil && *prev.compaction == k && prev.status == t.Reply.Status && prev.key == key {
			return prev
		}
		return &publishedRow{compaction: &k, key: key, status: t.Reply.Status, revision: revision}
	}
	if prev != nil && prev.compaction != nil {
		prev = nil
	}
	sameInput := func() bool {
		return prev.extras.matches(m, t.ID, t.ExternalSender, t.Origin, t.Marker) &&
			prev.input.matches(t.Images, t.Files) && prev.guidance.matchesInputs(m, t, !prev.bound && !prev.boundWork)
	}
	// Input-only rows can share the descriptor snapshot. Only pending
	// sends have a live delivery label. Segmented notices display both
	// inputs and reply blocks, so they use the history snapshot below.
	outgoing := t.InputOnly && t.Delivery != NoDelivery
	externalNotice := t.InputOnly && t.Delivery == NoDelivery && !t.Arriving &&
		t.Reply.Notice && t.ExternalSender != nil && key.resources != 0
	staticInput := t.InputOnly && t.Delivery == NoDelivery && !t.Arriving && len(t.Segments) == 0 && key.resources != 0
	if outgoing || staticInput || directInput {
		key.generation, key.catalog, key.elapsed = 0, 0, 0
		if staticInput || directInput || key.resources != 0 {
			// Recheck the sender, references and attachments on an in-place
			// notification. Their resource owner is part of the key.
			key.invalidation = 0
		}
		if outgoing && m.slot == m.id && !hasFilePreview(t.Files) {
			key.resources = 0
		}
		if prev != nil && prev.outgoing == outgoing && prev.staticInput == staticInput && prev.directInput == directInput && prev.key == key && sameInput() {
			return prev
		}
		next := &publishedRow{outgoing: outgoing, staticInput: staticInput, directInput: directInput, key: key, revision: revision}
		if !next.input.capture(t.Images, t.Files) || !next.guidance.capture(m, t) {
			return nil
		}
		next.extras = m.inputExtras(t.ID, t.ExternalSender, t.Origin, t.Marker)
		return next
	}
	if t.Arriving || (t.InputOnly && !externalNotice) || t.Delivery != NoDelivery {
		return nil
	}
	if prev != nil && (prev.outgoing || prev.staticInput || prev.directInput) {
		prev = nil
	}
	// A published row can keep its input snapshot across streamed deltas
	// even when guidance exceeds the provisional feed's snapshot limit.
	published := key.generation != 0 && (m.slot != m.id || key.catalog != 0) && key.resources != 0
	if t.Reply.Status.Active() && (len(t.Segments) <= maxProjectedItems || published) {
		frame := key
		// Explicit in-place notifications wake the block source directly.
		frame.elapsed, frame.generation, frame.catalog, frame.invalidation = 0, 0, 0, 0
		// Bound blocks observe the current resource revision themselves.
		// A window panel also binds its own details and keeps the action
		// scope in frame.docked. Only inputs with captured resolvers still
		// need to replace that panel's row when its resources change.
		if !key.preview && !hasFilePreview(t.Files) && (m.slot == m.id || m.panelInputBound(t)) {
			frame.resources = 0
		}
		if prev != nil && prev.bound && prev.status == t.Reply.Status && prev.key == frame && sameInput() {
			return prev
		}
		next := &publishedRow{bound: true, key: frame, status: t.Reply.Status, revision: revision}
		if next.input.capture(t.Images, t.Files) {
			next.guidance.captureSegments(m, t)
			next.extras = m.inputExtras(t.ID, t.ExternalSender, t.Origin, t.Marker)
			return next
		}
	}
	if t.Reply.Status.Active() {
		key.elapsed = t.Reply.PhaseElapsed.Truncate(time.Second)
	}
	if !direct && !key.preview && prev != nil && !prev.bound && prev.status == t.Reply.Status && prev.key == key && (!prev.history || sameInput()) {
		return prev
	}
	// Expanded and long histories can outlive many publications from a
	// sibling. Compare the visible payload before retiring their controls.
	r := &t.Reply
	history := (direct || key.resources != 0) && !r.Status.Active() && r.Phase == PhaseNone
	if history && prev != nil && prev.history && prev.status == r.Status {
		old := prev.key
		// A notification requires checking the snapshot, even if the feed
		// version is unchanged. Retire the row only on a visible change or
		// a different action target or resource binding.
		old.generation, old.invalidation = key.generation, key.invalidation
		if m.slot == m.id {
			old.catalog = key.catalog
		}
		promote := old.preview && !key.preview && published
		if promote {
			old.preview, old.resources = false, key.resources
			// The preview and feed must still have the same panel, action
			// target and chrome. Avatar and permission bindings follow the
			// new speaker catalog and writable state independently.
			old.catalog, old.docked.readonly = key.catalog, key.docked.readonly
		}
		if old == key && sameInput() && slices.Equal(prev.citations, r.Citations) {
			var same bool
			if promote {
				same = m.promotePreview(t, prev, key.resources)
			} else {
				same = compareBlocks(prev.blocks, r.Blocks, blockBindings{children: true, work: prev.boundWork})
			}
			if same {
				prev.key = key
				return prev
			}
		}
	}
	next := &publishedRow{key: key, status: r.Status, revision: revision}
	if history && m.slot != m.id {
		// Only classify on a snapshot miss. A changing sibling must not
		// reparse an old table or diagram on every token.
		for i := range r.Blocks {
			b := &r.Blocks[i]
			if b.Kind != TextBlock {
				continue
			}
			for lang := range fenceLanguages(b.Text) {
				if lang == "" || lang == "card" || lang == "mermaid" {
					continue
				}
				// Existing plugin fences follow their own renderer. An
				// ordinary code block only needs a new binding if its
				// language becomes a plugin after this publication.
				if !m.registeredFence(lang) {
					next.fences = append(next.fences, lang)
				}
			}
		}
	}
	// Terminal calls and errors in the work prefix can move between
	// sections on fold. Empty call groups have no work to bind.
	bindings := blockBindings{work: history && published && !slices.ContainsFunc(r.Blocks, func(b Block) bool {
		return b.Kind == ToolsBlock && len(b.Calls) == 0
	}) && !slices.ContainsFunc(r.Blocks[:AnswerFrom(r.Blocks)], func(b Block) bool {
		return b.Kind == ErrorBlock || b.Kind == ToolsBlock && slices.ContainsFunc(b.Calls, func(c Call) bool { return c.Terminal })
	})}
	if history && next.input.capture(t.Images, t.Files) && bindings.capture(&next.blocks, r.Blocks, key.resources) {
		next.guidance.captureSegments(m, t)
		next.history = true
		next.boundWork = bindings.work
		next.extras = m.inputExtras(t.ID, t.ExternalSender, t.Origin, t.Marker)
		next.citations = slices.Clone(r.Citations)
	} else if direct {
		return nil
	}
	return next
}

func (m *sessionMount) presentation(i int) textPresentation {
	t, s := &m.turns[i], m.rowSession()
	r := &t.Reply
	return textPresentation{
		invalidation: m.invalidation, speakers: s.speakerMode(), user: t.User,
		sent: t.Sent, finished: r.Finished, elapsed: r.Elapsed, notice: r.Notice,
		compact:   m.state.CompactDisplay,
		hideMenus: s.HideTurnMenus, hideChanges: s.HideTurnChanges,
		anchor: m.state.anchorsMD[m.id],
	}
}
