// Package composer is the message composer under the transcript: the queue
// strip, the attachment chips, the draft with its inline reference chips and
// the @ and / pickers, the toolbar (attach, mode, permission, the model chip
// and its controls, dictation, send and stop), and the context bar (project
// and worktree, usage).
//
// Mention chips are native text ranges; the effort slider draws a custom
// gradient and step dots on MyGo’s accessible slider base.
package composer

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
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
	parts             [partCount]*ui.Signal[uint64]
	pluginControls    *pluginControls
	pluginCommand     func(Reference) (string, bool)
	statusCallbacks   *StatusCallbacks
	ActivityCallbacks *ActivityCallbacks
	Draft             string
	Model             string  // the chosen Model's ID
	Effort            float64 // index into the chosen model's efforts
	Running           bool    // a reply is running: Stop replaces Send
	stopTurn          string
	stopRequested     bool
	stopConfirmed     bool
	stopPreview       bool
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
	Indicator  func(c *ui.Context)
	meterStats *conversation.ContextStats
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
	projectPicker *projectPickerBinding

	in         interaction
	act        activity
	queue      queueState
	queueOpen  bool       // the queue tray's rows show: folded until the user unfolds it; kept while the queue empties
	queueBox   ui.Element // the queue tray, whose height last frame is the room it takes over the surface
	noticeBox  ui.Element // the notice tray stacked over the queue/surface
	ref        refState
	caret      int // a caret to put in the draft next frame, -1 for none
	focus      bool
	area       *ui.TextAreaElement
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
	dst.Refresh(AttachmentsPart)
	dst.Focus()
	return true
}

// Focus puts the keyboard focus in the draft at the next frame that builds
// the composer: New session over the draft already shown asks for it.
func (s *State) Focus() { s.focus = true; s.Refresh(DraftPart) }

// EmptyDraftFocused lets pane shortcuts use selection keys only when the
// editor has no text or pending IME input to select.
func (s *State) EmptyDraftFocused(c *ui.Context) bool {
	return s.area != nil && s.area.Focused() && s.Draft == "" && !s.pluginEdit.composing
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
		s.Refresh(ToolbarPart)
	}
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
		// Configuration snapshots have no UI context and must not store a translated label.
		if c == nil {
			return ""
		}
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
	s.Refresh(DraftPart, AttachmentsPart)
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
		ui.Show(func() bool { s.observe(QueuePart); return len(ctx.Queue) > 0 || s.queue.editing != "" }, func() {
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(Width), style.Margin(0, style.AutoMargin), style.Padding(8, 24, 16, 24)).Children(func() { s.queueTray(c, ctx, actions) })
		})
		return
	}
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
	ui.Column().Style(style.Width(style.Fill), style.MaxWidth(width), style.Margin(0, style.AutoMargin), style.Padding(8, gutter, bottom, gutter), style.Gap(8)).Children(func() {
		s.activity(c, ctx, actions)
		// the queue tray and the reference picker over the surface, the context bar
		// under it.
		ui.Column().Style(style.Width(style.Fill), style.NoShrink(true)).Children(func() {
			// Host rows may subscribe to more state than the notice below
			// them. Changing a shortcut must not replace a pressed action.
			ui.Show(func() bool { s.observe(NoticePart); return ctx.Welcome != nil }, func() {
				height := func() float32 {
					s.observe(NoticePart)
					if strip := ctx.Welcome; strip != nil {
						return strip.Height
					}
					return 0
				}
				ui.Column().Style(style.Width(style.Fill), style.MinHeight(height), style.Justify(style.End)).Children(func() {
					// A mounted draft keeps its starter strip across projections.
					// Only the strip owner and actual notice visibility replace it.
					starter := ui.NewMemo(func() *WelcomeStrip {
						s.observe(NoticePart)
						if strip := ctx.Welcome; strip != nil && strip.Draw != nil && (ctx.Notice == nil || ctx.inlineModelHint()) {
							return strip
						}
						return nil
					})
					ui.Dynamic(func() {
						if strip := starter.Get(); strip != nil {
							strip.Draw(c)
						}
					})
					s.noticeTray(c, ctx)
				})
			}, func() {
				type above struct {
					custom, shortcuts bool
					revision          uint64
				}
				row := ui.NewMemo(func() above {
					rev := s.observe(NoticePart)
					if ctx.AboveSlot != nil {
						return above{custom: true, revision: rev}
					}
					return above{shortcuts: ctx.WelcomeShortcuts != nil}
				})
				ui.Dynamic(func() {
					slot := row.Get()
					if !slot.custom && !slot.shortcuts {
						return
					}
					draw := ctx.WelcomeShortcuts
					if slot.custom {
						draw = ctx.AboveSlot
					}
					ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Margin(0, 0, aboveGap, 0)).Children(func() { draw(c) })
				})
				s.noticeTray(c, ctx)
			})
			s.queueTray(c, ctx, actions)
			surface := s.surface(c, ctx, actions, submit)
			ui.DynamicOn(func() *theme.Palette {
				s.observe(ReferencesPart)
				if s.ref.shown && !ctx.Readonly {
					return theme.Of(c)
				}
				return nil
			}, func(p *theme.Palette) {
				if p != nil {
					s.referencePicker(c, ctx, actions, surface, p)
				}
			})
			if ctx.Welcome != nil && ctx.Docked {
				ui.Box().Style(style.Height(welcomeFooterHeight), style.NoShrink(true)).PassThrough(true)
			} else if showContext {
				s.contextBar(c, ctx, actions)
			}
		})
	})
}

