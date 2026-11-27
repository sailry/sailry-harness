package live

import (
	"fmt"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type windowDockedConversation struct {
	runtime         *Runtime
	spec            view.ConversationSpec
	resource        *protocol.ConnectionResource
	project         *protocol.ProjectID
	session, viewed protocol.SessionID
	draft           *viewmodel.Conversation
	draftID         string
	history         dockedSessionHistory
	tools           *dockedToolObserver
	results         map[string][]mountedResult
	resultSession   protocol.SessionID
	closed          bool
	pickCancel      func()
}

func (h *windowViewHost) mountConversation(spec view.ConversationSpec) view.Conversation {
	r := h.runtime
	if !h.open() || r.App.DemoOn() || spec.Association == nil && (spec.Match == nil || spec.Config == nil) ||
		spec.AssociationAtSend != nil && (spec.Association == nil || spec.Match == nil) {
		return view.Conversation{}
	}
	if spec.Association != nil {
		association := *spec.Association
		spec.Association = &association
	}
	var resource *protocol.ConnectionResource
	if spec.Config != nil {
		resource = spec.Config(protocol.DefaultSessionConfig()).Resource
	}
	if resource != nil && !connectionResourceExists(r.snapshot(), resource) {
		return view.Conversation{}
	}
	mounted := &windowDockedConversation{runtime: r, spec: spec, resource: resource}
	if spec.Project != "" {
		id, err := protocol.ParseProjectID(spec.Project)
		if err != nil {
			return view.Conversation{}
		}
		mounted.project = &id
		if !mounted.resourceAvailable() {
			return view.Conversation{}
		}
	}
	if spec.Profile != nil {
		profile := *spec.Profile
		mounted.spec.Profile = &profile
	}
	if spec.Tools != nil && (spec.Tools.Publish != nil || spec.Tools.Present != nil) {
		observer := *spec.Tools
		publish := observer.Publish
		observer.Publish = func(history view.ConversationToolHistory) {
			if observer.Present != nil {
				mounted.projectResults(history, observer.Present)
				r.wake()
			}
			if publish != nil {
				publish(history)
			}
		}
		mounted.tools = newDockedToolObserver(r.ctx, observer)
	}
	return view.Conversation{
		PickAttachments: func(mode view.AttachmentPickMode, done func(view.AttachmentSelection, error)) bool {
			return mounted.pickAttachments(h, mode, done)
		},
		ReplaceProductAttachments: mounted.replaceProductAttachments,
		ReadyAttachments:          mounted.readyAttachments,
		FillPrompt:                mounted.fillPrompt,
		RenderComposer:            func(c *ui.Context) { mounted.renderSurface(c, true) },
		Render:                    mounted.render, Header: mounted.header,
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
}

func (mounted *windowDockedConversation) resourceAvailable() bool {
	snapshot := mounted.runtime.snapshot()
	if mounted.project != nil && !slices.ContainsFunc(snapshot.Projects, func(p protocol.Project) bool { return p.ID == *mounted.project }) {
		return false
	}
	return mounted.resource == nil || connectionResourceExists(snapshot, mounted.resource)
}

func (mounted *windowDockedConversation) match(session protocol.Session) bool {
	return !session.Archived && session.Delegation == nil &&
		(mounted.project == nil || session.Project != nil && *session.Project == *mounted.project) &&
		(mounted.resource == nil || pluginNativeResourceEqual(mounted.resource, session.Config.Resource)) &&
		mounted.matchAssociation(session.Association) &&
		(mounted.spec.Match == nil || mounted.spec.Match(session))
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
	return *association == *key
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
	if mounted.draft != nil {
		return
	}
	r := mounted.runtime
	if session, ok := r.sessionWithID(mounted.session); ok && !r.sessionHidden(session.ID) && mounted.match(session) {
		return
	}
	all := r.visibleSessions()
	for i := len(all) - 1; i >= 0; i-- {
		if mounted.match(all[i]) {
			mounted.session = all[i].ID
			return
		}
	}
	mounted.newDraft(nil)
}

func (mounted *windowDockedConversation) target() *viewmodel.Conversation {
	if mounted.closed || mounted.runtime.ctx.Err() != nil || mounted.runtime.App.DemoOn() || !mounted.resourceAvailable() {
		return nil
	}
	mounted.selectTarget()
	if mounted.draft != nil {
		return mounted.draft
	}
	r := mounted.runtime
	if target := r.App.Data.Find(mounted.session.String()); target != nil && target.Node == r.controller.Target().String() {
		return target
	}
	return nil
}

func (mounted *windowDockedConversation) header(c *ui.Context, heading string) {
	if mounted.closed || mounted.runtime.App.DemoOn() || mounted.runtime.ctx.Err() != nil || !mounted.resourceAvailable() {
		return
	}
	target := mounted.target()
	ui.Text(c, heading).FontSize(14).SingleLine().Grow(1).Shrink(1).MinWidth(0)
	r := mounted.runtime
	blocked := !r.controller.Connected() || target == nil || target.Running() || r.draftSubmitted(target)
	dockedSessionControls(c, &mounted.history, blocked, mounted.draft != nil, mounted.session, mounted.sessions, func(session *protocol.Session) {
		if target == nil || mounted.target() != target || !r.controller.Connected() || target.Running() || r.draftSubmitted(target) {
			return
		}
		if session == nil {
			mounted.newDraft(r.App.Composer(target.ID))
			return
		}
		current, ok := r.sessionWithID(session.ID)
		if !ok || r.sessionHidden(current.ID) || !mounted.match(current) {
			return
		}
		mounted.releaseDraft()
		mounted.session = session.ID
		mounted.viewed = protocol.SessionID{}
	})
}

func (mounted *windowDockedConversation) render(c *ui.Context) {
	mounted.renderSurface(c, false)
}

func (mounted *windowDockedConversation) renderSurface(c *ui.Context, composerOnly bool) {
	target := mounted.target()
	if target == nil {
		return
	}
	r := mounted.runtime
	comp := r.App.Composer(target.ID)
	if mounted.session != (protocol.SessionID{}) && mounted.viewed != mounted.session {
		mounted.viewed = mounted.session
		r.read(target, true)
	}
	if mounted.draft != nil && comp.Model == "" {
		revision := r.composerBaseRevision
		r.defaultComposer(comp)
		if r.composerBaseRevision != revision {
			mounted.scopeDraft(comp)
		}
	}
	c = c.Key(target.ID)
	panel := ui.Column(c).FillWidth().MinWidth(0)
	if !composerOnly {
		panel.Fill().MinHeight(0)
	}
	panel.Children(func() {
		if mounted.draft == target && mounted.project != nil {
			comp.Project = mounted.project.String()
		}
		models := mounted.profileModels(target.ID)
		if mounted.spec.Profile != nil && len(models) > 0 && !slices.ContainsFunc(models, func(m composer.Model) bool { return m.ID == comp.Model }) {
			comp.Model, comp.Features, comp.Effort = models[0].ID, nil, 0
		}
		context, actions := r.conversation(c, target, comp)
		if profile := mounted.spec.Profile; profile != nil {
			context.SingleModel, context.HideDevelopment = true, profile.HideDevelopment
			context.Models, context.Teams, context.Commands = models, nil, nil
			comp.Team, comp.MemberModels = "", nil
			if len(models) == 0 {
				context.ProfileModels = r.emptyProfileModelStatus(target.ID)
				context.SendBlocked = true
			}
		}
		context.LocationLocked, context.Docked = true, true
		context.TopSlot, context.ToolbarSlot = mounted.spec.ComposerTop, mounted.spec.ComposerToolbar
		context.ToolbarCompactSlot = mounted.spec.ComposerToolbarCompact
		if mounted.spec.SendBlocked != nil && mounted.spec.SendBlocked() {
			context.SendBlocked = true
		}
		if draft, valid := actions.(*conversationActions); valid && mounted.draft == target {
			draft.association = mounted.spec.Association
			draft.mountedDraft = mounted
			context.SendBlocked = context.SendBlocked || mounted.project != nil && r.draftWorktree(comp, mounted.project) == nil
			draft.created = func(session protocol.Session) {
				if !mounted.closed && mounted.draft == target && mounted.match(session) {
					mounted.releaseDraft()
					mounted.session = session.ID
				}
			}
		}
		if composerOnly {
			context.MaxWidth = max(mounted.spec.ComposerMaxWidth, 0)
			context.EditorMinHeight = max(mounted.spec.ComposerEditorMinHeight, 0)
			context.AboveSlot = mounted.spec.ComposerAbove
			composer.View(c, comp, context, actions)
		} else if mounted.resultSession != (protocol.SessionID{}) && mounted.resultSession.String() == target.ID && len(mounted.results) != 0 {
			local := *target
			local.Session.RenderTurnResult = mounted.renderResults
			r.drawDockedConversation(c, &local, comp, context, actions, true)
		} else {
			r.drawDockedConversation(c, target, comp, context, actions, true)
		}
	})
}

func (mounted *windowDockedConversation) newDraft(previous *composer.State) {
	r := mounted.runtime
	mounted.releaseDraft()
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
	if mounted.project != nil {
		comp.Project = mounted.project.String()
	}
	mounted.scopeDraft(comp)
	r.composerInitialized[id] = true
	r.pluginViews.drafts[id] = target
	mounted.session, mounted.viewed = protocol.SessionID{}, protocol.SessionID{}
	mounted.draft, mounted.draftID = target, id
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
	if mounted.resource != nil {
		base.Resource = mounted.resource
	}
	base.Permission = protocol.PermissionAsk
	comp.Permission = composer.AskFirst
	r.setComposerBase(comp, base)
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
		delete(r.pluginViews.drafts, id)
		r.releaseDraftComposer(id)
	}
}

func (mounted *windowDockedConversation) close() {
	if mounted.pickCancel != nil {
		mounted.pickCancel()
	}
	mounted.closed = true
	mounted.results = nil
	if mounted.tools != nil {
		mounted.tools.close()
	}
	mounted.releaseDraft()
}

func (mounted *windowDockedConversation) fillPrompt(text string) bool {
	target := mounted.target()
	r := mounted.runtime
	if target == nil || r.draftSubmitted(target) || mounted.draft == nil && !r.controller.Connected() {
		return false
	}
	if !r.App.Composer(target.ID).FillPrompt(text) {
		return false
	}
	r.wake()
	return true
}
