//go:build !mygo1

// Package composer is the message composer under the transcript: the queue
// strip, the attachment chips, the draft with its inline reference chips and
// the @ and / pickers, the toolbar (attach, mode, permission, the model chip
// and its controls, dictation, send and stop), and the context bar (project
// and worktree, usage).
//
// Custom drawing, each for a verified MyGo gap: the model controls' effort
// track (track.go: MyGo's StepSlider has no gradient fill or step dots),
// the dictation level meter (four bars of live levels), and the inline
// reference chips, which are MyGo TextRanges (a text area draws no inline
// elements).
package composer

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Efforts are the default reasoning levels the picker steps through, for a
// model that lists none. The reference shows their raw names, untranslated.
var Efforts = []string{"minimal", "low", "medium", "high", "xhigh"}

// Width is the composer's maximum width, the transcript's too.
const Width = theme.ContentWidth

// Widths under which the toolbar folds: below compactWidth mode, permission
// and the model go into the settings popover; discussions (with mode and
// permission hidden) stay expanded down to discussionCompactWidth; below
// iconWidth the context bar's project and worktree go there too.
const (
	compactWidth           = 480
	discussionCompactWidth = 320
	iconWidth              = 380
	lockedProjectWidth     = 600
)

func (s *State) compactThreshold(ctx *Context) float32 {
	if ctx != nil && ctx.modeHidden() {
		return discussionCompactWidth
	}
	return compactWidth
}

func (s *State) isCompact(ctx *Context) bool {
	return s.width > 0 && s.width < s.compactThreshold(ctx)
}

// aboveGap is the space between a host's AboveSlot row and the input surface.
const aboveGap = 8
const welcomeFooterHeight = 40

// WelcomeStrip shares the space above an empty draft between the starter
// cards and a setup notice (for example when a Bot needs a model).
type WelcomeStrip struct {
	Height float32
	Draw   func(*ui.Context)
}

// State is the composer's part of the app state: the draft and the
// choices the user makes for it, kept per conversation, and which of its
// popovers show.
type State struct {
	// later is what a key or a paste asked of a frame: their callbacks run
	// between frames, where the context shows no toast and has no locale.
	later             []func(*ui.Context)
	pluginControls    func(*ui.Context, string, ControlPlace)
	pluginCommand     func(Reference) (string, bool)
	statusCallbacks   *StatusCallbacks
	ActivityCallbacks *ActivityCallbacks
	Draft             string
	Model             string  // the chosen Model's ID
	Effort            float64 // index into the chosen model's efforts
	Running           bool    // a reply is running: Stop replaces Send
	// Thinking: the running reply has shown nothing of its answer yet; the
	// border beam shows meanwhile.
	Thinking bool
	// Stoppable: the reply ended but the conversation's subagents still run.
	// While the draft is empty Stop replaces Send and stops them.
	Stoppable bool
	// Searching is set by the page while its search bar shows: Escape
	// closes the bar before it reaches the composer.
	Searching bool
	// Metrics are the usage figures the context meter's summary lists, nil
	// for none: a sample conversation's own usage, a live session's
	// providers' quotas and its statistics and footer slots.
	Metrics func(c *ui.Context) conversation.MetricSet
	// Indicator builds the context meter left of the model chip
	// (conversation ContextMeter), nil for none: a draft has no session.
	// Packages' rings are Context.Indicators.
	Indicator func(c *ui.Context)
	// Meter is the context meter's popover state.
	Meter conversation.ContextMeterState

	Mode         Mode
	Permission   Permission
	Features     map[string]string // feature ID → option ID
	Team         string            // "" runs the model or Role alone
	Role         string            // "" runs the model or Team alone
	MemberModels map[string]*MemberModel
	SelectTeam   func(string) bool
	SelectRole   func(string) bool
	TeamLocked   bool
	// Host, Project and Worktree locate the draft (IDs; Worktree a branch).
	Host, Project, Worktree string
	attachmentCallbacks     *AttachmentCallbacks
	referenceChildren       func(Reference) ([]Reference, bool)
	referencePickerOpen     func()
	referenceVisible        bool
	Attachments             []*Attachment
	References              []Reference // chipped into the draft
	referenceDraft          string      // draft at the last tracked chip edit
	prevSel                 [2]int      // last observed draft selection (rune offsets)
	arrowMoved              bool        // true when last selection change came from Left/Right keys
	draftLines              ui.TextLines
	Dictation               Dictation
	recovery                draftRecovery

	view               attachmentViewer // the image viewer over the draft's pictures
	picker             bool             // the model controls are open
	layer              layer
	switchingExecution bool                 // true when layerModels switches execution mode (model / Bot / group)
	member             string               // the team member whose model the controls set
	modelPickerState   kit.ModelPickerState // shared Scheme 1 model picker state
	settings           bool                 // the compact settings popover
	page               settingsPage
	width              float32 // the toolbar's width last frame

	menus         map[string]string // this composer's menu IDs (menuID)
	projectPicker bool

	in         interaction
	act        activity
	queue      queueState
	queueOpen  bool      // the queue tray's rows show: folded until the user unfolds it; kept while the queue empties
	queueBox   ui.Handle // the queue tray, whose height last frame is the room it takes over the surface
	noticeBox  ui.Handle // the notice tray stacked over the queue/surface
	ref        refState
	caret      int // a caret to put in the draft next frame, -1 for none
	focus      bool
	area       ui.Element
	draftInput ui.Handle
	pluginEdit pluginEditState
}