// surfaceFill is the composer's neutral base: the muted fill,
// and in dark mode the hover tint over it, a step brighter than the page's
// cards so the input reads as the surface to type on.
func surfaceFill(p *theme.Palette) style.Color {
	if p.Dark {
		return p.Hover.Over(p.Muted)
	}
	return p.Muted
}

// composerFill is the surface's fill under the theme variant's composer
// color, shared by the capsules above it so both read as one material.
func composerFill(p *theme.Palette) style.Color {
	if p.Dark && p.Variant == nil {
		return kit.RaisedFill(p, kit.SurfaceTint)
	}
	fill := surfaceFill(p)
	if v := p.Variant; v != nil {
		fill = v.Composer.Background.Or(fill)
	}
	return fill
}

func surfaceRadius(p *theme.Palette) float32 {
	if p.Variant == nil {
		return 22
	}
	return p.Radius2xl()
}

func surfaceBase(p *theme.Palette) style.Color {
	if p.Variant == nil && !p.Dark {
		return p.Tokens.FillSecondary.Over(p.Background)
	}
	return composerFill(p)
}

// surface is padding 12, radius_2xl, muted, the package's border width in the
// input border color and its corner art; files dropped on it attach, tinting
// it while they are over it (drop_target).
func (s *State) surface(c *ui.Context, ctx *Context, actions Actions, submit func() bool) ui.Element {
	surface := ui.Column().Style(style.Width(style.Fill), style.Padding(12), style.Gap(8), style.Dynamic(func() style.Attr {
		p := theme.Of(c)
		radius := style.Radius(surfaceRadius(p))
		if v := p.Variant; v != nil {
			var border, shadow style.Attr
			if w := v.Composer.BorderWidth; w > 0 && !v.Composer.BorderGradient.OK && v.Composer.InnerGlow <= 0 {
				border = style.Of(style.BorderWidth(w), style.BorderColor(v.Composer.Border.Or(p.Input)))
			}
			if g := v.Composer.Glow; g.OK {
				shadow = style.Shadow(style.BoxShadow{Blur: 24, Color: g.V})
			}
			return style.Of(radius, border, shadow)
		}
		if ctx.Welcome != nil {
			return style.Of(radius, style.Padding(20, 15, 12, 17))
		}
		return radius
	}))
	// Keep theme and focus changes on a background layer. Changing the frost
	// material must not remount the editor or reset an in-progress composition.
	surface.Children(func() {
		ui.Dynamic(func() {
			palette := theme.Of(c)
			base := surfaceBase(palette)
			bg := ui.Box().PassThrough(true).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(surfaceRadius(palette)))
			if palette.Variant == nil {
				kit.Raised(palette, bg)
				if surface.FocusWithin() {
					base = base.Mix(palette.Primary, .035)
				}
			}
			kit.Frost(c, bg, base, kit.SurfaceTint)
		})
	})
	// Keep the paint callbacks in sync without reading the theme at paint time.
	beam := kit.BorderBeamLevel(surface, func() bool {
		s.observe(RunPart)
		// The first tool can end thinking without changing any controls.
		s.observe(ActivityPart)
		return s.Running && s.Thinking && !ctx.Readonly
	})
	beamRate := kit.BindActivityRate(c, surface)
	ui.Watch(func() *theme.Palette { return theme.Of(c) }, func(p, _ *theme.Palette) {
		v, radius := p.Variant, surfaceRadius(p)
		if v != nil && (v.Asset("composer.top_left") != nil || v.Asset("composer.bottom_right") != nil) {
			surface.Draw(func(pt *ui.Painter, r ui.Rect) { kit.Corners(pt, r, v, "composer") })
		} else {
			surface.Draw(nil)
		}
		surface.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			if v != nil && v.Composer.BorderWidth > 0 && (v.Composer.BorderGradient.OK || v.Composer.InnerGlow > 0) {
				edge := v.Composer.Border.Or(p.Input)
				end := v.Composer.BorderGradient.Or(edge)
				kit.InnerGlow(pt, r, radius, v.Composer.InnerGlow, edge, end)
				kit.GradientEdge(pt, r, radius, v.Composer.BorderWidth, edge, end)
			}
			if level := beam.Peek(); level > 0 {
				kit.BorderBeamAtRate(pt, r, radius, level, p.Dark, beamRate())
			}
		})
	})
	ui.OnCleanup(s.view.close)
	drag := ui.NewSignal(false)
	if ctx.EntityDrop != nil {
		canDrop := func() bool { return !ctx.Readonly && !s.pluginEdit.composing }
		ctx.EntityDrop(surface, func(over bool) { drag.Set(over && canDrop()) }, func(row Reference) {
			drag.Set(false)
			if canDrop() && row.Kind == Entity && (row.Insert != "" || len(row.Children) > 0) {
				s.dropEntity(ctx, row)
			}
		})
	}
	if callbacks := s.attachmentCallbacks; callbacks != nil && callbacks.FolderDrop != nil {
		canDrop := func() bool { return !ctx.Readonly && !s.attachmentsLocked() && !s.pluginEdit.composing }
		callbacks.FolderDrop(surface, func(over bool) { drag.Set(over && canDrop()) }, func(ref Reference) {
			drag.Set(false)
			if canDrop() {
				s.InsertReference(ref)
			}
		})
	}
	surface.OnFileDragOver(func(over bool) { drag.Set(over && !ctx.Readonly && !s.attachmentsLocked()) }).OnFileDrop(func(paths []string) {
		drag.Set(false)
		if ctx.Readonly || s.attachmentsLocked() || len(paths) == 0 {
			return
		}
		if callbacks := s.attachmentCallbacks; callbacks != nil && callbacks.Drop != nil {
			callbacks.Drop(paths)
		} else {
			s.attachPaths(c, paths, actions)
		}
	})
	surface.Style(style.Dynamic(func() style.Attr {
		if drag.Get() {
			p := theme.Of(c)
			return style.Of(style.Background(surfaceBase(p).Mix(p.Primary, .12)), style.BorderWidth(1), style.BorderColor(p.Primary))
		}

		return style.Of()
	}))
	size := surface.Size()
	ui.Watch(func() float32 { return size.Get().Width }, func(width, _ float32) {
		if width <= 0 || width-24 == s.width {
			return
		}
		// Keep existing controls (including open menus) while resizing within
		// the same responsive tier. Only crossing a breakpoint changes the tree.
		before := s.width
		s.width = width - 24
		crossed := func(limit float32) bool { return (before > 0 && before < limit) != (s.width > 0 && s.width < limit) }
		if crossed(510) || crossed(compactWidth) || crossed(s.compactThreshold(ctx)) {
			s.Refresh(ToolbarPart)
		}
		if crossed(iconWidth) || crossed(s.compactThreshold(ctx)) || ctx.LocationLocked && crossed(lockedProjectWidth) {
			s.Refresh(LocationPart)
		}
	})
	surface.Children(func() {
		if ctx.TopSlot != nil {
			ctx.TopSlot(c)
		}
		s.attachments(c, actions)
		s.endControls(c, ctx, actions, true)
		s.input(c, ctx, actions, submit)
		s.toolbar(c, ctx, actions, submit)
	})
	return surface
}

