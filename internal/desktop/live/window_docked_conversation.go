package live

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A custom renderer replaces the stock chip, including its inline model
// guidance. Never take notices from a composer that cannot render the chip.
func bindMountedModelControl(c *ui.Context, ctx *composer.Context, spec *view.ConversationSpec, ready bool) {
	draw := spec.ModelControl
	if draw == nil || ctx.SingleModel || ctx.Readonly || ctx.Child {
		return
	}
	var hint *view.ComposerNotice
	if n := ctx.Notice; n != nil && n.ModelHint {
		hint, ctx.Notice = n, nil
	}
	// The stock picker handles an empty catalog itself, without a tray
	// notice. Give custom renderers the same information once it is ready.
	if ready && len(ctx.Models) == 0 && hint == nil && ctx.Notice == nil && ctx.SelectModel != nil {
		hint = &view.ComposerNotice{
			Text: i18n.T(c, "composer_notice_no_model"), Warning: true, ModelHint: true,
			ActionLabel: i18n.T(c, "composer_manage_models"), OnAction: ctx.SelectModel,
		}
	}
	ctx.ModelPicker = spec.ModelPicker
	ctx.ModelControl = func(c *ui.Context, name, draft string, compact bool, open *bool, width float32, controls func(*ui.Context)) {
		draw(c, name, draft, compact, open, width, hint, controls)
	}
}

type windowDockedConversation struct {
	lastScope    view.ConversationDraft
	lastWorktree protocol.WorktreeID
	lastRevision protocol.SessionRevision
	// Only this mount's first send may precede the first inventory entry for its session.
	awaitingInventory protocol.SessionID
	unconfirmedDraft  bool
	// runtime is the Runtime of the mount's Node: the window's, or a peer's
	// bound runtime when spec.Node names one (node), which rebind replaces
	// when the peer reconnects.
	runtime         *Runtime
	node            protocol.NodeID
	spec            view.ConversationSpec
	resource        *protocol.ConnectionResource
	resourceSource  *conversationResourceSource
	project         *protocol.ProjectID
	session, viewed protocol.SessionID
	// Association discovery alone must not authorize product attachment edits.
	explicitSession bool
	readOnlyHistory bool
	draft           *viewmodel.Conversation
	draftID         string
	tools           *dockedToolObserver
	results         map[string][]mountedResult
	resultSession   protocol.SessionID
	resultReadOnly  bool
	sourcesOpened   protocol.SessionID
	closed          bool
	pickCancel      func()
	pickToken       uint64
	// starterSeed chooses the starters shown over starterFor, the empty
	// conversation they were chosen for.
	starterFor      string
	starterSeed     uint64
	historyPreviews *dockedHistoryPreviewCache
}

func (h *windowViewHost) mountConversation(spec view.ConversationSpec) view.Conversation {
	r := h.runtime
	var node protocol.NodeID
	if spec.Node != (protocol.NodeID{}) && spec.Node != r.controller.Target() {
		// A peer's sessions are driven by its bound runtime, as the Chat page
		// drives them; one not connected now cannot be mounted.
		node = spec.Node
		if r = r.localRuntime().runtimeFor(node.String()); r == nil || r == r.localRuntime() {
			return view.Conversation{}
		}
	}
	fixed := spec.Session != (protocol.SessionID{})
	if !h.open() || r.App.DemoOn() || fixed && (spec.Config != nil || spec.Draft != nil) ||
		!fixed && (spec.ReadOnly || spec.Association == nil && (spec.Match == nil || spec.Config == nil && spec.Draft == nil)) ||
		spec.AssociationAtSend != nil && (spec.Association == nil || spec.Match == nil) {
		return view.Conversation{}
	}
	var project *protocol.ProjectID
	if spec.Project != "" {
		id, err := protocol.ParseProjectID(spec.Project)
		if err != nil {
			return view.Conversation{}
		}
		project = &id
	}
	if spec.Association != nil {
		association := *spec.Association
		spec.Association = &association
	}
	if spec.Draft != nil {
		draft := *spec.Draft
		if draft.Team != (protocol.TeamID{}) && draft.Role != (protocol.RoleID{}) ||
			draft.DefaultTeam && (draft.Team != (protocol.TeamID{}) || draft.Role != (protocol.RoleID{})) {
			return view.Conversation{}
		}
		if project != nil {
			draft.Project = *project
		}
		if spec.Association != nil {
			draft.Association = spec.Association
		} else if draft.Association != nil {
			association := *draft.Association
			draft.Association = &association
		}
		spec.Draft = &draft
	}
	if spec.Profile != nil {
		profile := *spec.Profile
		spec.Profile = &profile
	}
	var resource *protocol.ConnectionResource
	if spec.Config != nil {
		resource = spec.Config(protocol.DefaultSessionConfig()).Resource
	}
	mounted := &windowDockedConversation{
		runtime: r, node: node, spec: spec, project: project, resource: resource,
		session: spec.Session, explicitSession: fixed, readOnlyHistory: fixed && spec.ReadOnly,
	}
	if !mounted.resourceAvailable() {
		return view.Conversation{}
	}
	if spec.Tools != nil && (spec.Tools.Publish != nil || spec.Tools.Present != nil || spec.Tools.PresentRunning != nil || spec.Tools.PresentApproval != nil || spec.Tools.PresentReadOnly != nil) {
		observer := *spec.Tools
		publish := observer.Publish
		observer.Publish = func(history view.ConversationToolHistory) {
			present := observer.Present
			if mounted.readOnlyHistory {
				present = observer.PresentReadOnly
			}
			if present != nil || observer.PresentRunning != nil || observer.PresentApproval != nil {
				mounted.projectResults(history, present)
				mounted.runtime.wake()
			}
			if publish != nil && !mounted.readOnlyHistory {
				publish(history)
			}
		}
		mounted.tools = newDockedToolObserver(r.localRuntime().ctx, observer)
	}
	result := view.Conversation{
		Render: mounted.render, Header: mounted.header, HasDraft: mounted.hasDraft, SelectedSession: mounted.selectedSession,
		SessionSources: mounted.sessionSources,
		Close: h.trackMount(nativeWindowResource{
			afterFrame: func() {
				if mounted.resourceSource != nil && !mounted.resourceSource.alive() {
					mounted.retireResources()
				}
				if !mounted.rebind() {
					return // the peer is away: keep the draft for its return
				}
				available := mounted.resourceAvailable()
				if mounted.runtime.controller.Connected() && !available {
					mounted.releaseDraft()
				}
				if mounted.tools != nil {
					mounted.observeTools(available && (!mounted.readOnlyHistory || mounted.spec.Tools.PresentReadOnly != nil))
				}
			},
			close: mounted.close,
		}),
	}
	if !fixed {
		result.Transfer = mounted
		result.FocusSession = mounted.focusSession
		result.StartNewSession = func() {
			if mounted.closed || !mounted.runtime.controller.Connected() {
				return
			}
			var prev *composer.State
			if target := mounted.target(); target != nil {
				prev = mounted.runtime.App.Composer(target.ID)
			}
			mounted.newDraft(prev)
			if mounted.draft != nil {
				mounted.runtime.App.Composer(mounted.draft.ID).Focus()
			}
		}
		result.ResumeConversation = func() {
			if mounted.available() && mounted.readOnlyHistory {
				mounted.retireResources()
				mounted.session, mounted.viewed = protocol.SessionID{}, protocol.SessionID{}
				mounted.readOnlyHistory = false
				mounted.selectTarget()
				mounted.runtime.wake()
			}
		}
	}
	if !spec.ReadOnly {
		result.PickAttachments = func(mode view.AttachmentPickMode, done func(view.AttachmentSelection, error)) bool {
			return mounted.pickAttachments(h, mode, done)
		}
		result.ReplaceProductAttachments = mounted.replaceProductAttachments
		result.ReplaceSessionProductAttachments = mounted.replaceSessionProductAttachments
		result.ReadyAttachments = mounted.readyAttachments
		result.FillPrompt = mounted.fillPrompt
		result.AppendPrompt = func(text string) bool { return mounted.stagePrompt(text, true) }
		result.InsertMention = mounted.insertMention
		result.SendMessage = func(req view.SendMessageRequest) bool {
			if !mounted.available() || mounted.readOnlyHistory || mounted.session == (protocol.SessionID{}) {
				return false
			}
			if mounted.spec.TurnContext != nil {
				if extra := strings.TrimSpace(mounted.spec.TurnContext()); extra != "" {
					if existing := strings.TrimSpace(req.Context); existing != "" {
						req.Context = extra + "\n\n" + existing
					} else {
						req.Context = extra
					}
				}
			}
			return h.sendMessage(mounted.node, mounted.session, req)
		}
		result.RenderComposer = func(c *ui.Context) { mounted.renderSurface(c, true) }
	}
	return result
}