func New(model string) *State {
	return &State{Model: model, Effort: 2, caret: -1, Features: map[string]string{}}
}

// MoveInputTo transfers editor input without copying a recipient, execution
// location, model, permission or any live callbacks.
func (s *State) MoveInputTo(dst *State) bool {
	if s == dst || s.pluginEdit.composing || s.pluginEdit.pending != nil || !dst.Idle() || s.Dictation.Phase != Idle {
		return false
	}
	dst.Draft, dst.References, dst.Attachments = s.Draft, s.References, s.Attachments
	dst.referenceDraft, dst.caret = s.referenceDraft, len([]rune(s.Draft))
	s.clear()
	dst.Focus()
	return true
}

// Focus puts the keyboard focus in the draft at the next frame that builds
// the composer: New session over the draft already shown asks for it.
func (s *State) Focus() { s.focus = true }

// EmptyDraftFocused lets pane shortcuts use selection keys only when the
// editor has no text or pending IME input to select.
func (s *State) EmptyDraftFocused(c *ui.Context) bool {
	return s.draftInput.Focused(c) && s.Draft == "" && !s.pluginEdit.composing
}

// FillPrompt places text in the native editor and focuses its end. It never
// submits a turn. IME composition retains ownership of its pending edit.
func (s *State) FillPrompt(text string) bool {
	if s.pluginEdit.composing || strings.TrimSpace(text) == "" {
		return false
	}
	s.Draft = text
	s.ref = refState{}
	s.pluginEdit.pending = nil
	s.caret = len([]rune(text))
	s.Focus()
	return true
}

// OpenModels is the ModelControls shortcut: it opens the model controls, or
// the Node's model settings while no model is offered. A read-only composer
// does nothing.
func (s *State) OpenModels(ctx *Context) {
	switch {
	case ctx.Readonly || ctx.Child:
	case len(ctx.Models) == 0:
		if ctx.SelectModel != nil {
			ctx.SelectModel()
		}
	default:
		s.picker, s.layer = true, layerMain
	}
}

// inFrame runs fn with a context that is building a frame: now when c is,
// in the next frame when c is called from a key's or a paste's callback.
func (s *State) inFrame(c *ui.Context, fn func(*ui.Context)) {
	if c.Valid() {
		fn(c)
		return
	}
	s.later = append(s.later, fn)
	c.Invalidate()
}

// Chosen returns the model chosen, the first one when the ID is unknown.
func (s *State) Chosen(models []Model) Model {
	for _, m := range models {
		if m.ID == s.Model {
			return m
		}
	}
	if len(models) == 0 {
		return Model{}
	}
	return models[0]
}

// EffortName is the fixed effort retained in the model configuration, even
// when a native long task temporarily takes over reasoning for one send.
func (s *State) EffortName(c *ui.Context, m Model) string {
	list := efforts(m)
	if len(list) == 0 {
		return i18n.T(c, "composer_effort_unavailable")
	}
	return list[min(max(int(s.Effort), 0), len(list)-1)]
}

// efforts are the levels a model takes, none without reasoning.
func efforts(m Model) []string {
	switch {
	case !m.Reasoning:
		return nil
	case len(m.Efforts) > 0:
		return m.Efforts
	}
	return Efforts
}

func (ctx *Context) longTaskEnabled() bool {
	return ctx.LongTaskMode != nil && *ctx.LongTaskMode
}

func (s *State) longTaskAvailable(ctx *Context) bool {
	return s.canRunLongTask(ctx, s.Chosen(ctx.Models))
}

func (s *State) canRunLongTask(ctx *Context, m Model) bool {
	return ctx.LongTaskMode != nil && !ctx.Child && !ctx.Readonly &&
		(ctx.modeHidden() || s.Mode != Plan) && len(ctx.Models) != 0 && !m.NoTools
}

// Persistent is a turn mode, never a saved effort. Discussion drafts can
// dispatch to a different executor, so their model controls stay unchanged.
func (s *State) nativeLongTask(ctx *Context, m Model) bool {
	return ctx.LongTaskMode != nil && m.LongTaskDriver != "" && !ctx.modeHidden() &&
		(ctx.ActiveLongTask || !s.Running && ctx.longTaskEnabled() && s.canRunLongTask(ctx, m))
}

