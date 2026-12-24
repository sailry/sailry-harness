package conversation

import (
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A publication may change several independent pieces of one mounted turn.
// Keep the list cell, input, selection and disclosure owners alive. Only a
// change to a section's length reaches For, and each child observes its own
// visible values (including mutations to recycled slices).
type replyBinding struct {
	// Scoped to this row. Changing the preview owner replaces the binding.
	previewResource uint64
	mount           *sessionMount
	status          RunStatus
	id              string
	cache           *turnCache
}

// A direct projection can replay plain text and work without a feed
// revision. Only bind self-contained blocks: an opaque resource or loader
// may change its target without changing any displayed text.
func (m *sessionMount) dataReply(t *Turn) bool {
	s, r := m.rowSession(), &t.Reply
	if _, versioned := m.actions.(interface{ TranscriptGeneration() uint64 }); versioned ||
		(r.Status != Running && r.Status != Stopping) || t.Compaction != nil || t.Arriving || t.InputOnly || t.Delivery != NoDelivery ||
		len(t.Images)+len(t.Files)+len(t.Segments)+len(r.Citations) != 0 || s.Embed != nil || s.ResolveImage != nil || s.ResolveVideo != nil ||
		len(s.MarkdownBlocks) != 0 || len(m.state.MarkdownBlocks) != 0 {
		return false
	}
	bind := len(r.Blocks) == 0
	for i := range r.Blocks {
		b := &r.Blocks[i]
		switch b.Kind {
		case ChildrenBlock, ToolsBlock, RetryBlock, QuestionBlock:
			bind = true
			for j := range b.Calls {
				call := &b.Calls[j]
				if call.Load != nil || call.BackgroundDetail != nil || call.Output != nil && (call.Output.Copy != nil || call.Output.AttachCards != nil) {
					return false
				}
			}
		case TextBlock:
			if !inlineReply(b.Text) {
				return false
			}
			// A dialog or toolbar can republish identical text without
			// appending anything. The append-only fast path cannot retain
			// that row when there is no feed revision.
			if !unversionedResources(*b) {
				bind = true
			}
		case ReasoningBlock, ProgressBlock:
			bind = true
		default:
			return false
		}
	}
	return bind
}

// A provisional transcript has no feed revision. Finished retries, errors
// and citations can still be compared by value when they have no external
// bindings. Keep mutable resources and widget callbacks on the live path.
func (m *sessionMount) directHistory(t *Turn, prev *publishedRow) bool {
	s, r := m.rowSession(), &t.Reply
	if r.Status.Active() || r.Phase != PhaseNone || r.Waiting != 0 || r.LoginRecovery || r.PhaseElapsed != 0 ||
		t.Arriving || t.InputOnly || t.Delivery != NoDelivery || t.Editing != nil || t.Compaction != nil ||
		t.ExternalSender != nil || t.Origin != nil || t.Marker != nil || len(t.Segments)+len(t.Images)+len(t.Files) != 0 ||
		len(r.Blocks) > maxProjectedItems || len(r.Citations) > maxProjectedItems ||
		len(m.state.turnReferences(m.id, s, t.ID)) != 0 {
		return false
	}
	// The live host installs resolvers before it has a feed. Plain rows
	// never use them. Citations can introduce links even when the
	// Markdown source itself contains none.
	resolvers := s.Embed != nil || s.OpenTurnLink != nil || m.state.Embed != nil
	if resolvers && len(r.Citations) != 0 {
		return false
	}
	for i := range r.Blocks {
		b := &r.Blocks[i]
		switch b.Kind {
		case TextBlock:
			// Reuse the classification of a plain fence until its source
			// changes. A custom renderer can change independently of text.
			known := prev != nil && prev.history && prev.key.resources == 0 && prev.key.target == m.actions &&
				i < len(prev.blocks) && prev.blocks[i].Kind == TextBlock && prev.blocks[i].Text == b.Text &&
				len(s.MarkdownBlocks)+len(m.state.MarkdownBlocks) == 0
			if !known && (strings.ContainsAny(b.Text, "[<") || strings.Contains(b.Text, "://") || m.customFence(b.Text)) {
				return false
			}
		case ToolsBlock, ChildrenBlock:
			// captureBlocks rejects loaders and callbacks without an owner.
			// Inline media descriptors can be compared by value when they
			// do not rely on a host resolver.
			for _, call := range b.Calls {
				if m.state.toolCards[m.id][call.ID] != nil || call.Output != nil && len(call.Output.Images) != 0 && s.ResolveImage != nil {
					return false
				}
			}
		case ImagesBlock:
			if s.ResolveImage != nil {
				return false
			}
		case FilesBlock:
			if s.ResolveVideo != nil && videoBlock(*b) {
				return false
			}
			for _, f := range b.Files {
				if f.Image != nil && s.ResolveImage != nil {
					return false
				}
			}
		case ReasoningBlock, ProgressBlock, RetryBlock, QuestionBlock, SearchBlock, ErrorBlock, LimitBlock, CompactionBlock:
		default:
			return false
		}
	}
	return true
}

type phaseLine struct {
	visible bool
	phase   Phase
	waiting int
	login   bool
}

type replyView struct {
	identity                  replyIdentity
	hasWork, shimmer          bool
	before, trailing, compact phaseLine
	work, answer, failures    []blockItem
	phase                     Phase
	resource                  uint64
}

func (b *replyBinding) project(key string, segment int, latest, open bool) *replyView {
	m := b.mount
	v := &replyView{}
	i := b.cache.index()
	s := m.rowSession()
	if i < 0 || s == nil {
		return v
	}
	t := &m.turns[i]
	r := &t.Reply
	blocks := cited(r.Blocks, r.Citations)
	if len(t.Segments) != 0 {
		if segment >= len(t.Segments) {
			return v
		}
		end := len(blocks)
		if segment+1 < len(t.Segments) {
			end = t.Segments[segment+1].From
		}
		if from := t.Segments[segment].From; from >= 0 && from <= end && end <= len(blocks) {
			blocks = blocks[from:end]
		} else {
			return v
		}
	}
	speaker, role := replySpeaker(blocks)
	if m.slot != m.id {
		v.identity = speakerIdentity(blocks, speaker, role, s.speakerMode(), s.DefaultSpeaker)
	}
	workText, answerText := replyTextKeys(key, blocks, speaker)
	if speaker != "" {
		blocks = withoutSpeaker(blocks, speaker)
	}
	parts := partitionReply(blocks, open)
	v.hasWork = parts.hasWork
	video := s.ResolveVideo != nil
	walkBlocks("work-"+key, parts.work, workText, video, func(item blockItem) { v.work = append(v.work, item) })
	if b.status.Active() {
		walkBlocks(key, parts.answer, answerText, video, func(item blockItem) { v.answer = append(v.answer, item) })
		walkBlocks(key+"-errors", parts.failures, nil, video, func(item blockItem) { v.failures = append(v.failures, item) })
	}
	if latest && b.status != Unsynced {
		v.phase = r.Phase
		line := phaseLine{true, r.Phase, r.Waiting, r.LoginRecovery}
		if showPhase(r, parts) {
			if r.Phase == Compacting {
				v.compact = line
			} else {
				v.before = line
			}
		}
		if (r.Phase == PhaseNone || r.Phase == Thinking) && len(parts.answer) > 0 && !parts.runningToolVisible() {
			v.trailing = line
		}
		v.shimmer = r.Phase == ExecutingTool && !parts.runningToolVisible()
	}
	if b.previewResource != 0 {
		v.resource = b.previewResource
	} else if m.slot != m.id {
		if host, ok := m.actions.(dockedResources); ok {
			v.resource, _ = host.DockedResourceRevision()
		}
	} else if host, ok := m.actions.(transcriptResources); ok {
		v.resource = host.TranscriptResourceRevision()
	}
	return v
}

// Versioned feeds can publish control changes or clock ticks without
// changing the work behind an open disclosure.
func (b *replyBinding) source() func() {
	m := b.mount
	type version struct {
		generation, page, resource, invalidation uint64
		phase                                    Phase
		waiting                                  int
		login                                    bool
	}
	source := ui.NewMemo(func() version {
		revision := m.revision.Get()
		i := b.cache.index()
		if i < 0 {
			return version{}
		}
		host, ok := m.actions.(publishedTranscript)
		if !ok || m.slot != m.id {
			return version{generation: revision}
		}
		r := &m.turns[i].Reply
		v := version{
			generation: host.TranscriptGeneration(), page: host.TranscriptPageRevision(),
			resource: host.TranscriptResourceRevision(), invalidation: m.invalidation,
			phase: r.Phase, waiting: r.Waiting, login: r.LoginRecovery,
		}
		if v.generation == 0 || v.page == 0 {
			v.invalidation = revision
		}
		return v
	})
	return func() { source.Get() }
}

func (b *replyBinding) part(c *ui.Context, key string, segment int, latest bool) {
	m, s := b.mount, b.mount.state
	status := b.status
	if !latest {
		status = Completed
	}
	workKey := "work-" + key
	open := b.cache.workOpen(workKey, true)
	scope := s.contentScope()
	source := b.source()
	view := ui.NewMemo(func() *replyView {
		source()
		return b.project(key, segment, latest, open())
	})
	hasWork := ui.NewMemo(func() bool { return view.Get().hasWork })
	shimmer := ui.NewMemo(func() bool { return view.Get().shimmer })
	phase := func(read func() phaseLine) {
		line := ui.NewMemo(read)
		ui.Dynamic(func() {
			p := line.Get()
			if !p.visible {
				return
			}
			r := Reply{Status: status, Phase: p.phase, Waiting: p.waiting, LoginRecovery: p.login}
			if p.phase == Compacting && b.cache.phaseElapsed != nil {
				r.PhaseElapsed = b.cache.phaseElapsed()
			}
			phaseRow(c, &r, b.id, m.actions)
		})
	}
	section := func(name, turn string, items func(*replyView) []blockItem) {
		b.section(c, scope, view, latest, name, turn, items)
	}
	render := func(speaker string) {
		ui.Column().Key("reply").Style(st.Dynamic(func() st.Attr {
			if hasWork.Get() {
				return st.Gap(workGap)
			}
			return st.Gap(8)
		})).Children(func() {
			ui.Column().Style(st.Gap(replyHeaderGap)).Children(func() {
				ui.Dynamic(func() {
					scope(func() { s.replyHeader(c, status, speaker, workKey, latest, hasWork.Get(), open(), 0, shimmer.Get) })
				})
				phase(func() phaseLine { return view.Get().before })
				section("work-body", workKey, func(v *replyView) []blockItem { return v.work })
			})
			section("answer", key, func(v *replyView) []blockItem { return v.answer })
			phase(func() phaseLine { return view.Get().trailing })
			section("errors", key+"-errors", func(v *replyView) []blockItem { return v.failures })
			phase(func() phaseLine { return view.Get().compact })
		})
	}
	if m.slot == m.id {
		render("")
		return
	}
	// Guidance can split one run into replies with different speakers.
	identity := ui.NewMemo(func() replyIdentity { return view.Get().identity })
	ui.Dynamic(func() {
		who := identity.Get()
		scope(func() {
			m.withSession(func() {
				if s.defaultSpeakerAvatar != nil {
					s.defaultSpeakerAvatar = m.dockedAvatar
				}
				s.speakerReply(c, who, latest, b.status, func() { render(who.name) })
			})
		})
	})
}

// History rows own their answer independently. Build work only
// while open and read it from the latest turn, even after a page prepend.
func (b *replyBinding) historyWork(c *ui.Context, key string, segment int, open func() bool) {
	source := b.source()
	view := ui.NewMemo(func() *replyView {
		if !open() {
			return nil
		}
		source()
		return b.project(key, segment, false, true)
	})
	b.section(c, b.mount.state.contentScope(), view, false, "work-body", "work-"+key, func(v *replyView) []blockItem {
		if v == nil {
			return nil
		}
		return v.work
	})
}

func (b *replyBinding) section(c *ui.Context, scope func(func()), view *ui.Memo[*replyView], latest bool, name, turn string, items func(*replyView) []blockItem) {
	var query func() string
	if name == "answer" {
		query = b.cache.query
	}
	count := ui.NewMemo(func() int { return len(items(view.Get())) })
	ui.Show(func() bool { return count.Get() > 0 }, func() {
		ui.Column().Key(name).Style(st.Gap(workGap)).Children(func() {
			ui.For(func() []int {
				keys := make([]int, count.Get())
				for i := range keys {
					keys[i] = i
				}
				return keys
			}, func(i int) int { return i }, func(i int) {
				b.block(c, scope, turn, query, func() (blockItem, Phase, bool, uint64) {
					v := view.Get()
					list := items(v)
					if i >= len(list) {
						return blockItem{}, PhaseNone, false, 0
					}
					active := latest && b.status.Active() && b.status != Unsynced && (name == "answer" || name == "work-body" && len(v.answer)+len(v.failures) == 0)
					return list[i], v.phase, active, v.resource
				})
			})
		})
	})
}

func (b *replyBinding) block(c *ui.Context, scope func(func()), turn string, query func() string, read func() (blockItem, Phase, bool, uint64)) {
	m, s := b.mount, b.mount.state
	type shape struct {
		key, motion        string
		resource, delivery uint64
		kind               BlockKind
		active, videos     bool
		detail             bool
		phase              Phase
	}
	var snapshot []Block
	var previous *Block
	var previousResource uint64
	// A draft can become committed text while the run is still waiting
	// for its finish event. Let Markdown finish in place during that gap.
	text := ui.NewMemo(func() blockText {
		item, phase, live, _ := read()
		return blockText{item.b.Text, live && item.last && phase == Generating}
	})
	content := ui.NewMemo(func() *Block {
		item, _, _, resource := read()
		block := item.b
		if block.Kind == TextBlock {
			block.Text = ""
		}
		blocks := []Block{block}
		if previous != nil && (previousResource == resource || block.Kind != ToolsBlock || !unversionedResources(block)) && compareBlocks(snapshot, blocks, blockBindings{children: true}) {
			return previous
		}
		if captureBlocks(&snapshot, blocks, resource) {
			previousResource = resource
			previous = &snapshot[0]
			return previous
		}
		previous = nil
		return &block
	})
	layout := ui.NewMemo(func() shape {
		item, phase, live, resource := read()
		x := shape{key: item.key, motion: item.motionKey, kind: item.b.Kind, videos: item.videos}
		switch item.b.Kind {
		case TextBlock:
			if strings.ContainsAny(item.b.Text, "[<") || strings.Contains(item.b.Text, "://") {
				x.resource = resource
			}
		case ReasoningBlock:
			x.active = live && item.last && phase == Thinking
		case RetryBlock:
			x.detail = item.b.Retry != nil && item.b.Retry.Detail != ""
		case ProgressBlock:
			x.active = live
		case ToolsBlock:
			// A batch of plain tool summaries has no loader or media to
			// rebind when a different tool changes the page's resources.
			if resource != 0 && (unversionedResources(item.b) || s.hasToolCard(m.id, item.b.Calls)) {
				x.resource = resource
			}
		case ImagesBlock, FilesBlock:
			x.resource = resource
		}
		// With no resource guarantee, an unchanged ID or label can still
		// point at a new loader. Refresh only the block that captures it.
		if resource == 0 && unversionedResources(item.b) {
			x.delivery = m.revision.Get()
		}
		if x.active && x.kind != ProgressBlock {
			x.phase = phase
		}
		return x
	})
	shimmer := b.status == Running || b.status == Stopping
	ui.Dynamic(func() {
		x := layout.Get()
		if x.key == "" {
			return
		}
		scope(func() {
			m.withSession(func() {
				if x.kind == ToolsBlock || x.kind == RetryBlock {
					row := ui.Column().Key(x.key)
					if b.cache.enterBlock(x.motion, x.kind) {
						row.Style(blockEnter)
					}
					row.Children(func() {
						if x.kind == ToolsBlock {
							s.boundTools(c, func() []Call { return content.Get().Calls }, shimmer)
							return
						}
						// Keep the button and any open provider details mounted as
						// progress changes or a response starts below this row.
						retry := ui.NewMemo(func() retryView {
							item, phase, live, _ := read()
							if item.b.Retry == nil {
								return retryView{}
							}
							return retryView{*item.b.Retry, live && item.last && phase == AwaitingResponse}
						})
						s.retry(c, x.key, x.detail, retry.Get)
					})
					return
				}
				item := blockItem{key: x.key, motionKey: x.motion, b: *content.Get(), videos: x.videos, last: true}
				// The turn already owns selection. Late mounts discover selected
				// elements directly, without retaining detached paragraphs.
				spans := s.spans
				s.spans = nil
				defer func() { s.spans = spans }()
				s.drawBlock(c, turn, item, x.active, shimmer, false, x.phase, m.actions, text.Get, query)
			})
		})
	})
}

func (s *State) hasToolCard(session string, calls []Call) bool {
	cards := s.toolCards[session]
	if len(cards) != 0 {
		for i := range calls {
			if cards[calls[i].ID] != nil {
				return true
			}
		}
	}
	return false
}

func unversionedResources(b Block) bool {
	switch b.Kind {
	case ImagesBlock, FilesBlock:
		return true
	case TextBlock:
		return strings.ContainsAny(b.Text, "[<") || strings.Contains(b.Text, "://") || strings.Contains(b.Text, "```") || strings.Contains(b.Text, "~~~")
	case ToolsBlock, ChildrenBlock:
		for i := range b.Calls {
			call := &b.Calls[i]
			if call.Load != nil || call.BackgroundDetail != nil || call.Output != nil && (call.Output.Copy != nil || call.Output.AttachCards != nil || len(call.Output.Images)+len(call.Output.Publications) != 0) {
				return true
			}
		}
	}
	return false
}