func (mounted *windowDockedConversation) resourceAvailable() bool {
	snapshot := mounted.runtime.snapshot()
	if mounted.project != nil && !slices.ContainsFunc(snapshot.Projects, func(p protocol.Project) bool { return p.ID == *mounted.project }) {
		return false
	}
	return mounted.resource == nil || connectionResourceExists(snapshot, mounted.resource)
}

func (mounted *windowDockedConversation) available() bool {
	if mounted.closed || !mounted.rebind() {
		return false
	}
	r := mounted.runtime
	return r.ctx.Err() == nil && !r.App.DemoOn() && mounted.resourceAvailable()
}

// rebind follows a peer mount to its Node's current runtime: a peer that
// reconnects gets a new one. It reports false while the peer has none; the
// mount then stays unavailable and never turns to another Node.
func (mounted *windowDockedConversation) rebind() bool {
	if mounted.node == (protocol.NodeID{}) {
		return true
	}
	root := mounted.runtime.localRuntime()
	current := root.runtimeFor(mounted.node.String())
	if current == nil || current == root {
		return false
	}
	previous := mounted.runtime
	mounted.runtime = current
	if current != previous {
		mounted.sourcesOpened = protocol.SessionID{}
		if mounted.draft != nil {
			if comp := current.App.DraftComposer(mounted.draftID); comp != nil {
				mounted.scopeDraft(comp)
			}
		}
	}
	return true
}

func (mounted *windowDockedConversation) hasDraft() bool {
	return !mounted.closed && (mounted.keepDraft() ||
		!mounted.readOnlyHistory && mounted.session != (protocol.SessionID{}) && mounted.hasComposerDraft(mounted.session.String()))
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
	return (!session.Archived || mounted.spec.ReadOnly) && mounted.matchableHistory(session) && (mounted.spec.Match == nil || mounted.spec.Match(session))
}

func (mounted *windowDockedConversation) matchableHistory(session protocol.Session) bool {
	if fixed := mounted.spec.Session; fixed != (protocol.SessionID{}) {
		if session.ID != fixed {
			return false
		}
	} else if session.Delegation != nil {
		return false
	}
	return (mounted.project == nil || session.Project != nil && *session.Project == *mounted.project) &&
		(mounted.resource == nil || pluginNativeResourceEqual(mounted.resource, session.Config.Resource)) &&
		mounted.matchAssociation(session.Association)
}

func (mounted *windowDockedConversation) matchesReadOnlyHistory(session protocol.Session) bool {
	return mounted.spec.Session == (protocol.SessionID{}) && mounted.spec.ReadOnlyHistory != nil &&
		mounted.matchableHistory(session) && mounted.spec.ReadOnlyHistory(session)
}

func (mounted *windowDockedConversation) listedReadOnlyHistory(id protocol.SessionID) bool {
	r := mounted.runtime
	if (!mounted.spec.ReadOnly && mounted.spec.ReadOnlyHistory == nil) || r.sessionHidden(id) || r.conversationCache[id].state.Removed {
		return false
	}
	// Unlike a draft admission, history must still be in the Node's inventory.
	for _, session := range r.snapshot().Sessions {
		if session.ID == id {
			if mounted.spec.ReadOnly {
				return mounted.match(session)
			}
			return mounted.matchesReadOnlyHistory(session)
		}
	}
	return false
}

func (mounted *windowDockedConversation) matchAssociation(association *protocol.ConversationAssociation) bool {
	key := mounted.spec.Association
	if key == nil {
		return true
	}
	if association == nil {
		return false
	}
	if mounted.spec.AssociationAtSend != nil {
		return association.Namespace == key.Namespace && association.Kind == key.Kind
	}
	return association.SameIdentity(*key)
}

func (mounted *windowDockedConversation) sessions() []protocol.Session {
	all := mounted.runtime.visibleSessions()
	var matching []protocol.Session
	for i := len(all) - 1; i >= 0; i-- {
		if mounted.match(all[i]) || mounted.matchesReadOnlyHistory(all[i]) {
			matching = append(matching, all[i])
		}
	}
	slices.SortStableFunc(matching, func(a, b protocol.Session) int {
		return cmp.Compare(b.CreationOrder, a.CreationOrder)
	})
	return matching
}

func (mounted *windowDockedConversation) selectTarget() {
	if mounted.readOnlyHistory {
		// An explicitly opened record never silently becomes writable or gives
		// way to a different session when it leaves the history scope.
		if _, known := mounted.runtime.controller.SessionExists(mounted.session); known && !mounted.listedReadOnlyHistory(mounted.session) {
			mounted.newDraft(nil)
		}
		return
	}
	r := mounted.runtime
	if mounted.session == (protocol.SessionID{}) && mounted.draft != nil {
		if !mounted.unconfirmedDraft {
			return
		}
		if _, known := r.controller.SessionExists(mounted.session); !known {
			return
		}
		mounted.unconfirmedDraft = false
		if mounted.keepDraft() {
			return
		}
	}
	if mounted.session != (protocol.SessionID{}) {
		if _, known := r.controller.SessionExists(mounted.session); known && !mounted.canFocusSession(mounted.session) {
			// A different client may have rotated the current conversation.
			// Keep the transcript in place, but never offer a stale composer.
			if mounted.listedReadOnlyHistory(mounted.session) {
				mounted.showSession(mounted.session, true)
				return
			}
			mounted.newDraft(nil)
		}
		return
	}
	if _, known := r.controller.SessionExists(mounted.session); !known {
		mounted.newDraft(nil)
		mounted.unconfirmedDraft = true
		return
	}
	all := r.visibleSessions()
	var best *protocol.Session
	for i := len(all) - 1; i >= 0; i-- {
		if r.conversationCache[all[i].ID].state.Removed || !mounted.match(all[i]) {
			continue
		}
		if best == nil || all[i].CreationOrder > best.CreationOrder {
			s := all[i]
			best = &s
		}
	}
	if best != nil {
		mounted.showSession(best.ID, false)
		return
	}
	mounted.newDraft(nil)
}