// message is the draft as Send and Queue take it.
func (s *State) message(ctx *Context) Message {
	m := s.Chosen(ctx.Models)
	effort := ""
	if list := efforts(m); len(list) > 0 {
		effort = s.EffortName(nil, m)
	}
	msg := Message{LongTask: ctx.longTaskEnabled() && s.canRunLongTask(ctx, m), Text: strings.TrimSpace(s.Draft), Attachments: slices.Clone(s.Attachments), References: s.active(),
		Mode: s.Mode, Permission: s.Permission, Model: s.Model, Effort: effort, Features: s.Features, Team: s.Team,
		draftText: s.Draft, draftHost: s.Host}
	if ctx.modeHidden() {
		// Hidden controls carry nothing: standard and asking first, whatever
		// the draft kept from before. A discussion also runs the model alone.
		msg.Mode, msg.Permission = Code, AskFirst
	}
	if ctx.DiscussionOnly {
		msg.Team = ""
	}
	if ctx.GroupMemberMentions && len(msg.References) > 1 {
		// Roster shortcuts and mid-draft edits can insert a later choice before
		// earlier ones. Send the selected identities in visible reading order.
		first := make(map[rowKey]int, len(msg.References))
		for _, span := range s.chipOccurrences() {
			key := refKey(span.ref)
			if _, seen := first[key]; !seen {
				first[key] = span.start
			}
		}
		slices.SortStableFunc(msg.References, func(a, b Reference) int { return first[refKey(a)] - first[refKey(b)] })
	}
	if ctx.ExecutorMentions {
		// The @name stays in Text; nobody but the assistant is addressed.
		msg.References = slices.DeleteFunc(msg.References, Reference.isRecipient)
	}
	return msg
}

// Reply is text another surface of the conversation sends, such as a
// document form's answers: the composer's model, mode and permission
// without its draft, files or references.
func (s *State) Reply(models []Model, text string) Message {
	m := s.message(&Context{Models: models})
	m.Text, m.Attachments, m.References, m.draftText, m.draftHost = text, nil, nil, "", ""
	return m
}

// clear empties the draft once it was sent or queued.
func (s *State) clear() {
	s.Draft, s.Attachments, s.References = "", nil, nil
	s.ref = refState{}
	s.view.close()
}

// hasInput reports whether the draft has anything to send: text, a file or a
// reference.
func (s *State) hasInput() bool {
	return strings.TrimSpace(s.Draft) != "" || len(s.Attachments) > 0 || slices.ContainsFunc(s.References, s.chipped)
}

// sendable reports whether the files are all on the host.
func (s *State) sendable() bool {
	for _, a := range s.Attachments {
		if a.Status != Ready {
			return false
		}
	}
	return true
}

// deliverable reports whether the draft may go now: it has input, its files
// are on the host, and nothing holds it (send_blocked). A draft that would
// start a turn needs a model to run it; one that joins the running reply
// uses that turn's.
func (s *State) deliverable(ctx *Context) bool {
	return s.readyForDelivery(ctx, s.Running && !ctx.EnterQueuesWhenRunning)
}

func (s *State) readyForDelivery(ctx *Context, guiding bool) bool {
	if s.Dictation.Phase != Idle || !s.hasInput() || !s.sendable() || ctx.Readonly || ctx.SendBlocked {
		return false
	}
	if guiding {
		return true
	}
	return (s.Running || len(ctx.Models) > 0) && (!ctx.longTaskEnabled() || s.longTaskAvailable(ctx))
}

// View builds the composer: the capsules of what the run waits on, the
// queue strip, the input surface with its chips, draft and toolbar, and
// the context bar. The page builds it under the transcript.
func View(c *ui.Context, s *State, ctx *Context, actions Actions) {
	for len(s.later) > 0 {
		next := s.later[0]
		s.later[0] = nil
		s.later = s.later[1:]
		next(c)
	}
	// submit sends the draft, or guides the running reply with it
	// (Delivery::enter), and reports whether it went.
	submit := func() bool {
		// A draft that is the /new command starts a fresh conversation session.
		if isNewSessionCommand(s.Draft) && canStartNewSession(ctx) && !ctx.Readonly {
			s.clear()
			ctx.NewSession()
			return true
		}
		// A draft that is the /compact command compacts, with the text
		// after it as the focus, and is not a message (send_draft).
		if focus, typed := compactFocus(s.Draft); typed && compacts(ctx) && !ctx.Readonly {
			s.clear()
			s.compact(ctx, actions, focus)
			return true
		}
		if !s.deliverable(ctx) {
			return false
		}
		msg := s.message(ctx)
		s.clear()
		if s.Running {
			if ctx.EnterQueuesWhenRunning {
				actions.Queue(msg)
			} else {
				msg.LongTask = false
				actions.Guide(msg)
			}
		} else {
			actions.Send(msg)
		}
		return true
	}
	if ctx.Child {
		// A delegated session has no composer; it still receives queued
		// guidance, so its queue tray stays, read-only.
		if len(ctx.Queue) > 0 || s.queue.editing != "" {
			ui.Column(c.Key("composer")).FillWidth().MaxWidth(Width).Margin(0, ui.Auto).Padding(8, 24, 16, 24).Children(func() {
				s.queueTray(c, ctx, actions)
			})
		}
		return
	}
	s.syncReferences()
	s.dropChipped(actions)
	s.offer(ctx.Interactions.Approvals, ctx.Interactions.Question)
	width, gutter := float32(Width), float32(24)
	if ctx.MaxWidth > 0 {
		width, gutter = ctx.MaxWidth, 0
	}
	showContext := !ctx.Docked || ctx.WorkspaceProject != nil
	bottom := float32(16)
	if showContext && ctx.Welcome == nil {
		// The context row already has breathing room below its controls.
		bottom = 8
	}
	ui.Column(c.Key("composer")).FillWidth().MaxWidth(width).Margin(0, ui.Auto).Padding(8, gutter, bottom, gutter).Gap(8).Children(func() {
		s.activity(c, ctx, actions)
		// the queue tray and the reference picker over the surface, the context bar
		// under it.
		ui.Column(c.Key("stack")).FillWidth().Shrink(0).Children(func() {
			if strip := ctx.Welcome; strip != nil {
				ui.Column(c.Key("welcome-strip")).FillWidth().MinHeight(strip.Height).Justify(ui.End).Children(func() {
					if strip.Draw != nil && (ctx.Notice == nil || ctx.inlineModelHint()) {
						strip.Draw(c.Key("starters"))
					}
					s.noticeTray(c, ctx)
				})
			} else {
				if ctx.AboveSlot != nil {
					ui.Column(c.Key("above")).FillWidth().MinWidth(0).Margin(0, 0, aboveGap, 0).Children(func() { ctx.AboveSlot(c.Key("native-above")) })
				}
				s.noticeTray(c, ctx)
			}
			s.queueTray(c, ctx, actions)
			surface := s.surface(c, ctx, actions, submit)
			s.referencePicker(c, ctx, actions, surface)
			if ctx.Welcome != nil && ctx.Docked {
				ui.Box(c.Key("reserved-context")).Height(welcomeFooterHeight).Shrink(0).PassThrough()
			} else if showContext {
				s.contextBar(c, ctx, actions)
			}
		})
	})
}

