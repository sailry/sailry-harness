package live

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (mounted *windowDockedConversation) header(c *ui.Context, heading string) {
	ui.DynamicOn(mounted.surfaceKey, func(key dockedSurfaceKey) {
		if key.runtime == nil {
			return
		}
		if heading != "" {
			ui.Text(heading).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		}
		version := ui.NewSignal(uint64(0))
		key.runtime.App.OnSession(key.id, func() { version.Set(version.Peek() + 1) })
		// Project once, then update the two controls independently. A new
		// activity badge must not retire a pressed button or an open picker.
		type header struct {
			controls dockedHeaderControls
			overview dockedHeaderOverview
		}
		fixed := mounted.spec.Session != (protocol.SessionID{})
		current := ui.NewMemoFunc(func() header {
			version.Get()
			if !mounted.available() {
				return header{}
			}
			var h header
			h.overview.scope, h.overview.model = mounted.overview(c)
			if !fixed && (!mounted.spec.HideHistory || !mounted.spec.HideNewSession) {
				target := mounted.target()
				h.controls = dockedHeaderControls{
					available: true, target: target, blocked: mounted.headerBlocked(target),
					selected: mounted.session, readOnly: mounted.readOnlyHistory,
				}
				if mounted.spec.Identity != nil {
					h.controls.identity = mounted.spec.Identity().Name
				}
			}
			return h
		}, nil)
		overview := func() {
			button := ui.NewMemoFunc(func() dockedHeaderOverview { return current.Get().overview }, sameDockedHeaderOverview)
			app := key.runtime.App
			type owner struct {
				scope   string
				host    shell.PanelHost
				visible bool
			}
			surface := ui.NewMemo(func() owner {
				app.Observe()
				o := button.Get()
				if o.model == nil {
					return owner{}
				}
				return owner{o.scope, app.CapturePanelHost(o.scope), true}
			})
			ui.Dynamic(func() {
				where := surface.Get()
				if !where.visible {
					return
				}
				// The shell keeps the overview model at a stable address.
				// Publish fresh actions and content into it without retiring
				// the trigger or interrupting a press on each notification.
				app.RenderOverviewButton(c, where.scope, button.Peek().model, shell.HeaderButton)
				ui.Watch(button.Get, func(next, prev dockedHeaderOverview) {
					if prev.model != nil && next.model != nil && next.scope == where.scope {
						app.PublishOverview(c, where.scope, next.model)
					}
				})
			})
		}
		if fixed {
			overview()
			return
		}
		ui.Row().Key("native-session-controls").Style(style.Gap(4), style.Align(style.Center), style.Shrink(0)).Children(func() {
			var history dockedSessionHistory
			controls := ui.NewMemo(func() dockedHeaderControls { return current.Get().controls })
			ui.Dynamic(func() {
				if h := controls.Get(); h.available {
					mounted.headerControls(c, &history, h)
				}
			})
			overview()
		})
	})
}

type dockedHeaderControls struct {
	available, blocked, readOnly bool
	selected                     protocol.SessionID
	identity                     string
	target                       *viewmodel.Conversation
}

type dockedHeaderOverview struct {
	scope string
	model *composer.Overview
}

func sameDockedHeaderOverview(a, b dockedHeaderOverview) bool {
	if a.scope != b.scope {
		return false
	}
	x, y := a.model, b.model
	if x == nil || y == nil {
		return x == y
	}
	// Unkeyed modules supply a snapshot with opaque actions on every update.
	return x.BodyKey != "" && x.BodyKey == y.BodyKey && x.Title == y.Title && x.Icon == y.Icon &&
		x.Active == y.Active && x.Badge == y.Badge && x.Attention == y.Attention
}

func (mounted *windowDockedConversation) headerBlocked(target *viewmodel.Conversation) bool {
	r := mounted.runtime
	return !mounted.readOnlyHistory && (target == nil || !r.controller.Connected() || target.Running() || r.draftSubmitted(target))
}