func (mounted *windowDockedConversation) target() *viewmodel.Conversation {
	if !mounted.available() {
		return nil
	}
	if id := mounted.spec.Session; id != (protocol.SessionID{}) {
		r := mounted.runtime
		if mounted.draft != nil && mounted.session == (protocol.SessionID{}) {
			return mounted.draft
		}
		exists, known := r.controller.SessionExists(id)
		if mounted.awaitingInventory == id {
			if !exists && !r.sessionHidden(id) {
				if _, admitted := r.admittedSessions[id.String()]; admitted {
					return r.App.Data.FindOn(r.controller.Target().String(), id.String())
				}
			}
			mounted.awaitingInventory = protocol.SessionID{}
		}
		if known && !exists {
			// A module's filtered or read-only mount cannot create an
			// unrestricted replacement for an inaccessible record.
			if mounted.spec.ReadOnly || mounted.spec.Match != nil {
				return nil
			}
			location, path := r.draftLocation(mounted.lastScope.Project, mounted.lastWorktree)
			if location != nil {
				mounted.project = &mounted.lastScope.Project
			}
			scope := mounted.lastScope
			scope.Project = protocol.ProjectID{}
			if mounted.spec.Association != nil {
				scope.Association = mounted.spec.Association
			}
			mounted.spec.Draft = &scope
			mounted.newDraft(nil)
			r.App.Composer(mounted.draftID).Worktree = path
			return mounted.draft
		}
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
			revision := protocol.SessionRevision{Session: id, Revision: session.Revision}
			if mounted.lastRevision != revision {
				mounted.lastRevision, mounted.lastWorktree = revision, session.Worktree
				mounted.lastScope = replacementDraftScope(session)
			}
			if session.Delegation != nil {
				return r.childConversationView(id, session.Activity.Title)
			}
			return r.App.Data.FindOn(r.controller.Target().String(), id.String())
		}
		return nil
	}
	mounted.selectTarget()
	if mounted.readOnlyHistory {
		return nil
	}
	if mounted.session == (protocol.SessionID{}) {
		return mounted.draft
	}
	r := mounted.runtime
	return r.App.Data.FindOn(r.controller.Target().String(), mounted.session.String())
}

func replacementDraftScope(session protocol.Session) view.ConversationDraft {
	var scope view.ConversationDraft
	if session.Project != nil {
		scope.Project = *session.Project
		return scope
	}
	a := session.Association
	if a == nil || !protocol.IsNativeDiscussionNamespace(a.Namespace) || a.Channel != nil {
		return scope
	}
	// A personal directory discussion uses the same identity for its
	// association and its captured recipient, even over a remote connection.
	association := *a
	switch {
	case isDirectoryTeamSession(session):
		association.RequestedDirectory, scope.Team = "team", session.Roles.Team.ID
	case a.IsGroupChat():
	case session.Roles.Team == nil && len(session.Roles.Profiles) == 1 && a.ID == session.Roles.Profiles[0].ID.String():
		association.RequestedDirectory, scope.Role = "role", session.Roles.Profiles[0].ID
	default:
		return scope
	}
	scope.Association = &association
	return scope
}

func (mounted *windowDockedConversation) selectedSession() protocol.SessionID {
	if mounted.closed || mounted.readOnlyHistory && (!mounted.available() || !mounted.listedReadOnlyHistory(mounted.session)) {
		return protocol.SessionID{}
	}
	return mounted.session
}

func (mounted *windowDockedConversation) focusSession(id protocol.SessionID) bool {
	if id == (protocol.SessionID{}) || mounted.spec.Session != (protocol.SessionID{}) || !mounted.available() {
		return false
	}
	if mounted.canFocusSession(id) {
		mounted.showSession(id, false)
		mounted.explicitSession = true
		return true
	}
	if mounted.listedReadOnlyHistory(id) {
		mounted.showSession(id, true)
		return true
	}
	if _, known := mounted.runtime.controller.SessionExists(id); known {
		mounted.newDraft(nil)
	}
	return false
}

func (mounted *windowDockedConversation) canFocusSession(id protocol.SessionID) bool {
	r := mounted.runtime
	if r.sessionHidden(id) || r.conversationCache[id].state.Removed {
		return false
	}
	session, ok := r.sessionWithID(id)
	return ok && mounted.match(session)
}

func (mounted *windowDockedConversation) showSession(id protocol.SessionID, readOnlyHistory bool) {
	if id == mounted.session && readOnlyHistory == mounted.readOnlyHistory {
		return
	}
	mounted.retireResources()
	if !mounted.keepDraft() {
		mounted.releaseDraft()
	}
	mounted.session, mounted.viewed = id, protocol.SessionID{}
	mounted.explicitSession = false
	mounted.readOnlyHistory = readOnlyHistory
	mounted.runtime.wake()
}