// surfaceFill is the composer's neutral base: the muted fill,
// and in dark mode the hover tint over it, a step brighter than the page's
// cards so the input reads as the surface to type on.
func surfaceFill(p *theme.Palette) ui.Color {
	if p.Dark {
		return p.Hover.Over(p.Muted)
	}
	return p.Muted
}

// composerFill is the surface's fill under the theme variant's composer
// color, shared by the capsules above it so both read as one material.
func composerFill(p *theme.Palette) ui.Color {
	if p.Dark && p.Variant == nil {
		return kit.RaisedFill(p, kit.SurfaceTint)
	}
	fill := surfaceFill(p)
	if v := p.Variant; v != nil {
		fill = v.Composer.Background.Or(fill)
	}
	return fill
}

// surface is padding 12, radius_2xl, muted, the package's border width in the
// input border color and its corner art; files dropped on it attach, tinting
// it while they are over it (drop_target).
func (s *State) surface(c *ui.Context, ctx *Context, actions Actions, submit func() bool) ui.Element {
	p := theme.Of(c)
	fill := composerFill(p)
	radius := p.Radius2xl()
	surface := ui.Column(c.Key(s)).OnUnmount(s.view.close).FillWidth().Padding(12).Gap(8)
	if p.Variant == nil {
		if !p.Dark {
			fill = p.Tokens.FillSecondary.Over(p.Background)
		}
		if surface.FocusWithin() {
			fill = fill.Mix(p.Primary, .035)
		}
		radius = 22
		if ctx.Welcome != nil {
			surface.Padding(20, 15, 12, 17)
		}
	}
	surface = kit.Frost(c, surface.Radius(radius), fill, kit.SurfaceTint)
	// What draws over the surface: a theme's edge art, then the border
	// beam from sending until the reply's answer starts, fading out then.
	var over []func(pt *ui.Painter, r ui.Rect)
	if v := p.Variant; v != nil {
		if w := v.Composer.BorderWidth; w > 0 {
			edge, radius := v.Composer.Border.Or(p.Input), p.Radius2xl()
			end := v.Composer.BorderGradient.Or(edge)
			glow := v.Composer.InnerGlow
			if v.Composer.BorderGradient.OK || glow > 0 {
				over = append(over, func(pt *ui.Painter, r ui.Rect) {
					kit.InnerGlow(pt, r, radius, glow, edge, end)
					kit.GradientEdge(pt, r, radius, w, edge, end)
				})
			} else {
				surface.Border(w, edge)
			}
		}
		if g := v.Composer.Glow; g.OK {
			surface.Shadow(0, 0, 24, 0, g.V)
		}
		if v.Asset("composer.top_left") != nil || v.Asset("composer.bottom_right") != nil {
			surface.Draw(func(pt *ui.Painter, r ui.Rect) { kit.Corners(pt, r, v, "composer") })
		}
	} else {
		kit.Raised(p, surface)
	}
	if beam := kit.BorderBeamLevel(surface, s.Running && s.Thinking && !ctx.Readonly); beam > 0 {
		dark, fps := p.Dark, kit.ActivityFrameRate(c)
		over = append(over, func(pt *ui.Painter, r ui.Rect) { kit.BorderBeamAtRate(pt, r, radius, beam, dark, fps) })
	}
	if len(over) > 0 {
		surface.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			for _, draw := range over {
				draw(pt, r)
			}
		})
	}
	if !ctx.Readonly && ctx.EntityDrop != nil {
		row, over := ctx.EntityDrop(surface)
		if over {
			surface.Background(fill.Mix(p.Primary, 0.12)).Border(1, p.Primary)
		}
		if row.Kind == Entity && (row.Insert != "" || len(row.Children) > 0) {
			s.dropEntity(ctx, row)
		}
	}
	if !ctx.Readonly && !s.attachmentsLocked() {
		if surface.FileDragOver() {
			surface.Background(fill.Mix(p.Primary, 0.12)).Border(1, p.Primary)
		}
		if paths := surface.DroppedFiles(); len(paths) > 0 {
			if callbacks := s.attachmentCallbacks; callbacks != nil && callbacks.Drop != nil {
				callbacks.Drop(paths)
			} else {
				s.attachPaths(c, paths, actions)
			}
		}
	}
	if b := surface.LayoutBounds(); b.W > 0 {
		s.width = b.W - 24
	}
	surface.Children(func() {
		if ctx.TopSlot != nil {
			ctx.TopSlot(c.Key("native-top"))
		}
		s.attachments(c, actions)
		s.endCaptions(c, ctx, actions)
		s.input(c, ctx, actions, submit)
		s.toolbar(c, ctx, actions, submit)
	})
	return surface
}