func (mounted *windowDockedConversation) headerControls(c *ui.Context, history *dockedSessionHistory, h dockedHeaderControls) {
	r := mounted.runtime
	target, selected, readOnly := h.target, h.selected, h.readOnly
	retired := false
	ui.OnCleanup(func() { retired = true })
	hideNew, hideHistory := mounted.spec.HideNewSession, mounted.spec.HideHistory
	if mounted.historyPreviews == nil {
		mounted.historyPreviews = &dockedHistoryPreviewCache{}
	}
	dockedSessionControls(c, history, h.blocked, selected == (protocol.SessionID{}), hideNew, hideHistory, selected, mounted.sessions, func(session *protocol.Session) {
		if retired || mounted.closed || mounted.headerBlocked(target) || mounted.target() != target || mounted.session != selected || mounted.readOnlyHistory != readOnly {
			return
		}
		if session == nil {
			if hideNew {
				return // a continuous conversation never starts another
			}
			if readOnly {
				mounted.newDraft(nil)
			} else if selected != (protocol.SessionID{}) {
				mounted.newDraft(r.App.ComposerOn(target.Node, target.ID))
			}
			if mounted.draft != nil {
				r.App.Composer(mounted.draft.ID).Focus()
			}
			return
		}
		mounted.focusSession(session.ID)
	}, dockedHistoryOptions{runtime: r, identityName: h.identity, previews: mounted.historyPreviews})
}

// The session key, not a transcript revision, owns the subtree. A peer
// reconnect or a switch to read-only history also changes the owner.
type dockedSurfaceKey struct {
	runtime  *Runtime
	id       string
	readOnly bool
}

func (mounted *windowDockedConversation) surfaceKey() dockedSurfaceKey {
	mounted.runtime.App.Observe()
	return mounted.currentSurface()
}

func (mounted *windowDockedConversation) currentSurface() dockedSurfaceKey {
	if !mounted.available() {
		return dockedSurfaceKey{}
	}
	if mounted.spec.ReadOnly {
		if mounted.listedReadOnlyHistory(mounted.session) {
			return dockedSurfaceKey{mounted.runtime, mounted.session.String(), true}
		}
		return dockedSurfaceKey{}
	}
	target := mounted.target()
	if mounted.readOnlyHistory {
		return dockedSurfaceKey{mounted.runtime, mounted.session.String(), true}
	}
	if target == nil {
		return dockedSurfaceKey{runtime: mounted.runtime}
	}
	return dockedSurfaceKey{runtime: mounted.runtime, id: target.ID}
}

func (mounted *windowDockedConversation) render(c *ui.Context) { mounted.renderSurface(c, false) }

func (mounted *windowDockedConversation) transcriptSlot(id string) string {
	return fmt.Sprintf("docked/%p/%s", mounted, id)
}

// Project custom overview dependencies in compute. The apply owns each
// publication and releases it before replacing it or leaving this session.
func (mounted *windowDockedConversation) watchOverview(c *ui.Context, app *shell.App, version *ui.Signal[uint64]) {
	type publication struct {
		key   string
		model *composer.Overview
	}
	ui.WatchFunc(func() publication {
		version.Get()
		key, model := mounted.overview(c)
		return publication{key, model}
	}, func(next, _ publication) {
		app.PublishOverview(c, next.key, next.model)
	}, nil)
}