func (mounted *windowDockedConversation) overview(c *ui.Context) (string, *composer.Overview) {
	// Keep the overview available on new drafts as well so Bot and Group
	// conversations expose members, bound projects, and external channels
	// before the first message is sent.
	if mounted.spec.Overview == nil {
		if target := mounted.target(); target != nil && mounted.draft != target && mounted.session != (protocol.SessionID{}) {
			if ov := mounted.runtime.sessionOverview(c, target); ov != nil && ov.Session {
				return target.ID, ov
			}
		}
		return "", nil
	}
	co := mounted.spec.Overview(c)
	if co == nil {
		return "", nil
	}
	key := fmt.Sprintf("docked-overview/%p", mounted)
	if mounted.spec.ResourcePanelScope != nil {
		if scope := mounted.spec.ResourcePanelScope(); scope != "" {
			key = scope
		}
	}
	return key, &composer.Overview{
		Title:      co.Title,
		Icon:       co.Icon,
		Active:     co.Active,
		Badge:      co.Badge,
		Attention:  co.Attention,
		CustomBody: co.Render,
		Opened:     co.OnOpen,
	}
}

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
		var draftScope *view.ConversationDraft
		if target == mounted.draft {
			draftScope = mounted.spec.Draft
			if mounted.project != nil {
				comp.Project = mounted.project.String()
			} else if mounted.resource != nil {
				comp.Project = ""
				comp.Worktree = ""
			}
		}
		models := mounted.profileModels(target.ID)
		if len(models) > 0 && !slices.ContainsFunc(models, func(m composer.Model) bool { return m.ID == comp.Model }) {
			comp.Model, comp.Features, comp.Effort = models[0].ID, nil, 0
		}
		if mounted.spec.Permission != nil {
			if r.composerPermissions == nil {
				r.composerPermissions = map[*composer.State]func() protocol.Permission{}
			}
			r.composerPermissions[comp] = mounted.spec.Permission
		}
		var fixedRole protocol.RoleID
		if mounted.spec.Draft != nil {
			fixedRole = mounted.spec.Draft.Role
		}
		context, actions := r.scopedConversation(c, target, comp, draftScope, fixedRole, mounted.spec.ProjectMentions, mounted.spec.HideModeControls, mounted.spec.HideModelControls)
		if r.App.LongTasks && (context.DiscussionOnly || mounted.spec.ProjectMentions) {
			context.LongTaskMode = &r.App.LongTaskMode
		}
		if profile := mounted.spec.Profile; profile != nil {
			context.SingleModel, context.HideDevelopment = true, profile.HideDevelopment
			context.Models, context.Teams = models, nil
			context.Commands = slices.DeleteFunc(slices.Clone(context.Commands), func(ref composer.Reference) bool {
				return ref.Kind != composer.Compact && ref.Kind != composer.Skill
			})
			comp.Team, comp.MemberModels = "", nil
			if len(models) == 0 {
				context.ProfileModels = r.emptyProfileModelStatus(target.ID)
				context.SendBlocked = true
			}
		}
		if mounted.spec.HideModelControls && len(context.Commands) > 0 {
			context.Commands = slices.DeleteFunc(slices.Clone(context.Commands), func(ref composer.Reference) bool {
				return ref.Kind == composer.ModelCommand || ref.Kind == composer.EffortCommand ||
					ref.Kind == composer.Page && (ref.ID == "model" || ref.ID == "reasoning")
			})
		}
		if mounted.spec.Session != (protocol.SessionID{}) || mounted.spec.ReadOnly || mounted.readOnlyHistory ||
			mounted.session == (protocol.SessionID{}) || target.Running() || r.draftSubmitted(target) {
			context.NewSession = nil
			context.Commands = slices.DeleteFunc(slices.Clone(context.Commands), func(ref composer.Reference) bool {
				return ref.Kind == composer.NewSession
			})
		} else {
			// Mounted continuous chats (such as Bot and Group chats with HideNewSession)
			// still expose /new so the user can clear history and start fresh.
			if !slices.ContainsFunc(context.Commands, func(ref composer.Reference) bool { return ref.Kind == composer.NewSession }) {
				context.Commands = append([]composer.Reference{{
					ID:          "new",
					Kind:        composer.NewSession,
					Label:       "/new",
					Description: "chat_new",
					Key:         true,
					Icon:        icons.Plus,
					Group:       "composer_group_session",
				}}, context.Commands...)
			}
			selected := mounted.session
			context.NewSession = func() {
				if mounted.closed || mounted.readOnlyHistory || mounted.target() != target || mounted.session != selected ||
					!r.controller.Connected() || target.Running() || r.draftSubmitted(target) {
					return
				}
				mounted.newDraft(r.App.Composer(target.ID))
				if mounted.draft != nil {
					r.App.Composer(mounted.draft.ID).Focus()
				}
			}
		}
		projectSessionMode := false
		if mounted.spec.Session != (protocol.SessionID{}) && !mounted.spec.HideModeControls &&
			mounted.spec.ComposerToolbar == nil && mounted.spec.Profile == nil {
			if s, ok := r.session(target.ID); ok && s.Project != nil && !isDiscussionOnlySession(s) && !delegated(s) {
				projectSessionMode = true
			}
		}
		if projectSessionMode {
			context.LocationLocked, context.Docked, context.HideExecutionLocation = true, false, false
			if mounted.spec.ComposerPlaceholder == nil {
				context.Placeholder = ""
			}
		} else {
			context.LocationLocked, context.Docked, context.HideExecutionLocation = true, true, true
		}
		context.HideModelPicker = mounted.spec.HideModelControls
		// A custom panel can expose sign-in independently from the explicit
		// management action. Keep the latter pointing at provider settings.
		if mounted.spec.ModelControl != nil && context.SelectModel != nil && context.Notice != nil &&
			context.Notice.ModelHint && context.Notice.ActionLabel == i18n.T(c, "composer_manage_models") {
			context.Notice.OnAction = context.SelectModel
		}
		if context.HideModelPicker && context.Notice != nil && context.Notice.ActionLabel == i18n.T(c, "composer_select_model") {
			// When the composer's inline model picker chip is hidden, OpenModelPicker
			// has no rendered anchor; route the notice action to the Bot/Group editor
			// or provider settings instead of a dead button.
			switch {
			case mounted.spec.Draft != nil && mounted.spec.Draft.Role != (protocol.RoleID{}) && context.EditRole != nil:
				roleID := mounted.spec.Draft.Role.String()
				context.Notice.OnAction = func() { context.EditRole(roleID) }
			case mounted.spec.Draft != nil && mounted.spec.Draft.Team != (protocol.TeamID{}) && context.EditTeam != nil:
				teamID := mounted.spec.Draft.Team.String()
				context.Notice.OnAction = func() { context.EditTeam(teamID) }
			case context.SelectModel != nil:
				context.Notice.OnAction = context.SelectModel
			default:
				context.Notice.ActionLabel, context.Notice.OnAction = "", nil
			}
		}
		context.ExecutorMentions = mounted.spec.ExecutorMentions
		if mounted.spec.ComposerPlaceholder != nil {
			if ph := strings.TrimSpace(mounted.spec.ComposerPlaceholder(c)); ph != "" {
				context.Placeholder = ph
			}
		}
		context.TopSlot, context.ToolbarSlot = mounted.spec.ComposerTop, mounted.spec.ComposerToolbar
		context.ToolbarCompactSlot = mounted.spec.ComposerToolbarCompact
		context.AttachMenu = mounted.spec.ComposerAttachMenu
		comp.Meter.SimpleFooter = mounted.spec.SimpleMeterFooter
		if mounted.spec.ComposerNotice != nil && (context.Notice == nil || context.Notice.ModelHint && len(context.Models) > 0) {
			if notice := mounted.spec.ComposerNotice(c); notice != nil && strings.TrimSpace(notice.Text) != "" {
				context.Notice = notice
			}
		}
		if mounted.spec.ModelControl != nil {
			bindMountedModelControl(c, context, &mounted.spec, r.modelProjection.ready && r.controller.Connected() && !comp.Running)
		}
		var resourceSource *conversationResourceSource
		if live, valid := actions.(*conversationActions); valid {
			live.mounted = mounted
			if !composerOnly {
				resourceSource = mounted.bindResources(target, false)
				live.resourceSource = resourceSource
			}
			if mounted.spec.Draft != nil {
				live.fixedRole = mounted.spec.Draft.Role
			}
			if mounted.spec.CanSend != nil || mounted.spec.SendBlocked != nil || mounted.spec.Session == (protocol.SessionID{}) {
				session := mounted.session
				live.canSend = func() bool {
					return !mounted.closed && !mounted.readOnlyHistory && mounted.session == session &&
						(session != (protocol.SessionID{}) || mounted.draft == target) &&
						(mounted.spec.CanSend == nil || mounted.spec.CanSend()) &&
						(mounted.spec.SendBlocked == nil || !mounted.spec.SendBlocked())
				}
				context.SendBlocked = !live.sendAllowed() || context.SendBlocked
			}
			if mounted.draft == target {
				live.draft = draftScope
				live.association = mounted.spec.Association
				live.mountedDraft = mounted
				context.SendBlocked = context.SendBlocked || mounted.project != nil && r.draftWorktree(comp, mounted.project) == nil
				live.created = func(session protocol.Session) {
					if mounted.closed || mounted.draft != target {
						return
					}
					if mounted.spec.Session != (protocol.SessionID{}) {
						// The first send in a replacement draft pins its own new session.
						mounted.spec.Session = session.ID
						mounted.awaitingInventory = session.ID
					}
					if mounted.match(session) {
						mounted.releaseDraft()
						if mounted.session == (protocol.SessionID{}) {
							mounted.session = session.ID
							mounted.explicitSession = true
						}
						r.wake()
					}
				}
			}
		}
		if mounted.spec.Draft != nil {
			// The mount owns execution scope; compact settings must not offer it as
			// another project picker alongside the caller's workspace navigation.
			context.HideExecutionLocation = true
			context.WorkspaceProject = mounted.workspaceProjectPicker(target)
			mounted.projectScope(target, comp, context)
		}
		if context.Notice != nil {
			context.AboveSlot = nil
		} else if starters := mounted.promptSlot(target, comp); starters != nil {
			context.AboveSlot = starters
		}
		if composerOnly {
			context.MaxWidth = max(mounted.spec.ComposerMaxWidth, 0)
			context.EditorMinHeight = max(mounted.spec.ComposerEditorMinHeight, 0)
			context.AboveSlot = joinSlots(mounted.spec.ComposerAbove, context.AboveSlot)
			composer.View(c, comp, context, actions)
			return
		}
		overviewKey, overview := mounted.overview(c)
		r.App.PublishOverview(c, overviewKey, overview)
		if mounted.spec.Draft != nil && len(target.Turns) == 0 && (mounted.draft == target || !target.Session.Loading &&
			target.Session.Connection == conversation.Connected && target.Session.Diagnostic == nil && !context.Activity.Unsynced) {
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
		display := target
		var local viewmodel.Conversation
		cloned := false
		ensureLocal := func() *viewmodel.Conversation {
			if !cloned {
				local = *target
				display = &local
				cloned = true
			}
			return &local
		}
		if mounted.awaitingFirstResults(c, body, target) {
			local := ensureLocal()
			local.Session.Loading, local.Turns = true, nil
		} else if mounted.resultSession != (protocol.SessionID{}) && mounted.resultSession.String() == target.ID && len(mounted.results) != 0 {
			ensureLocal().Session.RenderTurnResult = mounted.renderResults
		}
		if mounted.spec.DefaultSpeaker != nil {
			if def := mounted.spec.DefaultSpeaker(); def.Name != "" {
				s := &ensureLocal().Session
				s.DefaultSpeaker, s.DefaultSpeakerAvatar = def.Name, def.Avatar
			}
		}
		if mounted.spec.HideTurnMenus {
			ensureLocal().Session.HideTurnMenus = true
		}
		if mounted.spec.HideTurnChanges {
			ensureLocal().Session.HideTurnChanges = true
		}
		if mounted.spec.ReplyFooter != nil {
			ensureLocal().Session.ReplyFooter = mounted.spec.ReplyFooter
		}
		if resourceSource != nil {
			localSession := &ensureLocal().Session
			localSession.OpenTurnLink = resourceSource.openTurnLink
			if id, err := protocol.ParseSessionID(target.ID); err == nil {
				if state, ok := r.conversationState(id); ok && !state.Removed {
					localSession.References = r.scopedConversationReferences(resourceSource, state.Snapshot.Page)
				}
			}
		}
		slot := fmt.Sprintf("docked/%p/%s", mounted, display.ID)
		r.drawDockedConversation(c, slot, display, comp, context, actions, mounted.spec.Draft == nil, mounted.spec.EmptyState)
	})
}

