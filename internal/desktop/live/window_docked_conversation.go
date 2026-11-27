package live

import (
	"fmt"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type windowDockedConversation struct {
	runtime         *Runtime
	spec            view.ConversationSpec
	resource        *protocol.ConnectionResource
	session, viewed protocol.SessionID
	draft           *viewmodel.Conversation
	draftID         string
	tools           *dockedToolObserver
	closed          bool
}

func (h *windowViewHost) mountConversation(spec view.ConversationSpec) view.Conversation {
	r := h.runtime
	fixed := spec.Session != (protocol.SessionID{})
	if !h.open() || r.App.DemoOn() || (fixed && (spec.Config != nil || spec.Draft != nil)) ||
		(!fixed && (spec.Match == nil || (spec.Config == nil && spec.Draft == nil))) {
		return view.Conversation{}
	}
	if spec.Draft != nil {
		draft := *spec.Draft
		if draft.Team != (protocol.TeamID{}) && draft.Role != (protocol.RoleID{}) {
			return view.Conversation{}
		}
		if draft.Association != nil {
			association := *draft.Association
			draft.Association = &association
		}
		spec.Draft = &draft
	}
	var resource *protocol.ConnectionResource
	if spec.Config != nil {
		resource = spec.Config(protocol.DefaultSessionConfig()).Resource
	}
	if resource != nil && !connectionResourceExists(r.snapshot(), resource) {
		return view.Conversation{}
	}
	mounted := &windowDockedConversation{runtime: r, spec: spec, resource: resource, session: spec.Session}
	if spec.Tools != nil && spec.Tools.Publish != nil {
		mounted.tools = newDockedToolObserver(r.ctx, *spec.Tools)
	}
	result := view.Conversation{
		Render: mounted.render, Header: mounted.header, HasDraft: mounted.hasDraft, SelectedSession: mounted.selectedSession,
		Close: h.trackMount(nativeWindowResource{
			afterFrame: func() {
				available := mounted.resourceAvailable()
				if r.controller.Connected() && !available {
					mounted.releaseDraft()
				}
				if mounted.tools != nil {
					mounted.observeTools(available)
				}
			},
			close: mounted.close,
		}),
	}
	if !fixed {
		result.FocusSession = mounted.focusSession
	}
	return result
}

func (mounted *windowDockedConversation) resourceAvailable() bool {
	return mounted.resource == nil || connectionResourceExists(mounted.runtime.snapshot(), mounted.resource)
}

func (mounted *windowDockedConversation) hasDraft() bool {
	return !mounted.closed && (mounted.keepDraft() ||
		mounted.session != (protocol.SessionID{}) && mounted.hasComposerDraft(mounted.session.String()))
}

func (mounted *windowDockedConversation) keepDraft() bool {
	return mounted.draft != nil && (mounted.runtime.draftSubmitted(mounted.draft) || mounted.hasComposerDraft(mounted.draftID))
}

func (mounted *windowDockedConversation) hasComposerDraft(id string) bool {
	r := mounted.runtime
	if _, retrying := r.turnRetries[id]; retrying || r.composerOutgoing[id] != nil || r.composerTrayOutgoing[id] != nil {
		return true
	}
	if comp := r.App.DraftComposer(id); comp != nil {
		// Keep composer recovery and pending editor input, but an admitted
		// run does not need its view to stay mounted.
		state := *comp
		state.Running, state.Stoppable = false, false
		return !state.Idle()
	}
	return false
}

func (mounted *windowDockedConversation) match(session protocol.Session) bool {
	if mounted.spec.Session != (protocol.SessionID{}) {
		return session.ID == mounted.spec.Session && !session.Archived && (mounted.spec.Match == nil || mounted.spec.Match(session))
	}
	return !session.Archived && session.Delegation == nil &&
		(mounted.resource == nil || pluginNativeResourceEqual(mounted.resource, session.Config.Resource)) && mounted.spec.Match(session)
}

func (mounted *windowDockedConversation) sessions() []protocol.Session {
	all := mounted.runtime.visibleSessions()
	var matching []protocol.Session
	for i := len(all) - 1; i >= 0; i-- {
		if mounted.match(all[i]) {
			matching = append(matching, all[i])
		}
	}
	return matching
}

func (mounted *windowDockedConversation) selectTarget() {
	if mounted.session == (protocol.SessionID{}) && mounted.draft != nil {
		return
	}
	r := mounted.runtime
	if session, ok := r.sessionWithID(mounted.session); ok && !r.sessionHidden(session.ID) && mounted.match(session) {
		return
	}
	all := r.visibleSessions()
	for i := len(all) - 1; i >= 0; i-- {
		if mounted.match(all[i]) {
			mounted.showSession(all[i].ID)
			return
		}
	}
	mounted.newDraft(nil)
}

func (mounted *windowDockedConversation) target() *viewmodel.Conversation {
	if mounted.closed || mounted.runtime.ctx.Err() != nil || mounted.runtime.App.DemoOn() || !mounted.resourceAvailable() {
		return nil
	}
	if id := mounted.spec.Session; id != (protocol.SessionID{}) {
		r := mounted.runtime
		if r.sessionHidden(id) {
			return nil
		}
		// Use the current host inventory, not an old admission cached for a tab.
		for _, session := range r.snapshot().Sessions {
			if session.ID != id {
				continue
			}
			if !mounted.match(session) {
				return nil
			}
			if session.Delegation != nil {
				return r.childConversationView(id, session.Activity.Title)
			}
			if cv := r.App.Data.Find(id.String()); cv != nil && cv.Node == r.controller.Target().String() {
				return cv
			}
			break
		}
		return nil
	}
	mounted.selectTarget()
	if mounted.session == (protocol.SessionID{}) {
		return mounted.draft
	}
	r := mounted.runtime
	if target := r.App.Data.Find(mounted.session.String()); target != nil && target.Node == r.controller.Target().String() {
		return target
	}
	return nil
}

func (mounted *windowDockedConversation) selectedSession() protocol.SessionID {
	if mounted.closed {
		return protocol.SessionID{}
	}
	return mounted.session
}

func (mounted *windowDockedConversation) focusSession(id protocol.SessionID) bool {
	r := mounted.runtime
	if id == (protocol.SessionID{}) || mounted.closed || r.ctx.Err() != nil || r.App.DemoOn() || !mounted.resourceAvailable() {
		return false
	}
	session, ok := r.sessionWithID(id)
	if !ok || r.sessionHidden(id) || !mounted.match(session) {
		return false
	}
	mounted.showSession(id)
	return true
}

func (mounted *windowDockedConversation) showSession(id protocol.SessionID) {
	if id == mounted.session {
		return
	}
	if !mounted.keepDraft() {
		mounted.releaseDraft()
	}
	mounted.session, mounted.viewed = id, protocol.SessionID{}
	mounted.runtime.wake()
}

func (mounted *windowDockedConversation) header(c *ui.Context, heading string) {
	if mounted.closed || mounted.runtime.App.DemoOn() || mounted.runtime.ctx.Err() != nil || !mounted.resourceAvailable() {
		return
	}
	if heading != "" {
		ui.Text(c, heading).FontSize(14).SingleLine().Grow(1).Shrink(1).MinWidth(0)
	}
	if mounted.spec.Session != (protocol.SessionID{}) {
		return
	}
	target := mounted.target()
	r := mounted.runtime
	if target != nil {
		c = c.Key(target.ID)
	}
	controls := ui.Row(c.Key("native-session-controls")).Gap(4).AlignItems(ui.Center).Shrink(0)
	type headerState struct {
		dockedSessionHistory
		retired bool
	}
	state := ui.Local(controls, "history", func() headerState { return headerState{} })
	blocked := func() bool {
		return target == nil || !r.controller.Connected() || target.Running() || r.draftSubmitted(target)
	}
	controls.OnUnmount(func() { state.retired = true }).Children(func() {
		dockedSessionControls(c, &state.dockedSessionHistory, blocked(), mounted.session == (protocol.SessionID{}), mounted.session, mounted.sessions, func(session *protocol.Session) {
			if state.retired || blocked() || mounted.target() != target {
				return
			}
			if session == nil {
				if mounted.session != (protocol.SessionID{}) {
					mounted.newDraft(r.App.Composer(target.ID))
				}
				return
			}
			mounted.focusSession(session.ID)
		})
	})
}

func (mounted *windowDockedConversation) render(c *ui.Context) {
	target := mounted.target()
	if target == nil {
		return
	}
	r := mounted.runtime
	comp := r.App.Composer(target.ID)
	if mounted.session != (protocol.SessionID{}) {
		if mounted.spec.Draft != nil {
			root := r.localRuntime()
			if target.ID != root.keptUnread && (root.updatesFocused == nil || root.updatesFocused()) {
				r.acknowledge(target.ID)
			}
		} else if mounted.spec.Session == (protocol.SessionID{}) && mounted.viewed != mounted.session {
			mounted.viewed = mounted.session
			r.read(target, true)
		}
	}
	if mounted.draft == target && comp.Model == "" {
		revision := r.composerBaseRevision
		r.defaultComposer(comp)
		if r.composerBaseRevision != revision {
			mounted.scopeDraft(comp)
		}
	}
	if mounted.spec.Draft != nil && mounted.draft == target && r.composerOutgoing[target.ID] == nil {
		// This draft is outside the main conversation index. After a failed
		// or released send, discard its retired optimistic row here.
		target.Turns = slices.DeleteFunc(target.Turns, func(turn conversation.Turn) bool {
			return turn.InputOnly && turn.ID == "outgoing/"+target.ID
		})
	}
	c = c.Key(target.ID)
	body := ui.Column(c).Fill().MinWidth(0).MinHeight(0)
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
		context, actions := r.conversation(c, target, comp)
		context.LocationLocked, context.Docked = true, true
		if live, valid := actions.(*conversationActions); valid {
			if mounted.spec.CanSend != nil || mounted.spec.Session == (protocol.SessionID{}) {
				session := mounted.session
				live.canSend = func() bool {
					return !mounted.closed && mounted.session == session && (session != (protocol.SessionID{}) || mounted.draft == target) &&
						(mounted.spec.CanSend == nil || mounted.spec.CanSend())
				}
				context.SendBlocked = !live.sendAllowed() || context.SendBlocked
			}
			if mounted.draft == target {
				live.draft = mounted.spec.Draft
				live.created = func(session protocol.Session) {
					if !mounted.closed && mounted.draft == target && mounted.match(session) {
						mounted.releaseDraft()
						if mounted.session == (protocol.SessionID{}) {
							mounted.session = session.ID
						}
						r.wake()
					}
				}
			}
		}
		if mounted.spec.Draft == nil {
			r.drawDockedConversation(c, target, comp, context, actions, true)
			return
		}
		mounted.projectScope(target, comp, context)
		if len(target.Turns) == 0 && (mounted.draft == target || !target.Session.Loading &&
			target.Session.Connection == conversation.Connected && target.Session.Diagnostic == nil && !context.Activity.Unsynced) {
			var identity view.ConversationIdentity
			if mounted.spec.Identity != nil {
				identity = mounted.spec.Identity()
			}
			var fillPrompt func(string)
			if !mounted.spec.HideWelcomeShortcuts {
				fillPrompt = func(prompt string) { comp.Draft = prompt }
			}
			conversation.WelcomeFor(c, r.App.Messages, func() {
				composer.View(c, comp, context, actions)
			}, fillPrompt, identity.Name, identity.Avatar)
			return
		}
		r.drawDockedConversation(c, target, comp, context, actions, false)
	})
}