// placeholder is the empty draft's color: the package's, else the standalone second tier.
func placeholder(p *theme.Palette) ui.Color {
	if v := p.Variant; v != nil {
		return v.Composer.Placeholder.Or(p.HeadingInk())
	}
	return p.HeadingInk()
}

// input is the draft: Enter sends, or guides the running reply, and in an
// empty draft sends the first queued message (promote_queued); Shift+Enter
// breaks the line, Tab queues it while a reply runs, Up puts the last message
// back in an empty draft or moves the picker, and the picker takes Down, Tab,
// Enter and Escape while it shows.
func (s *State) input(c *ui.Context, ctx *Context, actions Actions, submit func() bool) {
	p := theme.Of(c)
	placeholderText := strings.TrimSpace(ctx.Placeholder)
	if placeholderText == "" {
		placeholderText = i18n.T(c, "composer")
	}
	area := ui.TextAreaBase(c.Key("draft"), &s.Draft).Bind(&s.draftInput).Label(i18n.T(c, "composer")).Placeholder(placeholderText).
		PlaceholderColor(placeholder(p)).Lines(2, 6).FontSize(14).LineHeight(1.5).PaddingX(4).TextColor(p.Foreground).
		ReadOnly(ctx.Readonly || ctx.AwaitingWelcome).TrackLines(&s.draftLines)
	if ctx.EditorMinHeight > 0 {
		area.MinHeight(ctx.EditorMinHeight)
	}
	s.area = area
	if s.referenceDraft != "" && s.referenceDraft != s.Draft {
		_, caret := area.TextSelection()
		s.syncChipPositions(caret)
		s.syncReferences()
	}
	if s.caret >= 0 {
		area.SetTextSelection(s.caret, s.caret)
		s.caret = -1
	}
	if s.pluginEdit.pending != nil {
		area.SetTextSelection(s.pluginEdit.pending[0], s.pluginEdit.pending[1])
		s.pluginEdit.pending = nil
	}
	if s.focus {
		area.Focus()
		s.focus = false
	}
	s.chips(c, area)
	area.OnPaste(func(text string) bool { return s.paste(c, text, actions) })
	// The element is this pass's: the callback runs later, so it reads
	// what the pass saw.
	composing := area.Composing()
	selStart, selEnd := area.TextSelection()
	// Clicking inside an @mention chip selects the whole token atomically so
	// Backspace/Delete removes it in one keystroke; arrow-key stepping keeps
	// normal character-by-character navigation.
	if s.arrowMoved {
		s.arrowMoved = false
	} else if !composing && selStart == selEnd && [2]int{selStart, selEnd} != s.prevSel {
		if span, ok := s.chipContaining(selStart); ok {
			area.SetTextSelection(span.start, span.end)
			selStart, selEnd = span.start, span.end
		}
	}
	s.prevSel = [2]int{selStart, selEnd}
	s.drawInlineChipPills(c, area, selStart, selEnd)
	s.pluginEdit.composing = composing
	s.pluginEdit.selection = [2]int{selStart, selEnd}
	curSelStart, curSelEnd := selStart, selEnd
	area.OnTextKey(func(k ui.TextKey) bool {
		if composing {
			return false
		}
		// The key may come before the frame that takes what was typed.
		prevDraft := s.Draft
		text := k.Text()
		caret := curSelEnd
		if text != prevDraft {
			caret = keyCaret(prevDraft, text, curSelStart, curSelEnd)
			curSelStart, curSelEnd = caret, caret
		}
		s.Draft = text
		if s.referenceDraft != "" && s.referenceDraft != s.Draft {
			s.syncChipPositions(caret)
			s.syncReferences()
		}
		// A preview is not ready to send or enqueue. Enter finishes the
		// recording and leaves the final transcript in the draft.
		if s.Dictation.Phase != Idle && k.Mods == 0 && (k.Key == ui.KeyEnter || k.Key == ui.KeyTab) {
			if !ctx.Readonly && k.Key == ui.KeyEnter && s.Dictation.Phase == Recording {
				actions.Dictate(&s.Dictation, FinishDictation)
			}
			return true
		}
		if !ctx.Readonly {
			if text != prevDraft {
				s.applyTrigger(parseTrigger(text, caret))
			}
			if s.ref.shown && s.pickerKey(c, ctx, actions, k, caret) {
				if s.caret >= 0 {
					curSelStart, curSelEnd = s.caret, s.caret
				}
				return true
			}
		}
		switch {
		case k.Key == ui.KeyEnter && k.Mods == 0:
			switch {
			case !s.hasInput():
				if id := promotable(ctx); id != "" {
					actions.SendQueued(id)
				}
			case submit():
				// What the owner left: nothing, or the draft it keeps until
				// the send is confirmed. Clearing here would lose that one.
				k.SetText(s.Draft)
			}
			return true
		case k.Key == ui.KeyTab && k.Mods == 0:
			if !s.hasInput() || ctx.Readonly {
				return false
			}
			guiding := s.Running && ctx.EnterQueuesWhenRunning
			if !s.readyForDelivery(ctx, guiding) {
				return true
			}
			msg := s.message(ctx)
			s.clear()
			if guiding {
				msg.LongTask = false
				actions.Guide(msg)
			} else {
				actions.Queue(msg)
			}
			k.SetText(s.Draft)
			return true
		case k.Key == ui.KeyUp && k.Mods == 0:
			s.arrowMoved = true
			// recall_message: an empty draft takes the last message.
			if text != "" || ctx.Last == "" || ctx.Readonly {
				return false
			}
			k.SetText(ctx.Last)
			s.caret = len([]rune(ctx.Last))
			curSelStart, curSelEnd = s.caret, s.caret
			return true
		case k.Key == ui.KeyTab && k.Mods == ui.Shift:
			// Mode selection is removed; swallow Shift+Tab so focus stays in the composer.
			return true
		case k.Key == ui.KeyBackspace && k.Mods == 0:
			if text != prevDraft {
				return false
			}
			if s.deleteChip(curSelStart, curSelEnd, k) {
				if s.caret >= 0 {
					curSelStart, curSelEnd = s.caret, s.caret
				}
				return true
			}
			return false
		case k.Key == ui.KeyDelete && k.Mods == 0:
			if text != prevDraft {
				return false
			}
			if s.deleteChipForward(curSelStart, curSelEnd, k) {
				if s.caret >= 0 {
					curSelStart, curSelEnd = s.caret, s.caret
				}
				return true
			}
			return false
		case k.Key == ui.KeyLeft || k.Key == ui.KeyRight || k.Key == ui.KeyUp || k.Key == ui.KeyDown || k.Key == ui.KeyHome || k.Key == ui.KeyEnd:
			s.arrowMoved = true
			if k.Mods == 0 && (k.Key == ui.KeyLeft || k.Key == ui.KeyRight) && curSelStart < curSelEnd && s.hasExactChipSpan(curSelStart, curSelEnd) {
				if k.Key == ui.KeyLeft {
					s.caret = curSelStart
				} else {
					s.caret = curSelEnd
				}
				curSelStart, curSelEnd = s.caret, s.caret
				return true
			}
			if k.Mods == 0 {
				curSelStart, curSelEnd = stepSelection(text, curSelStart, curSelEnd, k.Key)
			}
		}
		return false
	})
}