// promptSlot is the row of the spec's Prompts over the composer, while the
// conversation has no turns and nothing is being sent; nil otherwise. The
// starters chosen from a longer list stay until another conversation shows.
func (mounted *windowDockedConversation) promptSlot(target *viewmodel.Conversation, comp *composer.State) func(*ui.Context) {
	if mounted.spec.Prompts == nil || len(target.Turns) != 0 || target.Session.Loading || mounted.runtime.draftSubmitted(target) {
		return nil
	}
	prompts := slices.DeleteFunc(slices.Clone(mounted.spec.Prompts()), func(p view.ConversationPrompt) bool { return p.Label == "" })
	if len(prompts) == 0 {
		return nil
	}
	prompts = mounted.starters(target.ID, prompts)
	return func(c *ui.Context) {
		promptCapsules(c, prompts, func(text string) {
			if comp.FillPrompt(text) {
				mounted.runtime.wake()
			}
		})
	}
}

// starters picks the prompts shown over the conversation target, choosing
// again only when another conversation or draft shows.
func (mounted *windowDockedConversation) starters(target string, prompts []view.ConversationPrompt) []view.ConversationPrompt {
	if mounted.starterFor != target {
		mounted.starterFor, mounted.starterSeed = target, rand.Uint64()
	}
	return pickStarters(prompts, mounted.starterSeed)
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
		if mounted.awaitingFirstResults(c, body, cv) {
			return
		}
		if mounted.resultSession == id && len(mounted.results) != 0 {
			cv.Session.RenderTurnResult = mounted.renderResults
		} else {
			cv.Session.RenderTurnResult = nil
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

func (r *Runtime) projectDockedHistory(ctx context.Context, c *ui.Context, id protocol.SessionID, cv *viewmodel.Conversation, messages *conversation.State) {
	r.conversationSeen[id] = true
	if r.conversationWatches[id] == nil {
		r.startConversationFeed(id, c.Locale())
	}
	feed := r.conversationFeeds[id]
	if feed != nil {
		feed.setLanguage(c.Locale())
		if r.conversationCopies == nil {
			r.takeConversationFeed(id, feed)
		}
	}
	state, ok := r.conversationState(id)
	if !ok || state.Removed {
		return
	}
	cached := r.conversationCache[id]
	saved := r.conversationPresentations[cv]
	if saved.generation == 0 || saved.generation != cached.generation || saved.language != c.Locale() {
		p := cached.prepared
		switch {
		case p != nil && p.language == c.Locale():
			cached.prepared = nil
			r.conversationCache[id] = cached
		case feed == nil:
			p = r.prepareConversation(id, state, c.Locale())
		default:
			p = nil
			if !state.Loading && saved.requested <= cached.request {
				saved.requested = feed.request.Add(1)
				feed.refresh()
			}
		}
		if p != nil {
			cv.Turns, cv.Session = p.view.Turns, p.view.Session
			messages.SetReferences(cv.ID, p.references)
			r.replaceTranscriptAttachmentSources(id)
			r.bindAttachmentSources(cv.ID, state.Snapshot.Page, p.attachments)
			r.projectConversationAssets(cv, state, p.attachments)
			markDockedHistoryReadOnly(cv.Turns)
			if cv.Session.Diagnostic != nil {
				cv.Session.Diagnostic.Title = i18n.T(c, cv.Session.Diagnostic.Title)
			}
			if p.blank && !state.LoadingOlder && state.OlderErr == nil {
				r.async(func() { _ = r.controller.LoadBlankConversationTurn(ctx, id) })
			}
			saved.generation, saved.language, saved.connection, saved.clocks = cached.generation, p.language, cv.Session.Connection, p.clocks
		}
	}
	cv.Session.ReadOnly = true
	cv.Session.LoadingOlder, cv.Session.OlderFailed = state.LoadingOlder, state.OlderErr != nil
	cv.Session.Connection = saved.connection
	if !r.controller.Connected() {
		cv.Session.Connection = conversation.Reconnecting
	}
	saved.clocks.advance(cv.Turns, c.Now())
	cv.Session.ResolveImage, cv.Session.ResolveViewerImage = r.resolveConversationImage, r.resolveConversationViewerImage
	cv.Session.OpenTurnLink = r.openTurnChatLink
	cv.Session.Embed = func(_, turn, dest, label string, image bool) (conversation.Embed, bool) {
		embed, ok := r.chatEmbed(cv, turn, dest, label, image)
		if embed.File != nil {
			embed.File.Editable = false
		}
		return embed, ok
	}
	saved.mounted = true
	r.saveConversationPresentation(cv, saved)
}

func markDockedHistoryReadOnly(turns []conversation.Turn) {
	for i := range turns {
		turn := &turns[i]
		turn.Controls = conversation.Controls{ReadOnly: true}
		turn.Editing, turn.Reply.Changes, turn.Reply.LoginRecovery = nil, nil, false
		for j := range turn.Files {
			turn.Files[j].Editable = false
		}
		for j := range turn.Reply.Blocks {
			block := &turn.Reply.Blocks[j]
			for k := range block.Files {
				block.Files[k].Editable = false
			}
			for k := range block.Calls {
				call := &block.Calls[k]
				if load := call.Load; load != nil {
					call.Load = func(apply func(*conversation.Output)) func() {
						return load(func(output *conversation.Output) {
							if output != nil {
								output.AttachCards = nil
							}
							apply(output)
						})
					}
				}
			}
		}
	}
}

// Only transcript reads are forwarded. Do not embed the writable actions (or
// give them a composer): this view must not expose their other interfaces.
type dockedHistoryActions struct {
	live    *conversationActions
	current func() bool
	older   func()
	start   func(string)
}

func (a dockedHistoryActions) LoadOlder() {
	if a.current() {
		a.older()
	}
}
func (a dockedHistoryActions) ReturnToLatest(ctx context.Context) {
	if a.current() {
		a.live.ReturnToLatest(ctx)
	}
}
func (a dockedHistoryActions) Start(text string) {
	if a.current() {
		a.start(text)
	}
}
func (a dockedHistoryActions) Read(turn, text string) {
	if a.current() {
		a.live.Read(turn, text)
	}
}
func (a dockedHistoryActions) Export(turn string, format conversation.ExportFormat) {
	if a.current() {
		a.live.Export(turn, format)
	}
}
func (a dockedHistoryActions) OpenFile(file conversation.File) {
	if a.current() {
		file.Editable = false
		a.live.OpenFile(file)
	}
}
func (a dockedHistoryActions) FileAction(file conversation.File, action conversation.FileAction) {
	switch action {
	case conversation.Download, conversation.OpenExternal, conversation.Reveal, conversation.ExportDocumentHTML, conversation.ExportDocumentImage:
		if a.current() {
			file.Editable = false
			a.live.FileAction(file, action)
		}
	}
}
func (a dockedHistoryActions) ImageAction(action kit.ImageAction, image conversation.Image) {
	if a.current() {
		a.live.ImageAction(action, image)
	}
}
func (a dockedHistoryActions) OpenChild(id string) {
	if a.current() {
		a.live.OpenChild(id)
	}
}
func (dockedHistoryActions) Retry(string)            {}
func (dockedHistoryActions) ResumeLogin(string)      {}
func (dockedHistoryActions) Fork(string)             {}
func (dockedHistoryActions) Rewind(string)           {}
func (dockedHistoryActions) Worktree(string)         {}
func (dockedHistoryActions) Edit(string)             {}
func (dockedHistoryActions) SaveEdit(string, string) {}
func (dockedHistoryActions) CancelEdit(string)       {}
func (dockedHistoryActions) Undo(string, string)     {}
func (dockedHistoryActions) Review(string, string)   {}
func (dockedHistoryActions) Quote(string)            {}

func (mounted *windowDockedConversation) workspaceProjectPicker(target *viewmodel.Conversation) *composer.WorkspaceProjectPicker {
	draft, selectProject := mounted.spec.Draft, mounted.spec.SelectWorkspaceProject
	if draft == nil || selectProject == nil || draft.Role == (protocol.RoleID{}) && draft.Team == (protocol.TeamID{}) && !draft.DefaultTeam {
		return nil
	}
	selected := ""
	if draft.Project != (protocol.ProjectID{}) {
		selected = draft.Project.String()
	}
	r, session := mounted.runtime, mounted.session
	return &composer.WorkspaceProjectPicker{Node: r.controller.Target().String(), Selected: selected, Select: func(id string) {
		if mounted.closed || r.ctx.Err() != nil || r.App.DemoOn() || !mounted.resourceAvailable() ||
			mounted.session != session || session == (protocol.SessionID{}) && mounted.draft != target {
			return
		}
		var project protocol.ProjectID
		if id != "" {
			var err error
			project, err = protocol.ParseProjectID(id)
			if err != nil {
				return
			}
		}
		selectProject(project)
	}}
}

// The existing composer shares its model controls with the execution picker.
// Limit the picker without locking the whole control or changing its model.
func (mounted *windowDockedConversation) projectScope(target *viewmodel.Conversation, comp *composer.State, ctx *composer.Context) {
	draft := mounted.spec.Draft
	if mounted.draft == target && draft.Team == (protocol.TeamID{}) && draft.Role == (protocol.RoleID{}) && !draft.DefaultTeam {
		return
	}
	switch {
	case draft.Role != (protocol.RoleID{}):
		ctx.FixedRecipient = composer.FixedRecipient{Role: draft.Role.String()}
	case draft.Team != (protocol.TeamID{}):
		ctx.FixedRecipient = composer.FixedRecipient{Team: draft.Team.String()}
	case draft.DefaultTeam:
		ctx.FixedRecipient = composer.FixedRecipient{Team: defaultTeamID}
	}
	comp.SelectTeam = func(string) bool { return false }
	comp.SelectRole = func(string) bool { return false }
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
	mounted.explicitSession = false
	mounted.readOnlyHistory, mounted.unconfirmedDraft = false, false
	r := mounted.runtime
	if mounted.draft != nil {
		// History can be viewed without releasing the owner's unsent draft.
		mounted.session, mounted.viewed = protocol.SessionID{}, protocol.SessionID{}
		r.wake()
		return
	}
	// Draft IDs and plugin drafts are the window's, whichever Node runs them.
	root := r.localRuntime()
	root.drafts++
	id := fmt.Sprintf("draft/native/%d", root.drafts)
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
	if mounted.project != nil {
		comp.Project = mounted.project.String()
	} else if draft := mounted.spec.Draft; draft != nil && draft.Project != (protocol.ProjectID{}) {
		comp.Project = draft.Project.String()
	} else {
		comp.Project = ""
		comp.Worktree = ""
	}
	mounted.scopeDraft(comp)
	r.composerInitialized[id] = true
	root.pluginViews.drafts[id] = target
	mounted.session, mounted.viewed = protocol.SessionID{}, protocol.SessionID{}
	mounted.draft, mounted.draftID = target, id
	r.wake()
}

// Resolve only models the current Node offers this session. The display key
// includes its provider, so identically named models never cross channels.
func (mounted *windowDockedConversation) profileModels(id string) []composer.Model {
	p := mounted.spec.Profile
	if p == nil {
		return nil
	}
	r := mounted.runtime
	qualified := make(map[string]bool)
	for _, provider := range r.snapshot().Providers {
		if !provider.Enabled || !r.hasLocalProviderCredential(provider) {
			continue
		}
		for _, model := range provider.Models {
			if p.RequireTools && !model.Tools {
				continue
			}
			if p.MatchModel == nil || p.MatchModel(view.ComposerModel{Provider: provider.ID.String(), Model: model}) {
				qualified[modelKey(provider.ID, model.ID)] = true
			}
		}
	}
	var models []composer.Model
	for _, model := range r.offeredModels(id, r.models()) {
		if qualified[model.ID] {
			models = append(models, model)
		}
	}
	return models
}

// An empty offer is actionable only once the Node's provider list is known.
func (r *Runtime) emptyProfileModelStatus(id string) composer.ProfileModelStatus {
	if !r.controller.Connected() {
		err := r.controller.Err()
		code := faultCode(err)
		// The Client retries only these faults while opening a snapshot.
		if err == nil || code == protocol.ErrorCodeUnavailable || code == protocol.ErrorCodeBusy {
			return composer.ProfileModelsConnecting
		}
		return composer.ProfileModelsUnavailable
	}
	// The Client can publish a provider update between projecting models and
	// drawing a mount. Wait for that projection rather than reporting no models.
	if !r.modelProjection.ready || r.modelProjection.source.providers != r.controller.ProviderRevision() {
		return composer.ProfileModelsLoading
	}
	if session, exists := r.session(id); exists && session.Profile != nil && session.Profile.Source != r.controller.Target() {
		// A session bound to a different source can't use this Node's models.
		return composer.ProfileModelsUnavailable
	}
	return composer.ProfileModelsEmpty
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
		case draft.Association.IsGroupChat():
			comp.Team, comp.Mode, comp.Permission = "", composer.Code, composer.AskFirst
		case draft.Team != (protocol.TeamID{}):
			comp.Team = draft.Team.String()
			snapshot := r.snapshot()
			for _, team := range snapshot.Teams {
				if team.ID == draft.Team {
					if leadModel := teamLeadRoleModel(team, snapshot.Roles); leadModel != nil {
						choice := roleModelChoice(comp, leadModel, r.models())
						comp.Model, comp.Effort, comp.Features = choice.Model, choice.Effort, choice.Features
					} else {
						comp.Model, comp.Effort, comp.Features = "", 0, nil
					}
					break
				}
			}
		case draft.DefaultTeam:
			comp.Team = defaultTeamID
			comp.Model, comp.Effort, comp.Features = "", 0, nil
			for _, role := range r.snapshot().Roles {
				if role.Model != nil {
					choice := roleModelChoice(comp, role.Model, r.models())
					comp.Model, comp.Effort, comp.Features = choice.Model, choice.Effort, choice.Features
					break
				}
			}
		case draft.Role != (protocol.RoleID{}):
			// A team execution with no named team also represents a captured
			// single role. The start request supplies the actual roster.
			comp.Team = defaultTeamID
			for _, role := range r.snapshot().Roles {
				if role.ID == draft.Role {
					if role.Model != nil {
						choice := roleModelChoice(comp, role.Model, r.models())
						comp.Model, comp.Effort, comp.Features = choice.Model, choice.Effort, choice.Features
					} else {
						comp.Model, comp.Effort, comp.Features = "", 0, nil
					}
					break
				}
			}
		}
	}
	if mounted.resource != nil {
		base.Resource = mounted.resource
	}
	if mounted.spec.Permission != nil {
		if r.composerPermissions == nil {
			r.composerPermissions = map[*composer.State]func() protocol.Permission{}
		}
		r.composerPermissions[comp] = mounted.spec.Permission
		perm := mounted.spec.Permission()
		if perm == "" {
			perm = protocol.PermissionSmart
		}
		base.Permission = perm
		comp.Permission = permissionChoice(perm)
	} else {
		base.Permission = protocol.PermissionAsk
		comp.Permission = composer.AskFirst
	}
	r.setComposerBase(comp, base)
}