// The existing composer shares its model controls with the execution picker.
// Limit the picker without locking the whole control or changing its model.
func (mounted *windowDockedConversation) projectScope(target *viewmodel.Conversation, comp *composer.State, ctx *composer.Context) {
	draft := mounted.spec.Draft
	if mounted.draft == target && draft.Team == (protocol.TeamID{}) && draft.Role == (protocol.RoleID{}) {
		return
	}
	comp.SelectTeam = func(string) bool { return false }
	index := slices.IndexFunc(ctx.Teams, func(team composer.Team) bool { return team.ID == comp.Team })
	if index < 0 {
		ctx.Teams = nil
		return
	}
	team := ctx.Teams[index]
	if draft.Role != (protocol.RoleID{}) && team.ID == defaultTeamID && (mounted.draft == target || len(team.Members) == 1) {
		roleID := draft.Role.String()
		if i := slices.IndexFunc(team.Members, func(member composer.Member) bool { return member.ID == roleID }); i >= 0 {
			team.AvatarRole = &team.Members[i]
			team.Name, team.Members = team.Members[i].Name, team.Members[i:i+1]
		} else if mounted.draft == target {
			ctx.Teams = nil // A missing role must not be presented as all roles.
			return
		}
	}
	ctx.Teams = []composer.Team{team}
}

