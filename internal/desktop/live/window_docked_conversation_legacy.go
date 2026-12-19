//go:build !mygo1

package live

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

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
	if !mounted.available() {
		return
	}
	if heading != "" {
		ui.Text(c, heading).FontSize(kit.RowFont).SingleLine().Grow(1).Shrink(1).MinWidth(0)
	}
	r := mounted.runtime
	overviewKey, overview := mounted.overview(c)
	if mounted.spec.Session != (protocol.SessionID{}) {
		if overview != nil {
			r.App.RenderOverviewButton(c, overviewKey, overview, shell.HeaderButton)
		}
		return
	}
	target := mounted.target()
	selected, readOnly := mounted.session, mounted.readOnlyHistory
	if readOnly {
		c = c.Key("read-only-history").Key(selected.String())
	} else if target != nil {
		c = c.Key(target.ID)
	}
	controls := ui.Row(c.Key("native-session-controls")).Gap(4).AlignItems(ui.Center).Shrink(0)
	type headerState struct {
		dockedSessionHistory
		retired bool
	}
	state := ui.Local(controls, "history", func() headerState { return headerState{} })
	blocked := func() bool {
		return !readOnly && (target == nil || !r.controller.Connected() || target.Running() || r.draftSubmitted(target))
	}
	controls.OnUnmount(func() { state.retired = true }).Children(func() {
		hideNew := mounted.spec.HideNewSession
		hideHistory := mounted.spec.HideHistory
		if !hideNew || !hideHistory {
			if mounted.historyPreviews == nil {
				mounted.historyPreviews = &dockedHistoryPreviewCache{}
			}
			var identityName string
			if mounted.spec.Identity != nil {
				identityName = mounted.spec.Identity().Name
			}
			dockedSessionControls(c, &state.dockedSessionHistory, blocked(), selected == (protocol.SessionID{}), hideNew, hideHistory, selected, mounted.sessions, func(session *protocol.Session) {
				if state.retired || mounted.closed || blocked() || mounted.target() != target || mounted.session != selected || mounted.readOnlyHistory != readOnly {
					return
				}
				if session == nil {
					if hideNew {
						return // a continuous conversation never starts another
					}
					if readOnly {
						mounted.newDraft(nil)
					} else if selected != (protocol.SessionID{}) {
						mounted.newDraft(r.App.Composer(target.ID))
					}
					if mounted.draft != nil {
						r.App.Composer(mounted.draft.ID).Focus()
					}
					return
				}
				mounted.focusSession(session.ID)
			}, dockedHistoryOptions{runtime: r, identityName: identityName, previews: mounted.historyPreviews})
		}
		if overview != nil {
			r.App.RenderOverviewButton(c, overviewKey, overview, shell.HeaderButton)
		}
	})
}

func (mounted *windowDockedConversation) render(c *ui.Context) {
	mounted.renderSurface(c, false)
}

func (mounted *windowDockedConversation) renderSurface(c *ui.Context, composerOnly bool) {
	if !mounted.available() {
		return
	}
	if mounted.spec.ReadOnly {
		if !composerOnly && mounted.listedReadOnlyHistory(mounted.session) {
			mounted.renderReadOnlyHistory(c)
		}
		return // A removed transcript releases its own observation on unmount.
	}
	target := mounted.target()
	if mounted.readOnlyHistory {
		if !composerOnly {
			mounted.renderReadOnlyHistory(c)
		}
		return
	}
	if target == nil {
		return
	}
	r := mounted.runtime
	comp := r.App.Composer(target.ID)
	c = c.Key(target.ID)
	body := ui.Column(c).FillWidth().MinWidth(0)
	if !composerOnly {
		body.Fill().MinHeight(0)
	}
	if mounted.draft == target {
		draftID := target.ID
		body.OnUnmount(func() {
			// Adoption moves this composer to the new session before unmount.
			if target.ID == draftID {
				comp.ClearLiveCallbacks()
			}
		})
	}
	body.Children(func() {
		context, actions, resourceSource := mounted.projectDockedComposer(c, target, comp, composerOnly)
		if composerOnly {
			composer.View(c, comp, context, actions)
			return
		}
		overviewKey, overview := mounted.overview(c)
		r.App.PublishOverview(c, overviewKey, overview)
		if mounted.showsWelcome(target, context) {
			var identity view.ConversationIdentity
			if mounted.spec.Identity != nil {
				identity = mounted.spec.Identity()
			}
			if !mounted.spec.HideWelcomeShortcuts && context.AboveSlot == nil {
				context.AboveSlot = r.App.WelcomeShortcutSlot(func(prompt string) { comp.FillPrompt(prompt) })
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
					r.App.PopulateWelcomeTargets(c, &wctx)
					wctx.RenderWithStarters = func(height float32, draw func(*ui.Context)) {
						custom := *context
						custom.Welcome = &composer.WelcomeStrip{Height: height, Draw: draw}
						composer.View(c, comp, &custom, actions)
					}
				}
				if r.App.WelcomeRenderer(c, wctx) {
					return
				}
			}
			renderDefault()
			return
		}
		display := mounted.dockedDisplay(c, body, target, resourceSource)
		slot := fmt.Sprintf("docked/%p/%s", mounted, display.ID)
		r.drawDockedConversation(c, slot, display, comp, context, actions, mounted.spec.Draft == nil, mounted.spec.EmptyState)
	})
}