func (m *windowDockedConversation) ProductAttachmentKeys() ([]string, bool) {
	if m.closed || m.draft == nil || m.draftID == "" || m.session != (protocol.SessionID{}) || m.runtime.draftSubmitted(m.draft) {
		return nil, false
	}
	c := m.runtime.App.DraftComposer(m.draftID)
	if c == nil {
		return nil, false
	}
	var keys []string
	for _, a := range c.Attachments {
		if a.ProductKey != "" {
			keys = append(keys, a.ProductKey)
		}
	}
	return keys, true
}

// MoveInputTo only accepts two live drafts on the same node. Never move
// session files, an uploading card, or the input of a pending submission.
func (m *windowDockedConversation) MoveInputTo(target view.DraftTransfer) bool {
	dst, ok := target.(*windowDockedConversation)
	if !ok || m == dst || m.runtime != dst.runtime {
		return false
	}
	// A newly mounted destination may not have rendered its first frame yet.
	// Resolve its actual target before testing that it owns an unsent draft.
	if dst.draft == nil && dst.target() == nil {
		return false
	}
	r := m.runtime
	for _, v := range []*windowDockedConversation{m, dst} {
		if v.closed || v.readOnlyHistory || v.spec.ReadOnly || v.resource != nil || v.draft == nil || v.session != (protocol.SessionID{}) || !v.available() || r.draftSubmitted(v.draft) || v.pickCancel != nil {
			return false
		}
	}
	if (m.project == nil) != (dst.project == nil) || m.project != nil && *m.project != *dst.project {
		return false
	}
	src, dest := r.App.Composer(m.draftID), r.App.Composer(dst.draftID)
	if src.Project != dest.Project || src.Host != dest.Host {
		return false
	}
	if len(src.Attachments) > 0 {
		if _, ok := m.readyAttachments(); !ok {
			return false
		}
	}
	if !src.MoveInputTo(dest) {
		return false
	}
	for _, a := range dest.Attachments {
		rec := r.attachments.items[a]
		delete(r.attachments.files, attachmentKey(m.draftID, rec.ready.ID.String()))
		rec.composer, rec.conversation = dest, dst.draftID
		r.registerConversationAttachment(dst.draftID, *rec.ready)
	}
	r.wake()
	return true
}