func (s *State) longTaskHint(c *ui.Context, ctx *Context) string {
	switch {
	case ctx.Child || ctx.Readonly || ctx.LongTaskMode == nil:
		return i18n.T(c, "unavailable")
	case s.Running:
		return i18n.T(c, "composer_long_task_busy")
	case !ctx.modeHidden() && s.Mode == Plan:
		return i18n.T(c, "composer_long_task_execution")
	case len(ctx.Models) == 0:
		return i18n.T(c, "composer_select_model")
	default:
		return i18n.T(c, "composer_long_task_tools")
	}
}

func (s *State) longTaskControl(c *ui.Context, ctx *Context) {
	label := i18n.T(c, "composer_long_task")
	available := !s.Running && s.longTaskAvailable(ctx)
	selected := ctx.longTaskEnabled()
	if !selected && !ctx.ActiveLongTask {
		hint := i18n.T(c, "composer_long_task_auto")
		if !available {
			hint = s.longTaskHint(c, ctx)
		}
		kit.IconButtonHint(c, icons.Clock, label, hint, 32, false).Radius(16).Disabled(!available).
			Shrink(0).OnClick(func() { *ctx.LongTaskMode = true })
		return
	}
	// The submitted status and the idle toggle share geometry and ink.
	// Only Stop can interrupt an admitted turn.
	var base ui.Element
	if ctx.ActiveLongTask {
		base = ui.Row(c).Role(ui.RoleStatus)
	} else {
		base = ui.ButtonBase(c).AccessSelected(true).OnClick(func() { *ctx.LongTaskMode = false })
	}
	chip := kit.Subtle(c, base, kit.SubtleProps{Text: label, Icon: icons.Clock, Color: theme.Of(c).Info, Selected: true}).Shrink(0)
	hint := i18n.T(c, "composer_long_task_on")
	switch {
	case ctx.ActiveLongTask:
		chip.Cursor(ui.CursorDefault)
		hint = i18n.T(c, "composer_long_task_active")
	case !available && !s.Running:
		hint = s.longTaskHint(c, ctx)
	case !ctx.modeHidden() && s.Team == "":
		driver := s.Chosen(ctx.Models).LongTaskDriver
		if driver == "" {
			driver = i18n.T(c, "app")
		}
		hint = i18n.T(c, "composer_long_task_driver", "driver", driver)
	}
	kit.Tooltip(c, chip, hint)
}