// promptsMotion brings the capsules in as their line opens and rises into
// place, and takes them out the way they came, a little quicker.
var promptsMotion = ui.ElementTransition{
	Duration: 380 * time.Millisecond, Ease: ui.CubicBezier(0.22, 1, 0.36, 1),
	ExitDuration: 240 * time.Millisecond, ExitEase: ui.CubicBezier(0.4, 0, 1, 1),
	Colors: true,
	Enter:  &ui.Motion{Collapse: true, Y: 6},
	Exit:   &ui.Motion{Collapse: true, Y: 4},
}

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
			Lead: func(c *ui.Context) { composer.ChipText(c, "#").TextColor(p.Description()) }}
	}
	composer.CapsuleStrip(c.Key("native-prompts"), capsules).Transition(promptsMotion)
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
		ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
			for i, slot := range slots {
				slot(c.Key(i))
			}
		})
	}
}

// History shares the observed transcript feed, not its writable presentation,
// optimistic composer rows, editor state or plugin action cards.
func (mounted *windowDockedConversation) renderReadOnlyHistory(c *ui.Context) {
	r, id := mounted.runtime, mounted.session
	overviewKey, overview := mounted.overview(c)
	r.App.PublishOverview(c, overviewKey, overview)
	c = c.Key("native-read-only-history").Key(id.String()).Key(r)
	body := ui.Column(c).Fill().MinWidth(0).MinHeight(0)
	type transcript struct {
		viewmodel.Conversation
		messages *conversation.State
		ctx      context.Context
		cancel   context.CancelFunc
	}
	history := ui.Local(body, "transcript", func() transcript {
		ctx, cancel := context.WithCancel(r.ctx)
		messages := conversation.New()
		messages.SpeakerAvatar = r.speakerAvatar
		messages.SpeakerRoleAvatar = r.speakerRoleAvatar
		messages.MarkdownBlocks = r.markdownBlocks()
		messages.LinkDecorations = r.linkDecorations()
		return transcript{Conversation: viewmodel.Conversation{ID: id.String(), Node: r.controller.Target().String(),
			Session: conversation.Session{Loading: true, ReadOnly: true}}, messages: messages, ctx: ctx, cancel: cancel}
	})
	cv := &history.Conversation
	body.OnUnmount(func() {
		history.cancel()
		delete(r.conversationPresentations, cv)
	}).Children(func() {
		r.projectDockedHistory(history.ctx, c, id, cv, history.messages)
		if mounted.spec.Tools != nil || mounted.resultSession == id && len(mounted.results) != 0 {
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
		actions := dockedHistoryActions{
			live: &conversationActions{r: r, c: c, cv: cv, resourceSource: resourceSource},
			current: func() bool {
				return history.ctx.Err() == nil && mounted.readOnlyHistory && mounted.selectedSession() == id
			},
			older: func() {
				r.async(func() { _ = r.controller.LoadOlderConversation(history.ctx, id) })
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
			},
		}
		if mounted.spec.DefaultSpeaker != nil {
			if def := mounted.spec.DefaultSpeaker(); def.Name != "" {
				cv.Session.DefaultSpeaker, cv.Session.DefaultSpeakerAvatar = def.Name, def.Avatar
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
		conversation.View(c, history.messages, cv.ID, cv.Turns, &cv.Session, actions)
		conversation.Navigation(c, history.messages)
	})
}