func (mounted *windowDockedConversation) releaseDraft() {
	if id := mounted.draftID; id != "" {
		r := mounted.runtime
		// The first turn owns files it has captured. Otherwise only the
		// abandoned draft's product cards are this mount's to retire.
		if comp := r.App.DraftComposer(id); comp != nil && !r.draftSubmitted(mounted.draft) {
			for _, card := range slices.Clone(comp.Attachments) {
				if card.ProductKey != "" {
					r.retireProductAttachment(comp, card)
				}
			}
		}
		mounted.draft, mounted.draftID = nil, ""
		delete(r.localRuntime().pluginViews.drafts, id)
		r.releaseDraftComposer(id)
	}
}

func (mounted *windowDockedConversation) close() {
	if mounted.pickCancel != nil {
		mounted.pickCancel()
	}
	mounted.closed = true
	mounted.sourcesOpened = protocol.SessionID{}
	mounted.retireResources()
	mounted.results = nil
	if mounted.tools != nil {
		mounted.tools.close()
	}
	mounted.releaseDraft()
}

func (mounted *windowDockedConversation) sessionSources(c *ui.Context) []view.ConversationSource {
	if !mounted.available() || mounted.session == (protocol.SessionID{}) || mounted.runtime == nil {
		return nil
	}
	target := mounted.target()
	if target == nil || target == mounted.draft {
		return nil
	}
	ov := mounted.runtime.sessionOverview(c, target)
	if ov == nil || !ov.Session {
		return nil
	}
	if ov.Opened != nil && mounted.sourcesOpened != mounted.session {
		mounted.sourcesOpened = mounted.session
		ov.Opened(true)
	}
	var out []view.ConversationSource
	seenURI := make(map[string]bool)
	addCitation := func(cit conversation.Citation) {
		uri := strings.TrimSpace(cit.URI)
		if uri == "" || seenURI[uri] {
			return
		}
		seenURI[uri] = true
		openFn := ov.OpenSource
		out = append(out, view.ConversationSource{
			Label: cmp.Or(strings.TrimSpace(cit.Title), uri),
			URI:   uri,
			Kind:  "url",
			Open: func() {
				if openFn != nil {
					openFn(uri)
				}
			},
		})
	}
	for _, turn := range target.Turns {
		if turn.Compaction != nil {
			continue
		}
		for _, block := range turn.Reply.Blocks {
			for _, src := range block.Sources {
				addCitation(src)
			}
		}
		for _, cit := range turn.Reply.Citations {
			addCitation(cit)
		}
	}
	for _, cit := range ov.Citations {
		addCitation(cit)
	}
	seenID := make(map[string]bool)
	for _, src := range ov.Sources {
		id := strings.TrimSpace(src.ID)
		if id == "" || seenID[id] {
			continue
		}
		seenID[id] = true
		openFn := ov.OpenAsset
		out = append(out, view.ConversationSource{
			ID:    id,
			Label: cmp.Or(strings.TrimSpace(src.Label), strings.TrimSpace(src.Name), id),
			Kind:  "file",
			Open: func() {
				if openFn != nil {
					openFn(id)
				}
			},
		})
	}
	return out
}