// toolbar is attach, permission, and the packages' start-aligned controls; at
// the end, which wraps under them when it does not fit, the packages'
// end-aligned controls, the rings, the model chip (icon-only when narrow),
// dictation, and send or stop (hidden while dictating, unless a reply runs).
// Everything is 4 apart.
func (s *State) toolbar(c *ui.Context, ctx *Context, actions Actions, submit func() bool) {
	slot := ctx.ToolbarSlot
	if s.inlineToolbarCompact() && ctx.ToolbarCompactSlot != nil {
		slot = ctx.ToolbarCompactSlot
	}
	bar := ui.Row(c.Key("toolbar")).FillWidth().MinWidth(0).MinHeight(32).Gap(4).AlignItems(ui.Center)
	if slot == nil {
		bar.Wrap()
	}
	bar.Children(func() {
		start := ui.Row(c.Key("start")).Gap(4).AlignItems(ui.Center)
		if slot == nil {
			start.Wrap()
		} else {
			start.MinWidth(0).Shrink(1)
		}
		start.Children(func() {
			if ctx.AttachMenu != nil && !ctx.Readonly {
				var pickLocal func()
				if s.canPickFiles(ctx) {
					pickLocal = func() { s.openFiles(c, ctx) }
				}
				kit.MenuButton(c.Key("attach"), "composer-attach", func(b ui.Element) {
					kit.IconLook(c, b, icons.Plus, i18n.T(c, "composer_attachment"), "", 32, false)
					b.Radius(16).Shrink(0)
				}, func(m *kit.Menu) {
					ctx.AttachMenu(c, m, pickLocal)
				}, kit.MenuOptions{At: ui.AnchorTopStart, Self: ui.AnchorBottomStart, Fill: true, MaxHeight: 360})
			} else {
				kit.IconButton(c.Key("attach"), icons.Plus, i18n.T(c, "composer_attachment"), 32, false).Radius(16).
					Shrink(0).Disabled(!s.canPickFiles(ctx)).OnClick(func() { s.openFiles(c, ctx) })
			}
			if slot != nil {
				slot(c.Key("native-toolbar"))
			}
			if ctx.OutputDestination != nil && !ctx.Readonly && !ctx.Child && !ctx.DiscussionOnly && !ctx.Docked {
				ctx.OutputDestination(c.Key("output-destination"))
			}
			if !ctx.HideDevelopment && !ctx.modeHidden() {
				s.permissionMenu(c, ctx)
			}
			if ctx.LongTaskMode != nil && !ctx.Child && !ctx.Readonly {
				s.longTaskControl(c.Key("long-task"), ctx)
			}
			if !ctx.HideDevelopment {
				s.indicators(c, ctx, true)
				s.renderPluginControls(c, "composer", ControlStart)
			}
		})
		end := ui.Row(c.Key("end")).Gap(4).Justify(ui.End).AlignItems(ui.Center).MinWidth(0).Margin(0, 0, 0, ui.Auto)
		if slot == nil {
			end.Wrap().Shrink(1)
		} else {
			end.Shrink(0)
		}
		end.Children(func() {
			if !ctx.HideDevelopment {
				s.renderPluginControls(c, "composer", ControlEnd)
				s.renderPluginControls(c, "model", ControlStart)
				s.indicators(c, ctx, false)
			}
			if ctx.Docked && !ctx.HideModelPicker && s.Indicator != nil && s.Meter.SimpleFooter != nil {
				s.Meter.Metrics = s.Metrics
				s.Meter.Compact = true
				s.Meter.Simple = true
				s.Indicator(c)
			}
			if ctx.ModelControl != nil && !ctx.SingleModel && !ctx.Readonly && !ctx.Child {
				name := ""
				var render func(*ui.Context)
				if !ctx.HideModelPicker {
					if len(ctx.Models) > 0 {
						name = s.Chosen(ctx.Models).Name
						if t := s.team(ctx); t != nil {
							name = t.Name
						} else if r := s.activeRole(ctx); r != nil {
							name = r.Name
						}
						render = func(c *ui.Context) { s.controls(c, ctx, actions) }
					} else if ctx.SelectModel != nil || ctx.ModelPickerHooks != nil && ctx.ModelPickerHooks.OnEmptyClick != nil {
						render = func(c *ui.Context) {
							kit.Secondary(c, i18n.T(c, "composer_select_model")).FillWidth().OnClick(func() {
								s.picker = false
								if ctx.ModelPickerHooks != nil && ctx.ModelPickerHooks.OnEmptyClick != nil && ctx.ModelPickerHooks.OnEmptyClick(c) {
									return
								}
								if ctx.SelectModel != nil {
									ctx.SelectModel()
								}
							})
						}
					}
				}
				s.trackModelSelection(c, ctx, ui.Rect{})
				ctx.ModelControl(c, name, s.Draft, s.inlineToolbarCompact(), &s.picker, s.popoverWidth(c, 12), render)
				if !s.picker {
					s.layer = layerMain
				}
			} else if ctx.HideModelPicker && ctx.inlineModelHint() {
				// Group chats hide the picker. Keep the editor or settings action
				// available without opening a second, unanchored model popover.
				s.modelHintButton(c, ctx, *ctx.Notice, s.width > 0 && s.width < compactWidth)
			} else if !ctx.HideModelPicker {
				if ctx.SingleModel {
					s.profileModelMenu(c, ctx)
				} else {
					s.modelChip(c, ctx, actions)
				}
			}
			if ctx.Docked && ctx.HideModelPicker && s.Indicator != nil {
				s.Meter.Metrics = s.Metrics
				s.Meter.Compact = true
				s.Meter.Simple = true
				s.Indicator(c)
			}
			s.endControls(c, ctx, actions)
			if s.Dictation.Chat == nil && (s.Running || s.Dictation.Phase == Idle) {
				s.sendButton(c, ctx, submit, actions.Stop)
			}
		})
	})
}