func (mounted *windowDockedConversation) renderSurface(c *ui.Context, composerOnly bool) {
	ui.DynamicOn(mounted.surfaceKey, func(key dockedSurfaceKey) {
		if key.runtime == nil || key.id == "" {
			return
		}
		if key.readOnly {
			if !composerOnly {
				mounted.renderReadOnlyHistory(c, mounted.transcriptSlot(key.id))
			}
			return
		}
		r := key.runtime
		comp := r.App.ComposerOn(r.controller.Target().String(), key.id)
		body := ui.Column().Key(key.id).Style(style.Width(style.Fill), style.MinWidth(0))
		var slot string
		if !composerOnly {
			slot = mounted.transcriptSlot(key.id)
			body.Style(style.Height(style.Fill), style.MinHeight(0))
		}
		if draft := mounted.draft; draft != nil && draft.ID == key.id {
			ui.OnCleanup(func() {
				if draft.ID == key.id {
					comp.ClearLiveCallbacks()
				}
			})
		}
		body.Children(func() {
			var context *composer.Context
			var actions shell.ConversationActions
			var display *viewmodel.Conversation
			type layout struct {
				welcome, empty, child, docked, location, drop bool
				project, host                                 string
			}
			mode := ui.NewSignal(layout{})
			version := ui.NewSignal(uint64(0))
			// Ordinary host changes can replace catalogs, plugins and attachment
			// metadata. A feed delivery alone must not reset a picker or text input.
			general := true
			if r.App.WindowMounted() {
				ui.WatchFunc(func() bool { r.App.Observe(); return true }, func(bool, bool) { general = true }, nil)
			}
			type controls struct{ running, searching, blocked, readonly bool }
			var previous controls
			var draft string
			update := func() {
				target := mounted.target()
				if target == nil || target.ID != key.id || mounted.runtime != r || mounted.readOnlyHistory {
					return
				}
				next, act, source := mounted.projectDockedComposer(c, target, comp, composerOnly)
				welcome := !composerOnly && mounted.showsWelcome(target, next)
				if welcome && !mounted.spec.HideWelcomeShortcuts && next.AboveSlot == nil {
					next.WelcomeShortcuts = r.App.WelcomeShortcutSlot(func(prompt string) { comp.FillPrompt(prompt) })
				}
				display = target
				// Feed-only deliveries skip the window's after-frame hook. Observe
				// after projecting the feed, before the first-result check. The
				// observer deduplicates generations across both paths.
				if !composerOnly {
					mounted.syncTools(true)
					if !welcome {
						display = mounted.dockedDisplay(c, body, target, source)
					}
				}
				shape := layout{welcome: welcome, empty: !composerOnly && !welcome && mounted.spec.Draft == nil && len(display.Turns) == 0 && !display.Session.Loading, child: next.Child, docked: next.Docked, location: next.WorkspaceProject != nil, drop: next.EntityDrop != nil}
				if shape.drop {
					shape.project, shape.host = comp.Project, comp.Host
				}
				current := controls{comp.Running, comp.Searching, next.SendBlocked, next.Readonly}
				if context == nil || mode.Peek() != shape {
					context, actions = next, act
					mode.Set(shape)
				} else {
					if a, ok := actions.(*conversationActions); ok {
						a.RebindConversation(act)
					}
					strip := context.Welcome
					*context = *next
					if welcome {
						context.Welcome = strip
					}
					if slot != "" && !welcome && !shape.empty {
						r.App.Messages.UpdateSlot(slot, key.id, display.Turns, &display.Session, actions)
					}
					if general {
						comp.Refresh()
					} else {
						comp.Refresh(composer.InteractionPart, composer.QueuePart, composer.ActivityPart)
						if current != previous {
							comp.Refresh(composer.RunPart, composer.ToolbarPart, composer.NoticePart, composer.DraftPart)
						} else if draft != comp.Draft {
							comp.Refresh(composer.DraftPart)
						}
					}
				}
				previous, draft, general = current, comp.Draft, false
				version.Set(version.Peek() + 1)
			}
			r.App.BindSession(key.id, update)
			if !composerOnly {
				mounted.watchOverview(c, r.App, version)
			}
			ui.DynamicOn(mode.Get, func(shape layout) {
				if context == nil {
					return
				}
				if composerOnly {
					composer.View(c, comp, context, actions)
					return
				}
				if shape.welcome {
					mounted.welcome(c, display, comp, context, actions)
					return
				}
				r.drawDockedConversation(c, slot, display, comp, context, actions, mounted.spec.Draft == nil, mounted.spec.EmptyState)
			})
		})
	})
}