func (mounted *windowDockedConversation) fillPrompt(text string) bool {
	return mounted.stagePrompt(text, false)
}

func (mounted *windowDockedConversation) stagePrompt(text string, appendText bool) bool {
	target := mounted.target()
	r := mounted.runtime
	if target == nil || mounted.readOnlyHistory || r.draftSubmitted(target) || mounted.draft == nil && !r.controller.Connected() || strings.TrimSpace(text) == "" {
		return false
	}
	editor := r.App.Composer(target.ID)
	if appendText && editor.Draft != "" {
		text = editor.Draft + "\n\n" + text
	}
	if !editor.FillPrompt(text) {
		return false
	}
	r.wake()
	return true
}

func (mounted *windowDockedConversation) insertMention(kind, id string) bool {
	target := mounted.target()
	r := mounted.runtime
	if target == nil || mounted.readOnlyHistory || r.draftSubmitted(target) || mounted.draft == nil && !r.controller.Connected() || id == "" {
		return false
	}
	comp := r.App.Composer(target.ID)
	var draftScope *view.ConversationDraft
	if target == mounted.draft {
		draftScope = mounted.spec.Draft
	}
	refs, _ := r.scopedCatalogReferences(target, comp, draftScope, mounted.spec.ProjectMentions)
	catalog := r.composerCatalog(target.ID)
	var chosen composer.Reference
	var found bool
	switch kind {
	case "team":
		for _, ref := range catalog.groupTeams {
			if ref.Kind == composer.TeamReference && ref.ID == id {
				chosen, found = ref, true
				break
			}
		}
	case "role", "agent":
		for _, ref := range refs {
			if ref.Kind == composer.Agent && ref.ID == id {
				chosen, found = ref, true
				break
			}
			if ref.Kind == composer.Page && ref.ID == "agents" {
				for _, child := range ref.Children {
					if child.Kind == composer.Agent && child.ID == id {
						chosen, found = child, true
						break
					}
				}
			}
			if found {
				break
			}
		}
	}
	if kind == "entity" {
		if id == "studio_template:" {
			if !comp.RemoveReferencesByPrefix("studio_template:") {
				return false
			}
			r.wake()
			return true
		}
		// A module's entity, by its "type:id", from the pages it offers.
		for _, ref := range refs {
			if ref.Kind == composer.Page && strings.HasPrefix(ref.Source, "entity:") {
				for _, child := range ref.Children {
					if child.Kind == composer.Entity && child.ID == id {
						chosen, found = child, true
						break
					}
				}
			}
			if found {
				break
			}
		}
		if !found || !comp.InsertReference(chosen) {
			return false
		}
		r.wake()
		return true
	}
	session, _ := r.session(target.ID)
	if !found || !comp.InsertMention(chosen, r.groupMemberMentions(session, draftScope)) {
		return false
	}
	r.wake()
	return true
}
