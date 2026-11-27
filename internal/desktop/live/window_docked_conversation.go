package live

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type windowDockedConversation struct {
	runtime         *Runtime
	spec            view.ConversationSpec
	resource        *protocol.ConnectionResource
	session, viewed protocol.SessionID
	readOnlyHistory bool
	draft           *viewmodel.Conversation
	draftID         string
	tools           *dockedToolObserver
	closed          bool
}

func (h *windowViewHost) mountConversation(spec view.ConversationSpec) view.Conversation {
	r := h.runtime
	fixed := spec.Session != (protocol.SessionID{})
	if !h.open() || r.App.DemoOn() || (fixed && (spec.Config != nil || spec.Draft != nil)) ||
		(!fixed && (spec.ReadOnly || spec.Match == nil || (spec.Config == nil && spec.Draft == nil))) {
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
	mounted := &windowDockedConversation{runtime: r, spec: spec, resource: resource, session: spec.Session, readOnlyHistory: fixed && spec.ReadOnly}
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
					mounted.observeTools(available && !mounted.readOnlyHistory)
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

func (mounted *windowDockedConversation) available() bool {
	r := mounted.runtime
	return !mounted.closed && r.ctx.Err() == nil && !r.App.DemoOn() && mounted.resourceAvailable()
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
	if mounted.spec.Session != (protocol.SessionID{}) {
		return session.ID == mounted.spec.Session && !session.Archived && (mounted.spec.Match == nil || mounted.spec.Match(session))
	}
	return mounted.matchableHistory(session) && mounted.spec.Match(session)
}

func (mounted *windowDockedConversation) matchableHistory(session protocol.Session) bool {
	return !session.Archived && session.Delegation == nil &&
		(mounted.resource == nil || pluginNativeResourceEqual(mounted.resource, session.Config.Resource))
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

func (mounted *windowDockedConversation) sessions() []protocol.Session {
	all := mounted.runtime.visibleSessions()
	var matching []protocol.Session
	for i := len(all) - 1; i >= 0; i-- {
		if mounted.match(all[i]) || mounted.matchesReadOnlyHistory(all[i]) {
			matching = append(matching, all[i])
		}
	}
	return matching
}

func (mounted *windowDockedConversation) selectTarget() {
	if mounted.readOnlyHistory {
		// An explicitly opened record never silently becomes writable or gives
		// way to a different session when it leaves the history scope.
		if !mounted.listedReadOnlyHistory(mounted.session) {
			mounted.newDraft(nil)
		}
		return
	}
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
			mounted.showSession(all[i].ID, false)
			return
		}
	}
	mounted.newDraft(nil)
}

func (mounted *windowDockedConversation) target() *viewmodel.Conversation {
	if !mounted.available() {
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
	if mounted.readOnlyHistory {
		return nil
	}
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
	if mounted.closed || mounted.readOnlyHistory && (!mounted.available() || !mounted.listedReadOnlyHistory(mounted.session)) {
		return protocol.SessionID{}
	}
	return mounted.session
}

func (mounted *windowDockedConversation) focusSession(id protocol.SessionID) bool {
	r := mounted.runtime
	if id == (protocol.SessionID{}) || mounted.spec.Session != (protocol.SessionID{}) || !mounted.available() || r.sessionHidden(id) {
		return false
	}
	if session, ok := r.sessionWithID(id); ok && mounted.match(session) {
		mounted.showSession(id, false)
		return true
	}
	if mounted.listedReadOnlyHistory(id) {
		mounted.showSession(id, true)
		return true
	}
	return false
}

func (mounted *windowDockedConversation) showSession(id protocol.SessionID, readOnlyHistory bool) {
	if id == mounted.session && readOnlyHistory == mounted.readOnlyHistory {
		return
	}
	if !mounted.keepDraft() {
		mounted.releaseDraft()
	}
	mounted.session, mounted.viewed = id, protocol.SessionID{}
	mounted.readOnlyHistory = readOnlyHistory
	mounted.runtime.wake()
}

func (mounted *windowDockedConversation) header(c *ui.Context, heading string) {
	if !mounted.available() {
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
		dockedSessionControls(c, &state.dockedSessionHistory, blocked(), selected == (protocol.SessionID{}), selected, mounted.sessions, func(session *protocol.Session) {
			if state.retired || mounted.closed || blocked() || mounted.target() != target || mounted.session != selected || mounted.readOnlyHistory != readOnly {
				return
			}
			if session == nil {
				if readOnly {
					mounted.newDraft(nil)
				} else if selected != (protocol.SessionID{}) {
					mounted.newDraft(r.App.Composer(target.ID))
				}
				return
			}
			mounted.focusSession(session.ID)
		})
	})
}

func (mounted *windowDockedConversation) render(c *ui.Context) {
	if !mounted.available() {
		return
	}
	if mounted.spec.ReadOnly {
		if mounted.listedReadOnlyHistory(mounted.session) {
			mounted.renderReadOnlyHistory(c)
		}
		return // A removed transcript releases its own observation on unmount.
	}
	target := mounted.target()
	if mounted.readOnlyHistory {
		mounted.renderReadOnlyHistory(c)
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
		var draftScope *view.ConversationDraft
		if target == mounted.draft {
			draftScope = mounted.spec.Draft
		}
		context, actions := r.scopedConversation(c, target, comp, draftScope, mounted.spec.ProjectMentions)
		context.LocationLocked, context.Docked = true, true
		context.HideModeControls = mounted.spec.HideModeControls
		if live, valid := actions.(*conversationActions); valid {
			if mounted.spec.Draft != nil {
				live.fixedRole = mounted.spec.Draft.Role
			}
			if mounted.spec.CanSend != nil || mounted.spec.Session == (protocol.SessionID{}) {
				session := mounted.session
				live.canSend = func() bool {
					return !mounted.closed && !mounted.readOnlyHistory && mounted.session == session && (session != (protocol.SessionID{}) || mounted.draft == target) &&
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
		// The mount owns execution scope; compact settings must not offer it as
		// another project picker alongside the caller's workspace navigation.
		context.HideExecutionLocation = true
		context.WorkspaceProject = mounted.workspaceProjectPicker(target)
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
			welcome := conversation.WelcomeFor
			if context.DiscussionOnly {
				welcome = conversation.WelcomeNearInputFor
			}
			welcome(c, r.App.Messages, func() {
				composer.View(c, comp, context, actions)
			}, fillPrompt, identity.Name, identity.Avatar)
			return
		}
		if context.DiscussionOnly {
			r.drawGroupConversation(c, target, comp, context, actions)
			return
		}
		r.drawDockedConversation(c, target, comp, context, actions, false)
	})
}

// History shares the observed transcript feed, not its writable presentation,
// optimistic composer rows, editor state or plugin action cards.
func (mounted *windowDockedConversation) renderReadOnlyHistory(c *ui.Context) {
	r, id := mounted.runtime, mounted.session
	c = c.Key("native-read-only-history").Key(id.String())
	body := ui.Column(c).Fill().MinWidth(0).MinHeight(0)
	type transcript struct {
		viewmodel.Conversation
		messages *conversation.State
		ctx      context.Context
		cancel   context.CancelFunc
	}
	history := ui.Local(body, "transcript", func() transcript {
		ctx, cancel := context.WithCancel(r.ctx)
		return transcript{Conversation: viewmodel.Conversation{ID: id.String(), Node: r.controller.Target().String(),
			Session: conversation.Session{Loading: true, ReadOnly: true}}, messages: conversation.New(), ctx: ctx, cancel: cancel}
	})
	cv := &history.Conversation
	body.OnUnmount(func() {
		history.cancel()
		delete(r.conversationPresentations, cv)
	}).Children(func() {
		r.projectDockedHistory(history.ctx, c, id, cv, history.messages)
		actions := dockedHistoryActions{
			live: &conversationActions{r: r, c: c, cv: cv},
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
func (dockedHistoryActions) OpenChild(string)        {}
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
	if draft == nil || selectProject == nil || draft.Role == (protocol.RoleID{}) && draft.Team == (protocol.TeamID{}) {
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
	if mounted.draft == target && draft.Team == (protocol.TeamID{}) && draft.Role == (protocol.RoleID{}) {
		return
	}
	switch {
	case draft.Role != (protocol.RoleID{}):
		ctx.FixedRecipient = composer.FixedRecipient{Role: draft.Role.String()}
	case draft.Team != (protocol.TeamID{}):
		ctx.FixedRecipient = composer.FixedRecipient{Team: draft.Team.String()}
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
	mounted.readOnlyHistory = false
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
		case draft.Association.IsGroupChat():
			comp.Team, comp.Mode, comp.Permission = "", composer.Code, composer.AskFirst
		case draft.Team != (protocol.TeamID{}):
			comp.Team = draft.Team.String()
			for _, team := range r.snapshot().Teams {
				if team.ID == draft.Team && team.Model != nil {
					choice := memberChoice(comp, protocol.RoleProfile{Model: team.Model}, protocol.DefaultRoleSnapshot(), r.models())
					comp.Model, comp.Effort, comp.Features = choice.Model, choice.Effort, choice.Features
					break
				}
			}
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