func (mounted *windowDockedConversation) welcome(c *ui.Context, target *viewmodel.Conversation, comp *composer.State, context *composer.Context, actions shell.ConversationActions) {
	r := mounted.runtime
	var identity view.ConversationIdentity
	if mounted.spec.Identity != nil {
		identity = mounted.spec.Identity()
	}
	renderComposer := func() {
		composer.View(c, comp, context, actions)
	}
	renderDefault := func() {
		conversation.WelcomeIdentity(c, r.App.Messages, renderComposer, identity.Name, identity.Avatar, context.DiscussionOnly, identity.Description)
	}
	if r.App.WelcomeRenderer != nil {
		wctx := shell.WelcomeContext{
			ConversationID: target.ID,
			NodeID:         cmp.Or(target.Node, r.App.Host),
			AgentName:      identity.Name,
			Description:    identity.Description,
			Compact:        r.App.Messages.WelcomeCompact,
			Effects:        r.App.Effects,
			RenderComposer: renderComposer,
			RenderDefault:  renderDefault,
			FillPrompt:     func(prompt string) { comp.FillPrompt(prompt) },
			OpenSettings:   func(sec settings.Section) { r.App.Settings.Open(sec); r.App.Navigate(shell.SettingsPage) },
		}
		if id := mounted.spec.WelcomeTargetID; id != "" {
			wctx.TargetID = id
			r.App.BindWelcomeTargets(c, &wctx)
			wctx.RenderWithStarters = func(height float32, draw func(*ui.Context)) {
				context.Welcome = &composer.WelcomeStrip{Height: height, Draw: draw}
				composer.View(c, comp, context, actions)
			}
		}
		if r.App.WelcomeRenderer(c, wctx) {
			return
		}
	}
	renderDefault()
}

// promptsMotion brings the capsules in as their line opens and rises into
// place, and takes them out the way they came, a little quicker.
var promptsMotion = style.Of(
	ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 380 * time.Millisecond, Ease: ui.CubicBezier(.22, 1, .36, 1)}, ExitDuration: 240 * time.Millisecond, ExitEase: ui.CubicBezier(.4, 0, 1, 1), Colors: true, Height: true, Pose: true}),
	style.Enter(style.Height(0), style.Translate(0, 6)), style.Exit(style.Height(0), style.Translate(0, 4)))

// promptCapsules draws prompts as capsules on one line that scrolls
// sideways, inset as the activity strip is; an edge fades out while
// capsules lie past it. Choosing one passes its text (its label when
// empty) to fill.
func promptCapsules(c *ui.Context, prompts []view.ConversationPrompt, fill func(string)) {
	p := theme.Of(c)
	capsules := make([]composer.Capsule, len(prompts))
	for i, prompt := range prompts {
		text := prompt.Text
		if text == "" {
			text = prompt.Label
		}
		// The activity strip's capsule, a muted hash before its prompt.
		capsules[i] = composer.Capsule{Label: prompt.Label, OnClick: func() { fill(text) },
			Lead: func(c *ui.Context) { composer.ChipText(c, "#").Style(style.TextColor(p.Description())) }}
	}
	composer.CapsuleStrip(c, capsules).Key("native-prompts").Style(promptsMotion)
}

// joinSlots draws the slots given, skipping nil ones, one under the other.
func joinSlots(slots ...func(*ui.Context)) func(*ui.Context) {
	slots = slices.DeleteFunc(slots, func(slot func(*ui.Context)) bool { return slot == nil })
	switch len(slots) {
	case 0:
		return nil
	case 1:
		return slots[0]
	}
	return func(c *ui.Context) {
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8)).Children(func() {
			for _, slot := range slots {
				slot(c)
			}
		})
	}
}