// placeholder is the empty draft's color: the package's, else the standalone second tier.
func placeholder(p *theme.Palette) style.Color {
	if v := p.Variant; v != nil {
		return v.Composer.Placeholder.Or(p.HeadingInk())
	}
	return p.HeadingInk()
}

var editorColors = theme.Bundle(func(p *theme.Palette) style.Attr {
	return style.Of(style.PlaceholderColor(placeholder(p)), style.TextColor(p.Foreground))
})

// input is the draft: Enter sends, or guides the running reply, and in an
// empty draft sends the first queued message (promote_queued); Shift+Enter
// breaks the line, Tab queues it while a reply runs, Up puts the last message
// back in an empty draft or moves the picker, and the picker takes Down, Tab,
// Enter and Escape while it shows.
func (s *State) input(c *ui.Context, ctx *Context, actions Actions, submit func() bool) {
	draft := ui.NewSignal(s.Draft)
	area := ui.TextAreaBase(draft).Lines(2, 6).Placeholder(func() string {
		s.observe(DraftPart)
		if text := strings.TrimSpace(ctx.Placeholder); text != "" {
			return text
		}
		return i18n.T(c, "composer")
	}).ReadOnly(func() bool { s.observe(DraftPart); return ctx.Readonly || ctx.AwaitingWelcome })
	area.Label(func() string { return i18n.T(c, "composer") }).Style(style.FontSize(14), style.LineHeight(1.5), style.Padding(0, 4), style.MinHeight(ctx.EditorMinHeight), editorColors(c))
	s.area = area
	ui.OnCleanup(func() {
		if s.area == area {
			s.area = nil
			s.pluginEdit.composing = false
		}
	})
	selection := ui.NewSignal([2]int{})
	settled := ui.NewSignal(uint64(0))
	// The native editor owns its selection. Read it after pointer handling and
	// navigation, not from the previous key's text or a simulated caret.
	syncSelection := func(pointer bool) {
		if area.Composing() {
			return
		}
		a, b := area.TextSelection()
		if pointer && a == b {
			if span, ok := s.chipContaining(a); ok {
				a, b = span.start, span.end
				area.SetTextSelection(a, b)
			}
		}
		s.pluginEdit.selection = [2]int{a, b}
		selection.Set(s.pluginEdit.selection)
		before, shown := s.ref.at, s.ref.shown
		s.trackTrigger(area)
		if before != s.ref.at || shown != s.ref.shown || s.referenceVisible != (s.ref.shown && !ctx.Readonly) {
			s.Refresh(ReferencesPart)
		}
	}
	// Install model text before applying a queued rune selection. Native text
	// edits have already set draft and never feed a replacement back into IME.
	ui.Watch(func() uint64 { return s.observe(DraftPart) }, func(version, _ uint64) {
		if area.Composing() {
			return
		}
		if draft.Peek() != s.Draft {
			draft.Set(s.Draft)
		}
		// SetTextSelection clamps against the current buffer. Publish this after
		// the text signal so the area sees the new length first.
		settled.Set(version)
	})
	ui.Watch(settled.Get, func(_, _ uint64) {
		if area.Composing() {
			return
		}
		_, caret := area.TextSelection()
		if s.caret >= 0 {
			caret = s.caret
		}
		s.syncChipPositions(caret)
		s.syncReferences()
		s.dropChipped(actions)
		if s.caret >= 0 {
			area.SetTextSelection(s.caret, s.caret)
			s.caret = -1
		}
		if sel := s.pluginEdit.pending; sel != nil {
			area.SetTextSelection(sel[0], sel[1])
			s.pluginEdit.pending = nil
		}
		if s.focus {
			if area.Bounds().W > 0 {
				area.Focus()
			} else {
				area.AutoFocus()
			}
			s.focus = false
		}
		syncSelection(false)
	})
	s.chips(c, area, selection, settled)
	ui.Watch(area.Composing, func(composing, was bool) {
		s.pluginEdit.composing = composing
		if composing {
			s.applyTrigger(trigger{})
			s.Refresh(ReferencesPart)
		} else if was {
			s.Refresh(DraftPart)
		}
	})
	// Undo and redo restore the native value without always firing OnChange.
	// Model writes already match s.Draft and must not echo into another refresh.
	ui.Watch(draft.Get, func(text, _ string) {
		if text != s.Draft && !area.Composing() {
			s.Draft = text
			s.Refresh(DraftPart)
		}
	})
	area.OnPaste(func(text string) bool { return !ctx.Readonly && s.paste(c, text, actions) })
	area.OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerRelease {
			c.Post(func() {
				if area.Valid() {
					syncSelection(true)
				}
			})
		}
	})
	ui.AfterFrame(func() {
		a, b := area.TextSelection()
		if [2]int{a, b} != s.pluginEdit.selection {
			syncSelection(false)
		}
	})
	area.OnTextKey(func(k ui.TextKey) bool {
		if area.Composing() || ctx.AwaitingWelcome || ctx.Readonly {
			return false
		}
		// Native editing shortcuts own the buffer and selection. Don't publish
		// their pre-edit text as the draft before the editor handles the key.
		if k.Mods&ui.Cmd != 0 {
			return false
		}
		text := k.Text()
		curSelStart, curSelEnd := area.TextSelection()
		caret := curSelEnd
		s.Draft = text
		syncSelection(false)
		defer func() {
			if s.caret >= 0 || s.focus || s.Draft != text {
				s.Refresh(DraftPart)
			}
		}()
		// A preview is not ready to send or enqueue. Enter finishes the
		// recording and leaves the final transcript in the draft.
		if s.Dictation.Phase != Idle && k.Mods == 0 && (k.Key == ui.KeyEnter || k.Key == ui.KeyTab) {
			if k.Key == ui.KeyEnter && s.Dictation.Phase == Recording {
				actions.Dictate(&s.Dictation, FinishDictation)
				s.Refresh(RunPart)
			}
			return true
		}
		if s.ref.shown && s.pickerKey(c, ctx, actions, k, caret) {
			if k.Key != ui.KeyDown && k.Key != ui.KeyUp {
				s.Refresh(ReferencesPart)
			}
			return true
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
			if !s.hasInput() {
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
			// recall_message: an empty draft takes the last message.
			if text != "" || ctx.Last == "" {
				return false
			}
			s.Draft = ctx.Last
			k.SetText(ctx.Last)
			s.caret = len([]rune(ctx.Last))
			return true
		case k.Key == ui.KeyTab && k.Mods == ui.Shift:
			// Mode selection is removed; swallow Shift+Tab so focus stays in the composer.
			return true
		case k.Key == ui.KeyBackspace && k.Mods == 0:
			return s.deleteChip(curSelStart, curSelEnd, k)
		case k.Key == ui.KeyDelete && k.Mods == 0:
			return s.deleteChipForward(curSelStart, curSelEnd, k)
		case k.Key == ui.KeyLeft || k.Key == ui.KeyRight:
			if k.Mods == 0 && curSelStart < curSelEnd && s.hasExactChipSpan(curSelStart, curSelEnd) {
				if k.Key == ui.KeyLeft {
					s.caret = curSelStart
				} else {
					s.caret = curSelEnd
				}
				return true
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

type longTaskButton struct {
	show, selected, active, available bool
	hint                              string
}

func (s *State) longTaskButton(c *ui.Context, ctx *Context) longTaskButton {
	if ctx.LongTaskMode == nil || ctx.Child || ctx.Readonly {
		return longTaskButton{}
	}
	b := longTaskButton{show: true, selected: ctx.longTaskEnabled(), active: ctx.ActiveLongTask, available: !s.Running && s.longTaskAvailable(ctx)}
	switch {
	case b.active:
		b.hint = i18n.T(c, "composer_long_task_active")
	case !b.available && (!b.selected || !s.Running):
		b.hint = s.longTaskHint(c, ctx)
	case !b.selected:
		b.hint = i18n.T(c, "composer_long_task_auto")
	case !ctx.modeHidden() && s.Team == "":
		driver := s.Chosen(ctx.Models).LongTaskDriver
		if driver == "" {
			driver = i18n.T(c, "app")
		}
		b.hint = i18n.T(c, "composer_long_task_driver", "driver", driver)
	default:
		b.hint = i18n.T(c, "composer_long_task_on")
	}
	return b
}

func (s *State) longTaskControl(c *ui.Context, ctx *Context, v longTaskButton) {
	label := i18n.T(c, "composer_long_task")
	setMode := func(on bool) {
		*ctx.LongTaskMode = on
		s.Refresh(ToolbarPart)
		// This preference also belongs to sibling composers and the
		// profile. Publish it with the click that changes the toolbar.
		if ctx.LongTaskModeChanged != nil {
			ctx.LongTaskModeChanged()
		}
	}
	if !v.selected && !v.active {
		kit.IconButtonHint(c, icons.Clock, label, v.hint, 32, false).Style(style.Radius(16)).Disabled(!v.available).
			Style(style.NoShrink(true)).OnClick(func() { setMode(true) })
		return
	}
	// The submitted status and the idle toggle share geometry and ink.
	// Only Stop can interrupt an admitted turn.
	var base ui.Element
	if v.active {
		base = ui.Row().Role(ui.RoleStatus)
	} else {
		base = ui.ButtonBase().AccessSelected(true).OnClick(func() { setMode(false) })
	}
	chip := kit.Subtle(c, base, kit.SubtleProps{Text: label, Icon: icons.Clock, Color: theme.Of(c).Info, Selected: true}).Style(style.NoShrink(true))
	if v.active {
		chip.Style(style.Cursor(style.CursorDefault))
	}
	kit.Tooltip(c, chip, v.hint)
}

// toolbar is attach, permission, and the packages' start-aligned controls; at
// the end, which wraps under them when it does not fit, the packages'
// end-aligned controls, the rings, the model chip (icon-only when narrow),
// dictation, and send or stop (hidden while dictating, unless a reply runs).
// Everything is 4 apart.
func (s *State) toolbar(c *ui.Context, ctx *Context, actions Actions, submit func() bool) {
	observe := func() {
		s.observe(ToolbarPart)
		s.observe(RunPart)
		s.observe(NoticePart)
	}
	currentSlot := func() func(*ui.Context) {
		if s.inlineToolbarCompact() && ctx.ToolbarCompactSlot != nil {
			return ctx.ToolbarCompactSlot
		}
		return ctx.ToolbarSlot
	}
	// The search field belongs to the picker, not to the send and status controls.
	type layout struct{ inline, profile bool }
	ui.DynamicOn(func() layout {
		observe()
		return layout{currentSlot() != nil, ctx.SingleModel && !ctx.HideModelPicker}
	}, func(l layout) {
		bar := ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.MinHeight(32), style.Gap(4), style.Align(style.Center))
		if !l.inline {
			bar.Style(style.Wrap(true))
		}
		plugins := ui.NewMemo(func() *pluginControls {
			observe()
			if ctx.HideDevelopment {
				return nil
			}
			return s.pluginControls
		})
		bar.Children(func() {
			start := ui.Row().Style(style.Gap(4), style.Align(style.Center))
			if !l.inline {
				start.Style(style.Wrap(true))
			} else {
				start.Style(style.MinWidth(0), style.Shrink(1))
			}
			start.Children(func() {
				// A publication during a press must not replace unrelated controls.
				type attachment struct{ menu, local bool }
				attach := ui.NewMemo(func() attachment {
					observe()
					s.observe(AttachmentsPart)
					return attachment{ctx.AttachMenu != nil && !ctx.Readonly, s.canPickFiles(ctx)}
				})
				ui.Dynamic(func() {
					a := attach.Get()
					if a.menu {
						var pickLocal func()
						if a.local {
							pickLocal = func() { s.openFiles(c, ctx) }
						}
						kit.MenuButton(c, "composer-attach", func(b ui.Element) {
							kit.IconLook(c, b, icons.Plus, i18n.T(c, "composer_attachment"), "", 32, false)
							b.Style(style.Radius(16)).Style(style.NoShrink(true))
						}, func(m *kit.Menu) {
							ctx.AttachMenu(c, m, pickLocal)
						}, kit.MenuOptions{At: style.AnchorTopStart, Self: style.AnchorBottomStart, Fill: true, MaxHeight: 360})
					} else {
						kit.IconButton(c, icons.Plus, i18n.T(c, "composer_attachment"), 32, false).Style(style.Radius(16)).
							Style(style.NoShrink(true)).Disabled(!a.local).OnClick(func() { s.openFiles(c, ctx) })
					}
				})
				if l.inline {
					compactSlot := ui.NewMemo(func() bool {
						observe()
						return s.inlineToolbarCompact() && ctx.ToolbarCompactSlot != nil
					})
					ui.Dynamic(func() {
						compactSlot.Get()
						if slot := currentSlot(); slot != nil {
							slot(c)
						}
					})
				}
				destination := ui.NewMemo(func() bool {
					observe()
					return ctx.OutputDestination != nil && !ctx.Readonly && !ctx.Child && !ctx.DiscussionOnly && !ctx.Docked
				})
				ui.Dynamic(func() {
					if destination.Get() {
						// A supplied renderer can capture a new host snapshot.
						observe()
						ctx.OutputDestination(c)
					}
				})
				type permissions struct {
					show, readonly, project bool
					active                  Permission
				}
				permission := ui.NewMemo(func() permissions {
					observe()
					return permissions{!ctx.HideDevelopment && !ctx.modeHidden(), ctx.Readonly, s.Project != "", s.effectivePermission()}
				})
				ui.Dynamic(func() {
					if permission.Get().show {
						s.permissionMenu(c, ctx)
					}
				})
				longTask := ui.NewMemo(func() longTaskButton {
					observe()
					return s.longTaskButton(c, ctx)
				})
				ui.Dynamic(func() {
					if v := longTask.Get(); v.show {
						s.longTaskControl(c, ctx, v)
					}
				})
				s.indicators(c, ctx, true)
				ui.Dynamic(func() {
					if plugins.Get() != nil {
						s.renderPluginControls(c, "composer", ControlStart)
					}
				})
			})
			end := ui.Row().Style(style.Gap(4), style.Justify(style.End), style.Align(style.Center), style.MinWidth(0), style.Margin(0, 0, 0, style.AutoMargin))
			if !l.inline {
				end.Style(style.Wrap(true), style.Shrink(1))
			} else {
				end.Style(style.NoShrink(true))
			}
			end.Children(func() {
				ui.Dynamic(func() {
					if plugins.Get() != nil {
						s.renderPluginControls(c, "composer", ControlEnd)
						s.renderPluginControls(c, "model", ControlStart)
					}
				})
				s.indicators(c, ctx, false)
				s.mountMeter(c, true, true, func() bool { return ctx.Docked && !ctx.HideModelPicker && s.Meter.SimpleFooter != nil })
				type modelSlot struct{ custom, hidden bool }
				ui.DynamicOn(func() modelSlot {
					observe()
					return modelSlot{ctx.ModelControl != nil && !ctx.SingleModel && !ctx.Readonly && !ctx.Child, ctx.HideModelPicker}
				}, func(slot modelSlot) {
					if slot.custom {
						s.mountModelControl(c, ctx, actions)
					} else if slot.hidden {
						s.mountHiddenModelHint(c, ctx)
					} else if !l.profile {
						s.mountModelChip(c, ctx, actions)
					}
				})
				if l.profile {
					s.mountProfileMenu(c, ctx)
				}
				s.mountMeter(c, true, true, func() bool { return ctx.Docked && ctx.HideModelPicker })
				s.endControls(c, ctx, actions, false)
				s.sendButton(c, ctx, submit, func() { actions.Stop() })
			})
		})
	})
}

func (s *State) inlineToolbarCompact() bool { return s.width > 0 && s.width < 510 }

// sendButton is the round primary action, 32 across: the arrow sends, the
// square stops the running reply. Send looks disabled and does nothing while
// the draft is not deliverable.
func (s *State) sendButton(c *ui.Context, ctx *Context, submit func() bool, stop func()) {
	// Only a change to this action can interrupt a press. The surrounding
	// plugin controls and a pending draft have independent lifetimes.
	type presentation struct {
		label, tip, turn        string
		blocked, stop, stopping bool
	}
	state := ui.NewMemo(func() presentation {
		s.observe(RunPart)
		s.observe(ToolbarPart)
		s.observe(NoticePart)
		if s.Dictation.Chat != nil || !s.Running && s.Dictation.Phase != Idle {
			return presentation{}
		}
		if !s.Running {
			s.observe(ActivityPart)
			s.observe(DraftPart)
			s.observe(AttachmentsPart)
		}
		if s.showsStop() {
			s.observe(stopPart)
			blocked := ctx.Readonly || s.stopPreview
			label := i18n.T(c, "chat_stop")
			if s.Running {
				busy := s.Stopping(s.stopTurn)
				if busy {
					label = i18n.T(c, "chat_stopping")
				}
				return presentation{label: label, tip: label, stop: true, turn: s.stopTurn, blocked: blocked || busy, stopping: busy}
			}
			label = i18n.T(c, "subagent_stop")
			return presentation{label: label, tip: label, stop: true, blocked: blocked}
		}
		label := i18n.T(c, "send")
		next := presentation{label: label, tip: label, blocked: !s.deliverable(ctx)}
		if next.blocked {
			if len(ctx.Models) == 0 {
				next.tip = ctx.noModelText(c)
			} else if s.Chosen(ctx.Models).ID == "" {
				next.tip = i18n.T(c, "composer_notice_select_model")
			}
		}
		return next
	})
	ui.Dynamic(func() {
		p := state.Get()
		if p.label == "" {
			return
		}
		b := kit.Primary(c, p.label, p.blocked).Style(style.Size(32), style.Padding(0), style.Radius(16))
		if v := theme.Of(c).Variant; v != nil {
			if p.stop {
				kit.Fill(c, b, v.Composer.Stop, p.blocked)
			} else {
				kit.Fill(c, b, v.Composer.Send, p.blocked)
			}
		}
		kit.Tooltip(c, b, p.tip)
		if p.stopping {
			b.Busy(true).Children(func() { kit.Busy(c) })
		} else if p.stop {
			b.Children(func() { ui.Icon(icons.Stop).Style(style.FontSize(16)) }).OnClick(func() {
				if p.turn == s.stopTurn {
					stop()
				}
			})
		} else {
			b.Children(func() { ui.Icon(icons.ArrowUp).Style(style.FontSize(16)) }).OnClick(func() { submit() })
		}
	})
}

// SetContextMeter publishes the immutable session projection. A new
// projection can arrive on a feed-only update while the toolbar stays put.
func (s *State) SetContextMeter(stats *conversation.ContextStats) {
	s.meterStats = stats
	if stats == nil {
		s.Indicator = nil
		return
	}
	s.Indicator = s.contextMeter
}

func (s *State) contextMeter(c *ui.Context) {
	conversation.BindContextMeter(c, &s.Meter, func() *conversation.ContextStats {
		s.observe(ActivityPart)
		s.observe(LocationPart)
		if s.Meter.Simple {
			s.observe(ToolbarPart)
		}
		return s.meterStats
	})
}

// Placement controls the lifetime of the buttons, separately from their
// statistics, quota contributions and any open popover.
func (s *State) mountMeter(c *ui.Context, simple, compact bool, here func() bool) {
	part := LocationPart
	if simple {
		part = ToolbarPart
	}
	type placement struct{ visible, builtin, footer bool }
	ui.DynamicOn(func() placement {
		s.observe(part)
		s.observe(ActivityPart)
		if s.Indicator == nil || !here() {
			return placement{}
		}
		return placement{true, s.meterStats != nil, simple && s.Meter.SimpleFooter != nil}
	}, func(slot placement) {
		if !slot.visible {
			return
		}
		s.Meter.Compact, s.Meter.Simple = compact, simple
		if !slot.builtin {
			ui.Dynamic(func() {
				s.observe(part)
				s.Meter.Metrics = s.Metrics
				if s.Indicator != nil {
					s.Indicator(c)
				}
			})
			return
		}
		s.Meter.Metrics = func(view *ui.Context) conversation.MetricSet {
			s.observe(part)
			if s.Metrics != nil {
				return s.Metrics(view)
			}
			return conversation.MetricSet{}
		}
		s.Indicator(c)
	})
}

// contextBar is under the surface, inset to its controls: the project and
// the worktree, then the context meter at its end. Wide, both wrap; compact, they stay on one line and the usage is one button;
// below the icon width the execution location moves to settings. A docked
// workspace picker stays here at every width.
func (s *State) contextBar(c *ui.Context, ctx *Context, actions Actions) {
	if !ctx.Docked {
		s.bindProjectPicker(c, ctx)
	}
	type layout struct{ compact, narrow, welcome, docked bool }
	ui.DynamicOn(func() layout {
		s.observe(LocationPart)
		return layout{s.isCompact(ctx), s.width > 0 && s.width < iconWidth, ctx.Welcome != nil, ctx.Docked}
	}, func(l layout) {
		compact, narrow := l.compact, l.narrow
		bar := ui.Row().Style(style.MinHeight(32), style.MinWidth(0), style.Margin(0, 12, 0, 12), style.Padding(4, 8), style.Gap(4), style.Align(style.Center))
		if ctx.Welcome != nil {
			bar.Style(style.Height(welcomeFooterHeight)).Style(style.NoShrink(true))
		}
		if !compact && ctx.Welcome == nil {
			bar.Style(style.Wrap(true))
		}
		bar.Style(style.Dynamic(func() style.Attr { return style.TextColor(theme.Of(c).MutedForeground) }))
		bar.Children(func() {
			location := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.Align(style.Center))
			if !compact && ctx.Welcome == nil {
				location.Style(style.Wrap(true))
			}
			location.Children(func() {
				if l.docked {
					s.workspaceProjectMenu(c, ctx)
				} else {
					s.projectMenu(c, ctx, actions)
					s.hostButton(c, ctx, toolbarForm)
					s.worktreeMenu(c, ctx, actions, toolbarForm)
					type checkoutSlot struct {
						show bool
						key  any
					}
					checkout := ui.NewMemo(func() checkoutSlot {
						s.observe(LocationPart)
						slot := checkoutSlot{show: ctx.CheckoutControl != nil}
						if slot.show && ctx.CheckoutKey != nil {
							slot.key = ctx.CheckoutKey()
						}
						return slot
					})
					ui.Dynamic(func() {
						if slot := checkout.Get(); slot.show {
							if slot.key == nil {
								s.observe(LocationPart)
							}
							ctx.CheckoutControl(c, false)
						}
					})
					scope := ui.NewMemo(func() *pluginControls { s.observe(LocationPart); return s.pluginControls })
					ui.Dynamic(func() {
						if scope.Get() != nil {
							s.renderPluginControls(c, "context", ControlStart)
						}
					})
				}
			})
			// The telemetry strip (quota, TPS, turns, and context ring pinned at
			// the far right) renders for standard and docked Bot/Squad chats, unless
			// the docked toolbar already rendered the compact simple ring.
			s.mountMeter(c, false, compact || narrow, func() bool { return !l.docked || !ctx.HideModelPicker && s.Meter.SimpleFooter == nil })
		})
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
		s.Refresh(QueuePart)
		return true
	case s.Stops():
		actions.Stop()
		return true
	}
	return false
}

// Stops reports whether Stop targets a live reply or, with an empty
// draft, its remaining subagents. A preview cannot authorize either.
func (s *State) Stops() bool {
	return !s.stopPreview && s.showsStop()
}

func (s *State) showsStop() bool {
	return s.Running || s.Stoppable && !s.hasInput()
}

// Escapes reports whether Escape would do something now.
func (s *State) Escapes() bool {
	// The picker takes Escape in the draft; a window shortcut claiming it
	// would come first.
	return !s.Searching && !s.ref.shown && (s.queue.editing != "" || s.Stops())
}