func (mounted *windowDockedConversation) newDraft(previous *composer.State) {
	r := mounted.runtime
	if mounted.draft != nil {
		// History can be viewed without releasing the owner's unsent draft.
		mounted.session, mounted.viewed = protocol.SessionID{}, protocol.SessionID{}
		r.wake()
		return
	}
	r.drafts++
	id := fmt.Sprintf("draft/native/%d", r.drafts)
	target := &viewmodel.Conversation{Node: r.controller.Target().String(), ID: id}
	comp := r.App.Composer(id)
	if previous != nil {
		comp.Model, comp.Effort, comp.Mode = previous.Model, previous.Effort, previous.Mode
		comp.Features = maps.Clone(previous.Features)
	}
	if comp.Model == "" {
		r.defaultComposer(comp)
	}
	comp.Host = target.Node
	if draft := mounted.spec.Draft; draft != nil && draft.Project != (protocol.ProjectID{}) {
		comp.Project = draft.Project.String()
	}
	mounted.scopeDraft(comp)
	r.composerInitialized[id] = true
	r.pluginViews.drafts[id] = target
	mounted.session, mounted.viewed = protocol.SessionID{}, protocol.SessionID{}
	mounted.draft, mounted.draftID = target, id
	r.wake()
}

func (mounted *windowDockedConversation) scopeDraft(comp *composer.State) {
	r := mounted.runtime
	base, exists := r.composerBases[comp]
	if !exists {
		base = protocol.DefaultSessionConfig()
	}
	base.Assistant = nil
	if mounted.spec.Config != nil {
		base = mounted.spec.Config(base)
	}
	if draft := mounted.spec.Draft; draft != nil {
		switch {
		case draft.Team != (protocol.TeamID{}):
			comp.Team = draft.Team.String()
		case draft.Role != (protocol.RoleID{}):
			// A team execution with no named team also represents a captured
			// single role. The start request supplies the actual roster.
			comp.Team = defaultTeamID
		}
	}
	if mounted.resource != nil {
		base.Resource = mounted.resource
	}
	base.Permission = protocol.PermissionAsk
	comp.Permission = composer.AskFirst
	r.setComposerBase(comp, base)
}

func (mounted *windowDockedConversation) releaseDraft() {
	if id := mounted.draftID; id != "" {
		mounted.draft, mounted.draftID = nil, ""
		delete(mounted.runtime.pluginViews.drafts, id)
		mounted.runtime.releaseDraftComposer(id)
	}
}

func (mounted *windowDockedConversation) close() {
	mounted.closed = true
	if mounted.tools != nil {
		mounted.tools.close()
	}
	mounted.releaseDraft()
}