// History shares the observed transcript feed, not its writable presentation,
// optimistic composer rows, editor state or plugin action cards.
func (mounted *windowDockedConversation) renderReadOnlyHistory(c *ui.Context, slot string) {
	r, id := mounted.runtime, mounted.session
	body := ui.Column().Style(style.Size(style.Fill), style.MinWidth(0), style.MinHeight(0))
	ctx, cancel := context.WithCancel(r.ctx)
	messages := conversation.New()
	messages.SpeakerAvatar = r.speakerAvatar
	messages.SpeakerRoleAvatar = r.speakerRoleAvatar
	messages.MarkdownBlocks = r.markdownBlocks()
	messages.LinkDecorations = r.linkDecorations()
	cv := &viewmodel.Conversation{ID: id.String(), Node: r.controller.Target().String(), Session: conversation.Session{Loading: true, ReadOnly: true}}
	ui.OnCleanup(func() { cancel(); delete(r.conversationPresentations, cv) })
	body.Children(func() {
		// The surface key owns this target. Refresh its callbacks in place so
		// an observation cannot detach every mounted row and pressed action.
		actions := &dockedHistoryActions{}
		live := &conversationActions{r: r, c: c, cv: cv}
		ready := ui.NewSignal(false)
		version := ui.NewSignal(uint64(0))
		update := func() {
			if mounted.session != id || mounted.runtime != r || !mounted.readOnlyHistory || !mounted.available() {
				return
			}
			version.Set(version.Peek() + 1)
			r.trackSession(cv.ID, cv)
			r.projectDockedHistory(ctx, c, id, cv, messages)
			mounted.syncTools(true)
			if mounted.presentsToolResults() || mounted.resultSession == id && len(mounted.results) != 0 {
				cv.Session.RenderTurnResult = mounted.renderResults
			} else {
				cv.Session.RenderTurnResult = nil
			}
			if mounted.awaitingFirstResults(c, body, cv) {
				return
			}
			resourceSource := mounted.bindResources(cv, true)
			if resourceSource != nil {
				cv.Session.OpenTurnLink = resourceSource.openTurnLink
				if state, ok := r.conversationState(id); ok && !state.Removed {
					cv.Session.References = r.scopedConversationReferences(resourceSource, state.Snapshot.Page)
				}
			}
			live.resourceSource = resourceSource
			*actions = dockedHistoryActions{
				live: live,
				current: func() bool {
					return ctx.Err() == nil && mounted.readOnlyHistory && mounted.selectedSession() == id
				},
				older: func() {
					r.async(func() { _ = r.controller.LoadOlderConversation(ctx, id) })
				},
				start: func(text string) {
					if mounted.spec.ReadOnly {
						return
					}
					mounted.newDraft(nil)
					comp := r.App.Composer(mounted.draftID)
					if comp.Draft != "" {
						comp.Draft += "\n\n"
					}
					comp.Draft += text
					comp.Refresh(composer.DraftPart)
				},
			}
			if mounted.spec.DefaultSpeaker != nil {
				if def := mounted.spec.DefaultSpeaker(); def.Name != "" {
					cv.Session.DefaultSpeaker, cv.Session.DefaultSpeakerAvatar, cv.Session.DefaultSpeakerAvatarKey = def.Name, def.Avatar, def.AvatarKey
				}
			}
			if mounted.spec.HideTurnMenus {
				cv.Session.HideTurnMenus = true
			}
			if mounted.spec.HideTurnChanges {
				cv.Session.HideTurnChanges = true
			}
			if mounted.spec.ReplyFooter != nil {
				cv.Session.ReplyFooter = mounted.spec.ReplyFooter
			}
			if ready.Peek() {
				messages.UpdateSlot(slot, cv.ID, cv.Turns, &cv.Session, actions)
			} else {
				ready.Set(true)
			}
		}
		r.App.BindSession(cv.ID, update)
		mounted.watchOverview(c, r.App, version)
		ui.Show(ready, func() {
			conversation.DockedSlot(c, messages, slot, cv.ID, cv.Turns, &cv.Session, actions, nil)
			conversation.Navigation(c, messages)
		})
	})
}