func (s *State) inlineToolbarCompact() bool { return s.width > 0 && s.width < 510 }

// sendButton is the round primary action, 32 across: the arrow sends, the
// square stops the running reply. Send looks disabled and does nothing while
// the draft is not deliverable.
func (s *State) sendButton(c *ui.Context, ctx *Context, submit func() bool, stop func()) {
	v := theme.Of(c).Variant
	if s.Stops() {
		label := "chat_stop"
		if !s.Running {
			label = "subagent_stop"
		}
		b := kit.Primary(c.Key("stop"), i18n.T(c, label), ctx.Readonly).Disabled(ctx.Readonly).Size(32, 32).PaddingX(0).Radius(16)
		if v != nil {
			kit.Fill(c, b, v.Composer.Stop, false)
		}
		kit.Tooltip(c, b, i18n.T(c, label))
		b.Children(func() { ui.Icon(c, icons.Stop).FontSize(16) }).OnClick(stop)
		return
	}
	blocked := !s.deliverable(ctx)
	b := kit.Primary(c.Key("send"), i18n.T(c, "send"), blocked).Size(32, 32).PaddingX(0).Radius(16)
	if v != nil {
		kit.Fill(c, b, v.Composer.Send, blocked)
	}
	tip := i18n.T(c, "send")
	if blocked && !s.Running {
		if len(ctx.Models) == 0 {
			tip = ctx.noModelText(c)
		} else if s.Chosen(ctx.Models).ID == "" {
			tip = i18n.T(c, "composer_notice_select_model")
		}
	}
	kit.Tooltip(c, b, tip)
	b.Children(func() { ui.Icon(c, icons.ArrowUp).FontSize(16) }).OnClick(func() { submit() })
}

// contextBar is under the surface, inset to its controls: the project and
// the worktree, then the context meter at its end. Wide, both wrap; compact, they stay on one line and the usage is one button;
// below the icon width the execution location moves to settings. A docked
// workspace picker stays here at every width.
func (s *State) contextBar(c *ui.Context, ctx *Context, actions Actions) {
	p := theme.Of(c)
	compact := s.isCompact(ctx)
	narrow := s.width > 0 && s.width < iconWidth
	bar := ui.Row(c.Key("context")).MinHeight(32).MinWidth(0).MarginX(12).Padding(4, 8).Gap(4).TextColor(p.MutedForeground).
		AlignItems(ui.Center)
	if ctx.Welcome != nil {
		bar.Height(welcomeFooterHeight).Shrink(0)
	}
	if !compact && ctx.Welcome == nil {
		bar.Wrap()
	}
	bar.Children(func() {
		location := ui.Row(c.Key("location")).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Center)
		if !compact && ctx.Welcome == nil {
			location.Wrap()
		}
		location.Children(func() {
			if ctx.Docked {
				s.workspaceProjectButton(c, ctx)
				return
			}
			if !ctx.LocationLocked || s.width == 0 || s.width >= lockedProjectWidth {
				s.projectButton(c, ctx, actions, toolbarForm)
			}
			s.hostButton(c, ctx, toolbarForm)
			s.worktreeMenu(c, ctx, actions, toolbarForm)
			if ctx.CheckoutControl != nil {
				ctx.CheckoutControl(c, false)
			}
			s.renderPluginControls(c, "context", ControlStart)
		})
		// The telemetry strip (quota, TPS, turns, and context ring pinned at
		// the far right) renders for standard and docked Bot/Squad chats, unless
		// the docked toolbar already rendered the compact simple ring.
		if s.Indicator != nil && !(ctx.Docked && (ctx.HideModelPicker || s.Meter.SimpleFooter != nil)) {
			s.Meter.Metrics = s.Metrics
			s.Meter.Compact = compact || narrow
			s.Meter.Simple = false
			s.Indicator(c)
		}
	})
}

// Escape is the conversation's Escape after the picker (the draft's own key)
// and the search bar (an overlay): it closes the queue's editor, or stops the
// reply. It reports whether it did either; the page calls it while the focus
// is in the conversation.
func (s *State) Escape(actions Actions) bool {
	switch {
	case s.Searching:
		return false
	case s.queue.editing != "":
		s.queue.editing = ""
		return true
	case s.Stops():
		actions.Stop()
		return true
	}
	return false
}

// Stops reports whether the conversation's stop control shows: the reply
// runs, or it ended with subagents still running and no draft to send. The
// button, Escape and the stop shortcut act alike.
func (s *State) Stops() bool {
	return s.Running || s.Stoppable && !s.hasInput()
}

// Escapes reports whether Escape would do something now.
func (s *State) Escapes() bool {
	// The picker takes Escape in the draft; a window shortcut claiming it
	// would come first.
	return !s.Searching && !s.ref.shown && (s.queue.editing != "" || s.Stops())
}
