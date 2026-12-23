package live

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// bindReplyBlocks captures the presenting runtime and session, not the
// window's currently selected conversation. History uses the read-only
// registration; a dock can override this with its own stricter sender.
func (r *Runtime) bindReplyBlocks(cv *viewmodel.Conversation, id protocol.SessionID) {
	cv.Session.MarkdownBlocks = r.replyBlocks(cv, id, nil)
}

func (r *Runtime) replyBlocks(cv *viewmodel.Conversation, id protocol.SessionID, mount *windowDockedConversation) map[string]func(*ui.Context, string, string) bool {
	blocks := r.App.ReplyBlocks()
	if len(blocks) == 0 || id == (protocol.SessionID{}) || cv.Session.ReadOnly {
		return nil
	}
	node := r.controller.Target()
	if node == (protocol.NodeID{}) || cv.Node != node.String() {
		return nil
	}
	h := &windowViewHost{runtime: r.localRuntime()}
	bound := make(map[string]func(*ui.Context, string, string) bool, len(blocks))
	for lang, render := range blocks {
		bound[lang] = func(c *ui.Context, session, code string) bool {
			if session != id.String() {
				return false
			}
			return render(c, code, func(text string, settled func(bool)) bool {
				if cv.Session.ReadOnly || cv.ID != session || cv.Node != node.String() || r.controller.Target() != node {
					return false
				}
				req := viewapi.SendMessageRequest{Text: text, OnSettled: settled}
				if mount != nil {
					return mount.sendMessage(h, id, req)
				}
				return h.sendMessage(node, id, req)
			})
		}
	}
	return bound
}

func (r *Runtime) SetReadAloud(f func(string, string, string)) {
	r.readAloud = f
	for _, bound := range r.bindings {
		bound.SetReadAloud(f)
	}
	if f == nil {
		r.App.Hooks.ReadSelection = nil
		return
	}
	r.App.Hooks.ReadSelection = func(session, text string) { f(session, "selection/"+session, text) }
}
func (r *Runtime) SetReaderActive(f func(string) bool) {
	r.App.Messages.ReaderActive = f
	r.App.Hooks.ReaderActive = f
}
func (r *Runtime) SetExport(f func(string, string, conversation.ExportFormat)) {
	r.exportConversation = f
	if f != nil && r.parent == nil {
		r.exportConversation = func(session, turn string, format conversation.ExportFormat) {
			r.count(protocol.FeatureUseSessionExport)
			f(session, turn, format)
		}
	}
	for _, bound := range r.bindings {
		bound.exportConversation = r.exportConversation
	}
}

func modelKey(provider protocol.ProviderID, model string) string {
	return provider.String() + "/" + model
}

func (r *Runtime) preconnectModel(key string) {
	provider, model, ok := r.composerModel(key)
	if !ok || !r.controller.Connected() || provider.Api == protocol.ConversationModelApiPlugin {
		return
	}
	hint := protocol.ModelPreconnect{Provider: provider.ID, Model: model.ID}
	r.async(func() {
		ctx, cancel := context.WithTimeout(r.ctx, 3*time.Second)
		defer cancel()
		_, _ = r.controller.Do(ctx, protocol.Command{Kind: "preconnect_model", Data: hint})
	})
}

func effortName(e protocol.Effort) string {
	if e.Kind == "budget" {
		if v, ok := detail[int32](e.Data); ok {
			return strconv.FormatInt(int64(v), 10)
		}
	}
	return e.Kind
}
func parseEffort(s string) protocol.Effort {
	if n, err := strconv.ParseInt(s, 10, 32); err == nil {
		return protocol.Effort{Kind: "budget", Data: int32(n)}
	}
	if s == "" {
		s = "default"
	}
	return protocol.Effort{Kind: s}
}

func (r *Runtime) session(id string) (protocol.Session, bool) {
	pending, admitted := r.admittedSessions[id]
	sessionID, err := protocol.ParseSessionID(id)
	if err != nil {
		return pending, admitted
	}
	if s, ok := r.snapshotSession(sessionID); ok && (!admitted || pending.Revision <= s.Revision) {
		return s, true
	}
	return pending, admitted
}

func (r *Runtime) conversation(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State) (*composer.Context, shell.ConversationActions) {
	return r.scopedConversation(c, cv, comp, nil, nil)
}

func (r *Runtime) scopedConversation(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State, draft *viewapi.ConversationDraft, mount *windowDockedConversation) (*composer.Context, shell.ConversationActions) {
	var fixedRole protocol.RoleID
	var projectMentions, hideModeControls, hideModelControls bool
	if mount != nil {
		projectMentions, hideModeControls, hideModelControls = mount.spec.ProjectMentions, mount.spec.HideModeControls, mount.spec.HideModelControls
		if mount.spec.Draft != nil {
			fixedRole = mount.spec.Draft.Role
		}
	}
	if root := r.localRuntime(); unsentDraft(cv) && root.draftsShown != nil {
		root.draftsShown[cv.ID] = true
		root.trackSession(cv.ID, cv)
	}
	if owner := r.conversationRuntime(cv, comp); owner == nil {
		cv.Session.Connection = conversation.Offline
		// An unadmitted draft can choose another execution host while offline.
		return &composer.Context{Readonly: !unsentDraft(cv), SendBlocked: true, LocationLocked: r.draftSubmitted(cv), Interactions: cv.Waiting, Queue: cv.Queue, Projects: r.composerProjects(), Hosts: r.composerHosts(c)},
			&conversationActions{r: r, c: c, cv: cv, comp: comp}
	} else if owner != r {
		return owner.scopedConversation(c, cv, comp, draft, mount)
	}
	if unsentDraft(cv) {
		// Drafts have no conversation observation to clear an old Host's
		// offline state after the user changes their execution location.
		cv.Session.Connection = conversation.Connected
	}
	snapshot := r.snapshot()
	unsynced := false
	hadTurns := len(cv.Turns) > 0
	id, idErr := protocol.ParseSessionID(cv.ID)
	if idErr == nil {
		r.conversationSeen[id] = true
		r.trackSession(cv.ID, cv)
		if _, ok := r.conversationWatches[id]; !ok {
			r.startConversationFeed(id, c.Locale())
		}
		if feed := r.conversationFeeds[id]; feed != nil {
			feed.setLanguage(c.Locale())
			if r.conversationCopies == nil {
				r.takeConversationFeed(id, feed)
			}
		}
		if state, ok := r.conversationState(id); ok {
			unsynced = !state.Connected
			r.projectWatchedConversation(c, cv, id, state)
			r.App.Messages.SyncSearch(cv.ID, state.Snapshot.Page.Revision)
			r.settleTurnRetry(cv.ID, comp, snapshot.Turns, state.Snapshot.Page)
		}
	} else {
		r.projectOutgoing(cv, protocol.ConversationPage{})
	}
	cv.Session.ResolveImage = r.resolveConversationImage
	cv.Session.ResolveVideo = r.resolveConversationVideo
	cv.Session.ResolveViewerImage = r.resolveConversationViewerImage
	cv.Session.OpenTurnLink = r.openTurnChatLink
	cv.Session.Embed = func(_, turn, dest, label string, image bool) (conversation.Embed, bool) {
		return r.chatEmbed(cv, turn, dest, label, image)
	}
	if hadTurns != (len(cv.Turns) > 0) {
		// The header above the transcript uses the presence of its rows.
		r.requestUpdate(c)
	}
	r.projectControls(c, cv, comp)
	r.bindReplyBlocks(cv, id)
	if cv.Session.Diagnostic != nil {
		cv.Session.Diagnostic.Title = i18n.T(c, cv.Session.Diagnostic.Title)
	}
	if !r.composerInitialized[cv.ID] {
		if s, ok := r.session(cv.ID); ok {
			r.applyComposer(comp, s.Config)
			r.composerRevisions[cv.ID] = s.Revision
		} else {
			r.initializeDraftComposer(comp)
		}
		r.composerInitialized[cv.ID] = true
	}
	if comp.Model == "" {
		r.defaultComposer(comp)
	} else if unsentDraft(cv) && draft == nil && fixedRole == (protocol.RoleID{}) &&
		((comp.Team == "" && comp.Role == "") || comp.Team == defaultTeamID) {
		if _, _, ok := r.composerModel(comp.Model); !ok {
			r.defaultComposerModel(comp)
		}
	}
	session, hasSession := r.session(cv.ID)
	clampMode := hideModeControls || (hasSession && isDiscussionOnlySession(session))
	// A mount owns its send policy, not the shared session editor. Merely
	// rendering another view must not change or auto-save its permissions.
	clampEditor := clampMode && (mount == nil || !hasSession)
	if clampEditor {
		comp.Mode, comp.Permission = composer.Code, mount.discussionPermission()
	}
	if hasSession && session.Revision != r.composerRevisions[cv.ID] && !r.composerSaving[cv.ID] {
		if key := r.effectiveComposerKey(comp, session, hasSession, clampEditor); key == r.composerObserved[cv.ID] {
			r.applyComposer(comp, session.Config)
			if clampEditor {
				comp.Mode, comp.Permission = composer.Code, mount.discussionPermission()
			}
			r.composerObserved[cv.ID] = r.effectiveComposerKey(comp, session, hasSession, clampEditor)
			delete(r.composerObservedConfig, cv.ID)
		}
		r.composerRevisions[cv.ID] = session.Revision
	}
	ctx := &composer.Context{Models: r.models(), Interactions: cv.Waiting, Queue: cv.Queue, Readonly: !r.controller.Connected(), Repository: composer.Repository{Kind: composer.Directory}, Activity: composer.Activity{Connected: r.controller.Connected(), Unsynced: unsynced}}
	if !r.controller.Connected() {
		cv.Session.Connection = conversation.Offline
		if r.controller.Err() == nil || faultCode(r.controller.Err()) == protocol.ErrorCodeUnavailable || faultCode(r.controller.Err()) == protocol.ErrorCodeBusy {
			cv.Session.Connection = conversation.Reconnecting
		}
		cv.Offline = true
		markOfflineConversation(cv)
		// The Node can disconnect before the conversation observation changes.
		if idErr == nil {
			saved := r.conversationPresentations[cv]
			saved.offline = true
			r.saveConversationPresentation(cv, saved)
		}
	}
	// A custom welcome page may remount the empty editor at a different
	// position when the first transcript arrives. Only its transient text
	// field is pending. Model, team and reference actions stay available.
	ctx.AwaitingWelcome = cv.Session.Loading && idErr == nil && r.App != nil && r.App.WelcomeRenderer != nil &&
		r.App.Page == shell.ConversationPage && draft == nil && len(cv.Turns) == 0 &&
		r.conversationFeeds[id] != nil && r.conversationCache[id].generation == 0 &&
		comp.Draft == "" && len(comp.Attachments) == 0 && len(comp.References) == 0
	r.projectComposerModels(c, cv, comp, ctx)
	if unsentDraft(cv) {
		ctx.Readonly = false
		ctx.SendBlocked = !r.controller.Connected()
		ctx.LocationLocked = r.draftSubmitted(cv)
	}
	ctx.Hosts = r.composerHosts(c)
	ctx.Projects = r.composerProjects()
	dockedDraft := r.localRuntime().pluginViews != nil && r.localRuntime().pluginViews.drafts[cv.ID] != nil
	if !dockedDraft && draft == nil && unsentDraft(cv) && !ctx.LocationLocked && len(comp.Attachments) == 0 && len(ctx.Projects) > 0 {
		hasSelected := false
		for _, pr := range ctx.Projects {
			if pr.ID == comp.Project && (comp.Host == "" || pr.Host == comp.Host) {
				hasSelected = true
				break
			}
		}
		if !hasSelected {
			var chosen composer.Project
			found := false
			if recent := r.mostRecentProject(); recent != nil && (comp.Host == "" || recent.Host == comp.Host) {
				for _, pr := range ctx.Projects {
					if pr.ID == recent.ID && pr.Host == recent.Host {
						chosen, found = pr, true
						break
					}
				}
			}
			if !found {
				for _, pr := range ctx.Projects {
					if comp.Host == "" || pr.Host == comp.Host {
						chosen, found = pr, true
						break
					}
				}
			}
			if found {
				comp.Host, comp.Project = chosen.Host, chosen.ID
				if len(chosen.Worktrees) > 0 {
					comp.Worktree = chosen.Worktrees[0].Branch
				} else {
					comp.Worktree = ""
				}
			}
		}
	}
	if s, ok := r.session(cv.ID); ok {
		ctx.LocationLocked = true
		comp.Project = ""
		if s.Project != nil {
			comp.Project = s.Project.String()
		}
		ctx.Readonly = ctx.Readonly || delegated(s)
		for _, w := range snapshot.Worktrees {
			if w.ID == s.Worktree {
				comp.Worktree = w.Path
				ctx.OutputDestination = r.outputDestinationControl(s, w)
			}
		}
	}
	if len(cv.Turns) > 0 {
		last := cv.Turns[len(cv.Turns)-1]
		if len(last.Images) == 0 && len(last.Files) == 0 {
			ctx.Last = last.User
		}
		for i := len(cv.Turns) - 1; i >= 0; i-- {
			if cv.Turns[i].Reply.Status.Active() {
				for _, b := range cv.Turns[i].Reply.Blocks {
					if b.Kind == conversation.ProgressBlock {
						ctx.Activity.Progress = b.Steps
					}
				}
				break
			}
		}
	}
	ctx.References, ctx.Commands = r.scopedCatalogReferences(cv, comp, draft, projectMentions)
	catalog := r.composerCatalog(cv.ID)
	ctx.GroupChatTeams = catalog.groupTeams
	ctx.DiscussionOnly = catalog.referencesKey.recipientGroup
	discussionSession := false
	sCur, existsCur := r.session(cv.ID)
	if existsCur && isDiscussionOnlySession(sCur) {
		discussionSession = true
	}
	projectTeamSession := !ctx.DiscussionOnly && !hideModeControls && !discussionSession &&
		(existsCur && sCur.Project != nil && sCur.Delegation == nil && sCur.Config.Resource == nil && sCur.Config.Assistant == nil &&
			sCur.Roles.Execution == protocol.ConversationExecutionTeam && sCur.Roles.SelectedRole == (protocol.RoleID{}) ||
			!existsCur && (comp.Project != "" || (draft != nil && draft.Project != (protocol.ProjectID{}))) && comp.Role == "" && fixedRole == (protocol.RoleID{}))
	ctx.ShowRosterAtRoot = projectTeamSession
	ctx.GroupMemberMentions = r.groupMemberMentions(session, draft) || projectTeamSession
	ctx.HideModeControls = hideModeControls || discussionSession
	ctx.HideModelPicker = hideModelControls
	comp.Running, comp.Thinking = cv.Running(), cv.Thinking()
	// Keep model controls durable without treating UI-only location edits as config.
	var teamState *teamComposer
	if r.teams != nil {
		teamState = r.teams.composers[cv.ID]
	}
	teamUnsettled := teamState != nil && (teamState.saving || teamState.pending != nil)
	s, hasSession := r.session(cv.ID)
	if fixedRole == (protocol.RoleID{}) && draft != nil {
		fixedRole = draft.Role
	}
	// Do not reseed a project team while the user's explicit switch to model
	// execution is waiting for the Node's revision.
	changingExecution := teamState != nil && teamState.selecting && s.Project != nil && !isFixedRosterSession(s)
	if hasSession && !changingExecution && comp.Team == "" && comp.Role == "" && s.Roles.Team != nil && s.Roles.Team.ID != (protocol.TeamID{}) {
		comp.Team = s.Roles.Team.ID.String()
	}
	if comp.Model == "" && !ctx.Readonly && fixedRole == (protocol.RoleID{}) && comp.Role == "" && comp.Team == "" && len(ctx.Models) > 0 {
		r.defaultComposerModel(comp)
	}
	selectedEffort := ""
	if chosen := comp.Chosen(ctx.Models); chosen.Reasoning {
		selectedEffort = comp.EffortName(nil, chosen)
	}
	effective := r.effectiveComposerMessage(comp, s, hasSession, fixedRole, ctx.DiscussionOnly || ctx.HideModeControls, composer.Message{
		Model: comp.Model, Mode: comp.Mode, Permission: comp.Permission, Features: comp.Features, Effort: selectedEffort,
	})
	config, _, err := r.composerConfig(comp, effective)
	// A new turn needs a configured model and no creation under way; the
	// running reply's guidance uses that turn's.
	ctx.SendBlocked = ctx.SendBlocked || !comp.Running && (err != nil || r.conversationCreating[cv.ID] || r.composerOutgoing[cv.ID] != nil)
	if r.localRuntime().App.Settings.HasSection(settings.Providers) {
		ctx.SelectModel = func() { r.openNodeSettings(settings.Providers) }
	}
	ctx.ModelPickerHooks = r.localRuntime().App.ModelPickerHooks
	ctx.PreconnectModel = r.preconnectModel
	if !ctx.SingleModel && !ctx.Readonly && !comp.Running && ctx.Notice == nil && r.controller.Connected() && r.modelProjection.ready {
		if len(ctx.Models) == 0 {
			if ctx.HideModelPicker || ctx.SelectModel == nil {
				notice := ctx.EmptyModelHint(c)
				ctx.Notice = &notice
			}
		} else if err != nil {
			ctx.Notice = &composer.TrayNotice{
				Text:        i18n.T(c, "composer_notice_select_model"),
				ActionLabel: i18n.T(c, "composer_select_model"),
				OnAction:    func() { comp.OpenModelList() },
				Warning:     true, ModelHint: true,
			}
		}
	}
	if mount != nil && hasSession && clampMode {
		config.Mode, config.Permission = s.Config.Mode, s.Config.Permission
	}
	if err == nil && !ctx.Readonly && !teamUnsettled && (mount == nil || !mount.spec.ReadOnly && !mount.readOnlyHistory) {
		observedCfg, haveCfg := r.composerObservedConfig[cv.ID]
		observedKey := r.composerObserved[cv.ID]
		if !haveCfg || observedKey == "" || !sameSessionConfig(observedCfg, config) {
			encoded, _ := json.Marshal(config)
			key := string(encoded)
			if before, seen := r.composerObserved[cv.ID]; seen && before != key && !r.composerSaving[cv.ID] && r.composerOutgoing[cv.ID] == nil && !r.conversationCreating[cv.ID] {
				if hasSession {
					r.saveComposerConfig(s, config, nil)
				}
			}
			if !r.composerSaving[cv.ID] || r.composerObserved[cv.ID] == "" {
				r.composerObserved[cv.ID] = key
				if r.composerObservedConfig == nil {
					r.composerObservedConfig = map[string]protocol.SessionConfig{}
				}
				r.composerObservedConfig[cv.ID] = cloneSessionConfig(config)
			}
		}
	}
	r.projectWorkspaceComposer(cv, comp, ctx)
	r.projectComposerFiles(cv, comp, ctx)
	comp.AddReferenceChildren(r.sessionReferenceChildren(cv.ID))
	r.projectConnectionReferences(cv, comp, ctx)
	r.projectEntityReferences(cv, comp, ctx)
	r.projectCommands(cv.ID, comp, &ctx.Activity)
	r.projectTeamComposer(cv, comp, ctx, c.Locale())
	if !ctx.SingleModel && !ctx.Readonly && !comp.Running && len(ctx.Models) > 0 {
		if blocked, notice := r.composerRecipientModelIssue(c, cv, comp, ctx); blocked {
			ctx.SendBlocked = true
			if notice != nil && (ctx.Notice == nil || ctx.Notice.Text == i18n.T(c, "composer_notice_select_model")) {
				ctx.Notice = notice
			}
		}
	}
	r.projectChildComposer(cv, comp, ctx, c.Locale())
	r.projectInteractionStates(cv, ctx, c.Locale())
	r.projectPluginComposer(c, cv, comp, ctx)
	meterConfig := config
	if meterEffective := r.effectiveComposerMessage(comp, s, hasSession, fixedRole, ctx.DiscussionOnly || ctx.HideModeControls, composer.Message{
		Model: comp.Model, Mode: comp.Mode, Permission: comp.Permission, Features: comp.Features, Effort: selectedEffort,
	}); meterEffective.Model != "" {
		if resolved, _, cfgErr := r.composerConfig(comp, meterEffective); cfgErr == nil {
			meterConfig = resolved
		}
	}
	r.projectContextMeter(cv, comp, meterConfig)
	r.bindSkillReferences(cv, comp)
	actions := &conversationActions{r: r, c: c, cv: cv, comp: comp, hideModeControls: ctx.HideModeControls}
	if unsentDraft(cv) && !dockedDraft && draft == nil && r.localRuntime().requireDraftTarget {
		// A remembered execution team is not a conversation destination.
		// Recheck the host's projects on delivery in case the frame is stale.
		actions.canSend = func() bool {
			if comp.Project == "" || comp.Host != "" && comp.Host != r.controller.Target().String() {
				return false
			}
			id, err := protocol.ParseProjectID(comp.Project)
			return err == nil && id != (protocol.ProjectID{}) && slices.ContainsFunc(r.snapshot().Projects, func(p protocol.Project) bool { return p.ID == id })
		}
		ctx.SendBlocked = ctx.SendBlocked || !actions.sendAllowed()
	}
	r.projectComposerModes(c, cv, comp, ctx)
	r.projectComposerQueue(actions, ctx)
	if r.App != nil {
		ctx.EnterQueuesWhenRunning = r.App.Settings.MessageSendMode == 1
		if r.App.ComposerPlaceholder != nil {
			ctx.Placeholder = strings.TrimSpace(r.App.ComposerPlaceholder(c))
		}
	}
	ctx.Compact = actions.compact
	if s, ok := r.session(cv.ID); ok && !delegated(s) {
		ctx.NewSession = actions.newSession
	}
	ctx.Stale = func(reference composer.Reference) bool { return staleReference(ctx, reference) }
	r.bindComposerAttachments(actions)
	ctx.AboveSlot = nil
	r.localRuntime().App.BindComposerControls(ctx)
	return ctx, actions
}

// composerFamilies are the provider families the model picker groups by.
var composerFamilies = []composer.Family{{ID: "anthropic", Label: "provider_anthropic", Icon: icons.Brand("anthropic")}, {ID: "openai", Label: "provider_openai", Icon: icons.Brand("openai")}, {ID: "gemini", Label: "provider_gemini", Icon: icons.Brand("gemini")}, {ID: "other", Label: "provider_other", Icon: icons.Settings2}}

func modeChoice(mode protocol.WorkMode) composer.Mode {
	switch mode {
	case "plan":
		return composer.Plan
	case "flagship":
		return composer.Flagship
	}
	return composer.Code
}
func permissionChoice(p protocol.Permission) composer.Permission {
	switch p {
	case "smart":
		return composer.SmartAccess
	case "project":
		return composer.ProjectAccess
	case "full":
		return composer.FullAccess
	}
	return composer.AskFirst
}

func (r *Runtime) applyComposer(c *composer.State, config protocol.SessionConfig) {
	r.setComposerBase(c, config)
	c.Model = ""
	if config.Provider != (protocol.ProviderID{}) && config.Model != "" {
		c.Model = modelKey(config.Provider, config.Model)
	}
	c.Mode = modeChoice(config.Mode)
	c.Permission = permissionChoice(config.Permission)
	c.Features = map[string]string{}
	for k, v := range config.Features {
		c.Features[k] = v
	}
	for _, m := range r.models() {
		if m.ID == c.Model {
			if i := slices.Index(m.Efforts, effortName(config.Effort)); i >= 0 {
				c.Effort = float64(i)
			}
		}
	}
}

func (r *Runtime) setComposerBase(comp *composer.State, config protocol.SessionConfig) {
	r.composerBases[comp] = config
	r.composerBaseRevision++
}

func (r *Runtime) clearComposerBase(comp *composer.State) {
	if _, exists := r.composerBases[comp]; exists {
		delete(r.composerBases, comp)
		r.composerBaseRevision++
	}
}

func (r *Runtime) effectiveComposerMessage(comp *composer.State, session protocol.Session, exists bool, fixedRole protocol.RoleID, hideModeControls bool, m composer.Message) composer.Message {
	// In a role DM the visible member model is the speaker, not merely a
	// delegation override. Keep frame observation and turn submission using
	// the exact same resolved model so auto-save never races submit_turn.
	settings := m
	if hideModeControls || (exists && isDiscussionOnlySession(session)) {
		settings.Mode = composer.Code
		settings.Permission = composer.AskFirst
	}
	if fixedRole != (protocol.RoleID{}) {
		// Mounted Bot conversations bind their speaker directly to fixedRole;
		// always resolve the role's current configured model from the live
		// roster so editing the Bot's model or running /new never sticks to a
		// stale or deleted model from an earlier session.
		for _, role := range r.snapshot().Roles {
			if role.ID != fixedRole {
				continue
			}
			if role.Model == nil {
				settings.Model, settings.Features, settings.Effort = "", nil, ""
				return settings
			}
			member := roleModelChoice(comp, role.Model, r.models())
			settings.Model, settings.Features, settings.Effort = member.Model, member.Features, ""
			if member.Model != "" {
				choice := composer.New(member.Model)
				choice.Effort = member.Effort
				if selected := choice.Chosen(r.models()); selected.Reasoning {
					settings.Effort = choice.EffortName(nil, selected)
				}
			}
			return settings
		}
	}
	roleTarget := ""
	if fixedRole != (protocol.RoleID{}) {
		roleTarget = fixedRole.String()
	}
	if roleTarget == "" && comp.Role != "" && comp.Team == "" {
		roleTarget = comp.Role
	}
	if roleTarget == "" && exists && isDirectoryRoleSession(session) && len(session.Roles.Profiles) == 1 {
		roleTarget = session.Roles.Profiles[0].ID.String()
	}
	if roleTarget != "" {
		member := comp.MemberModels[roleTarget]
		if member == nil || member.Model == "" {
			for _, role := range r.snapshot().Roles {
				if role.ID.String() == roleTarget && role.Model != nil {
					member = roleModelChoice(comp, role.Model, r.models())
					break
				}
			}
		}
		if member != nil && member.Model != "" {
			choice := composer.New(member.Model)
			choice.Effort = member.Effort
			settings.Model, settings.Features, settings.Effort = member.Model, member.Features, ""
			if selected := choice.Chosen(r.models()); selected.Reasoning {
				settings.Effort = choice.EffortName(nil, selected)
			}
		}
	} else if comp.Team != "" && comp.Team != defaultTeamID {
		_, _, compModelValid := r.composerModel(comp.Model)
		if !exists || isFixedRosterSession(session) || !compModelValid {
			snapshot := r.snapshot()
			for _, tm := range snapshot.Teams {
				if tm.ID.String() == comp.Team {
					if leadModel := teamLeadRoleModel(tm, snapshot.Roles); leadModel != nil && (!exists || isFixedRosterSession(session) || r.validRoleModel(leadModel)) {
						member := roleModelChoice(comp, leadModel, r.models())
						if member.Model != "" {
							choice := composer.New(member.Model)
							choice.Effort = member.Effort
							settings.Model, settings.Features, settings.Effort = member.Model, member.Features, ""
							if selected := choice.Chosen(r.models()); selected.Reasoning {
								settings.Effort = choice.EffortName(nil, selected)
							}
						}
					}
					break
				}
			}
		}
	}
	if settings.Model == "" && exists && session.Config.Provider != (protocol.ProviderID{}) && session.Config.Model != "" {
		settings.Model = modelKey(session.Config.Provider, session.Config.Model)
	}
	return settings
}

func (r *Runtime) composerConfig(comp *composer.State, m composer.Message) (protocol.SessionConfig, uint64, error) {
	p, model, ok := r.composerModel(m.Model)
	if !ok {
		return protocol.SessionConfig{}, 0, &link.FaultError{Fault: protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "Select a configured model"}}
	}
	config := protocol.DefaultSessionConfig()
	if base, ok := r.composerBases[comp]; ok {
		config = base
	}
	config.Provider = p.ID
	config.Model = model.ID
	config.Credential = p.Credential
	config.Effort = parseEffort(m.Effort)
	config.Mode = []protocol.WorkMode{"code", "plan", "flagship"}[min(max(int(m.Mode), 0), 2)]
	config.Permission = []protocol.Permission{"ask", "smart", "project", "full"}[min(max(int(m.Permission), 0), 3)]
	if comp.Project != "" && config.Permission == protocol.PermissionAsk {
		config.Permission = protocol.PermissionProject
	} else if comp.Project == "" && config.Permission == protocol.PermissionProject {
		config.Permission = protocol.PermissionSmart
	}
	if m.Effort == "" || m.Effort == "composer_effort_unavailable" {
		config.Effort = model.DefaultEffort
	}
	config.Features = map[string]string{}
	if model.Capabilities != nil {
		for _, f := range model.Capabilities.Features {
			if value, ok := m.Features[f.ID]; ok && slices.ContainsFunc(f.Options, func(o protocol.ConversationFeaturesFeatureOption) bool { return o.ID == value }) {
				config.Features[f.ID] = value
			}
		}
	}
	return config, p.Revision, nil
}

func (r *Runtime) rememberConfig(config protocol.SessionConfig, team string) {
	source := r.controller.Target()
	r.localRuntime().Preferences.Data.Composer = &preferences.Composer{Mode: config.Mode, Permission: config.Permission, Team: team, Model: &preferences.Model{Source: source, Provider: config.Provider, Model: config.Model, Effort: config.Effort, Features: config.Features}}
}

func (r *Runtime) references(cv *viewmodel.Conversation, comp *composer.State, offered []composer.Model, models []composer.Reference, roster recipientScope, projectMentions bool) ([]composer.Reference, []composer.Reference) {
	snapshot := r.snapshot()
	var locations []composer.Reference
	if r.App.RemoteHostsEnabled() {
		locations = append(locations, composer.Reference{ID: "host", Kind: composer.Location, Label: "local_host_name", Key: true, Icon: icons.Monitor})
	}
	for _, project := range snapshot.Projects {
		if project.ID.String() == comp.Project {
			path := comp.Worktree
			if path == "" {
				for _, worktree := range snapshot.Worktrees {
					if worktree.Project != nil && *worktree.Project == project.ID && (path == "" || worktree.Main) {
						path = worktree.Path
					}
				}
			}
			locations = append(locations, composer.Reference{ID: "project", Kind: composer.Location, Label: project.Name, Icon: icons.Folder}, composer.Reference{ID: "worktree", Kind: composer.Location, Label: path, Icon: icons.Folder})
			break
		}
	}
	var refs []composer.Reference
	if len(locations) > 0 {
		refs = append(refs, composer.Reference{ID: "context", Kind: composer.Page, Label: "reference_context", Key: true, Group: "reference_group_context", Icon: icons.Folder, Children: locations})
	}
	if projectMentions {
		page := projectMentionPage(snapshot.Projects)
		if r.App.RemoteHostsEnabled() && r.parent == nil && r.resourceCatalog != nil {
			for _, source := range r.resourceCatalog.Sources {
				if source.Node == r.controller.Target() || restrictedResourceSource(source) {
					continue
				}
				for _, project := range source.Projects {
					page.Children = append(page.Children, composer.Reference{
						ID: source.Node.String() + "/" + project.ID.String(), Kind: composer.ProjectReference,
						Label: project.Name, Description: r.canonicalHostName(source.Node, nil), Icon: icons.Folder,
					})
				}
			}
		}
		if len(page.Children) > 0 {
			refs = append(refs, page)
		}
	}
	if page, ok := sessionReferencePage(r.filterRemovedSessions(snapshot.Sessions), cv.ID, comp.Project, false); ok {
		refs = append(refs, page)
	}
	var efforts []composer.Reference
	chosen := comp.Chosen(offered)
	for _, e := range chosen.Efforts {
		efforts = append(efforts, composer.Reference{ID: e, Kind: composer.EffortCommand, Label: e, Insert: e, Icon: icons.Bot})
	}
	var commands []composer.Reference
	if len(models) > 0 {
		commands = append(commands, composer.Reference{ID: "model", Kind: composer.Page, Label: "/model", Description: "composer_select_model", Key: true, Icon: icons.Bot, Children: models, Group: "composer_group_session"})
	}
	if len(efforts) > 0 {
		commands = append(commands, composer.Reference{ID: "reasoning", Kind: composer.Page, Label: "/reasoning", Description: "composer_effort", Key: true, Icon: icons.Bot, Children: efforts, Group: "composer_group_session"})
	}
	if s, ok := r.session(cv.ID); ok {
		if !delegated(s) {
			commands = append(commands, composer.Reference{ID: "new", Kind: composer.NewSession, Label: "/new", Description: "chat_new", Key: true, Icon: icons.Plus, Group: "composer_group_session"})
		}
		commands = append(commands, composer.Reference{ID: "compact", Kind: composer.Compact, Label: "/compact", Description: "chat_compact", Key: true, Icon: icons.Minimize, Group: "composer_group_session"})
	}
	for _, prompt := range []string{"review", "test", "explain"} {
		commands = append(commands, composer.Reference{ID: prompt, Kind: composer.Prompt, Label: "/" + prompt, Description: "composer_prompt_" + prompt, Key: true, Insert: "composer_prompt_" + prompt, Icon: icons.Writing, Group: "composer_group_prompts"})
	}
	commands = append(commands, r.skillReferences(cv)...)
	refs = append(refs, r.teamReferences(cv, roster)...)
	return refs, commands
}

func projectMentionPage(projects []protocol.Project) composer.Reference {
	page := composer.Reference{ID: "projects", Kind: composer.Page, Label: "projects", Key: true, Group: "reference_group_context", Icon: icons.Folder, Children: make([]composer.Reference, 0, len(projects))}
	for _, p := range projects {
		page.Children = append(page.Children, composer.Reference{ID: p.ID.String(), Kind: composer.ProjectReference, Label: p.Name, Icon: icons.Folder, Description: p.Path})
	}
	return page
}

func (r *Runtime) entityMentionPages() []composer.Reference {
	providers := r.App.EntityReferenceProviders()
	if len(providers) == 0 {
		return nil
	}
	node := r.controller.Target()
	var pages []composer.Reference
	for _, provider := range providers {
		if provider.Items == nil {
			continue
		}
		items := provider.Items(node)
		if len(items) == 0 {
			continue
		}
		group := provider.Group
		if group == "" {
			group = "reference_group_context"
		}
		source := "entity:" + provider.ID
		page := composer.Reference{
			ID:       provider.ID,
			Source:   source,
			Kind:     composer.Page,
			Label:    provider.Label,
			Key:      provider.Key,
			Group:    group,
			Icon:     provider.Icon,
			Alias:    provider.Alias,
			Children: entityReferenceRows(source, "", items),
		}
		if len(page.Children) > 0 {
			pages = append(pages, page)
		}
	}
	return pages
}

func conversationInput(m composer.Message) protocol.ConversationInput {
	input := protocol.DefaultConversationInput()
	input.LongTask = m.LongTask
	input.Text = m.Text
	for _, attachment := range m.Attachments {
		if id, err := protocol.ParseAttachmentID(attachment.ID); err == nil {
			input.Attachments = append(input.Attachments, id)
		}
	}
	for _, ref := range m.References {
		target := protocol.ConversationReferenceTarget{}
		var node *protocol.NodeID
		switch ref.Kind {
		case composer.File:
			target = protocol.ConversationReferenceTarget{Kind: "file", Data: ref.ID}
		case composer.Folder:
			// The draft text already carries absolute location hints. Only
			// send worktree-relative paths as navigable directory targets.
			if filepath.IsAbs(ref.ID) {
				continue
			}
			target = protocol.ConversationReferenceTarget{Kind: "directory", Data: ref.ID}
		case composer.Session:
			if id, err := protocol.ParseSessionID(ref.ID); err == nil {
				target = protocol.ConversationReferenceTarget{Kind: "session", Data: id}
			}
		case composer.ProjectReference:
			key := ref.ID
			if source, project, routed := strings.Cut(key, "/"); routed {
				id, ok := parseNodeIDString(source)
				if !ok || id == (protocol.NodeID{}) {
					continue
				}
				node, key = &id, project
			}
			if id, err := protocol.ParseProjectID(key); err == nil {
				target = protocol.ConversationReferenceTarget{Kind: "project_ref", Data: id}
			}
		case composer.TeamReference:
			var team protocol.TeamReference
			if json.Unmarshal([]byte(ref.Insert), &team) == nil && team.ID.String() == ref.ID {
				target = protocol.ConversationReferenceTarget{Kind: "team", Data: team}
			}
		case composer.Agent:
			var role protocol.RoleReference
			if json.Unmarshal([]byte(ref.Insert), &role) == nil && role.ID.String() == ref.ID {
				target = protocol.ConversationReferenceTarget{Kind: "agent", Data: role}
			}
		case composer.Skill:
			if packageName, name, ok := strings.Cut(ref.ID, ":"); ok && packageName != "" && name != "" {
				target = protocol.ConversationReferenceTarget{Kind: "skill", Data: protocol.ConversationReferenceTargetSkillPayload{Package: packageName, Name: name}}
			}
		case composer.Plugin:
			target = protocol.ConversationReferenceTarget{Kind: "plugin", Data: ref.ID}
		case composer.Location:
			if ref.ID == "host" || ref.ID == "project" || ref.ID == "worktree" {
				target.Kind = ref.ID
			} else if ssh, ok := sshReferenceTarget(ref.ID); ok {
				target = ssh
			}
		case composer.Database:
			if database, ok := databaseReferenceTarget(ref.ID); ok {
				target = database
			}
		case composer.Entity:
			var entity protocol.ConversationReferenceTargetEntityPayload
			if json.Unmarshal([]byte(ref.Insert), &entity) == nil && strings.TrimSpace(entity.Type) != "" && strings.TrimSpace(entity.ID) != "" {
				target = protocol.ConversationReferenceTarget{Kind: "entity", Data: entity}
			}
		case composer.Element:
			// One reference per file behind the chip, named as the chip, so
			// they read as one selection.
			for _, attachment := range m.Attachments {
				if id, err := protocol.ParseAttachmentID(attachment.ID); err == nil && attachment.Chip == ref.ID {
					input.References = append(input.References, protocol.ConversationReference{Target: protocol.ConversationReferenceTarget{Kind: "attachment", Data: id}, Label: ref.Label})
				}
			}
		}
		if target.Kind != "" {
			input.References = append(input.References, protocol.ConversationReference{Node: node, Target: target, Label: ref.Label})
		}
	}
	return input
}

func composerReference(ref protocol.ConversationReference) (composer.Reference, bool) {
	value := composer.Reference{Label: ref.Label}
	switch ref.Target.Kind {
	case "file", "directory":
		path, ok := detail[string](ref.Target.Data)
		if !ok {
			return value, false
		}
		value.ID, value.Label, value.Kind, value.Icon = path, ref.Label, composer.File, icons.File
		if ref.Target.Kind == "directory" {
			value.Kind, value.Icon = composer.Folder, icons.Folder
		}
	case "session":
		id, ok := detail[protocol.SessionID](ref.Target.Data)
		if !ok {
			return value, false
		}
		value.ID, value.Kind, value.Icon = id.String(), composer.Session, icons.Chat
	case "project_ref":
		id, ok := detail[protocol.ProjectID](ref.Target.Data)
		if !ok {
			return value, false
		}
		value.ID, value.Kind, value.Icon = id.String(), composer.ProjectReference, icons.Folder
		if ref.Node != nil {
			value.ID = ref.Node.String() + "/" + value.ID
		}
	case "team":
		team, ok := detail[protocol.TeamReference](ref.Target.Data)
		if !ok {
			return value, false
		}
		encoded, err := json.Marshal(team)
		if err != nil {
			return value, false
		}
		value.ID, value.Kind, value.Icon, value.Insert = team.ID.String(), composer.TeamReference, icons.Users, string(encoded)
	case "agent":
		role, ok := detail[protocol.RoleReference](ref.Target.Data)
		if !ok {
			return value, false
		}
		encoded, err := json.Marshal(role)
		if err != nil {
			return value, false
		}
		value.ID, value.Kind, value.Icon, value.Insert = role.ID.String(), composer.Agent, icons.Bot, string(encoded)
	case "skill":
		skill, ok := detail[protocol.ConversationReferenceTargetSkillPayload](ref.Target.Data)
		if !ok {
			return value, false
		}
		value.ID, value.Kind, value.Icon = skill.Package+":"+skill.Name, composer.Skill, icons.Bot
	case "plugin":
		name, ok := detail[string](ref.Target.Data)
		if !ok {
			return value, false
		}
		value.ID, value.Kind, value.Icon = name, composer.Plugin, icons.Puzzle
	case "ssh":
		id, ok := detail[protocol.SshID](ref.Target.Data)
		if !ok {
			return value, false
		}
		value.ID, value.Kind, value.Icon = sshReferencePrefix+id.String(), composer.Location, icons.Network
	case "database":
		payload, ok := detail[protocol.ConversationReferenceTargetDatabasePayload](ref.Target.Data)
		if !ok {
			return value, false
		}
		value.ID, value.Kind, value.Icon = databaseReferenceID(payload), composer.Database, icons.HardDrive
	case "entity":
		payload, ok := detail[protocol.ConversationReferenceTargetEntityPayload](ref.Target.Data)
		if !ok || strings.TrimSpace(payload.Type) == "" || strings.TrimSpace(payload.ID) == "" {
			return value, false
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			return value, false
		}
		value.ID, value.Kind, value.Insert = payload.Type+":"+payload.ID, composer.Entity, string(encoded)
	case "host", "project", "worktree":
		value.ID, value.Kind, value.Icon = ref.Target.Kind, composer.Location, icons.Folder
		if ref.Target.Kind == "host" {
			value.Icon = icons.Monitor
		}
	default:
		return value, false
	}
	return value, true
}

type conversationActions struct {
	r              *Runtime
	c              *ui.Context
	cv             *viewmodel.Conversation
	comp           *composer.State
	created        func(protocol.Session)
	association    *protocol.ConversationAssociation
	mounted        *windowDockedConversation
	mountedDraft   *windowDockedConversation
	resourceSource *conversationResourceSource
	transcriptSlot string
	preview        *transcriptPreview
	// restore is the submission a failed send offers to put back.
	restore          *composer.Message
	restoreDraft     string // the composer's fingerprint when it was captured
	draftReleased    bool   // subsequent edits belong to the next message
	draft            *viewapi.ConversationDraft
	fixedRole        protocol.RoleID
	hideModeControls bool
	canSend          func() bool
	admitSubmission  func() bool
	extraContext     string
	// settled hears whether a send from another surface was admitted.
	settled func(bool)
}

func (x *conversationActions) owned() bool {
	return x.r.runtimeFor(x.cv.Node) == x.r
}

func (x *conversationActions) unavailable()             { kit.Toast(x.c, kit.Failed, i18n.T(x.c, "unavailable")) }
func (x *conversationActions) Send(m composer.Message)  { x.deliver(m, false, false) }
func (x *conversationActions) Guide(m composer.Message) { x.deliver(m, true, false) }
func (x *conversationActions) Queue(m composer.Message) { x.deliver(m, false, true) }

func (x *conversationActions) deliver(m composer.Message, guide, queue bool) {
	if !x.sendAllowed() {
		// The frame that cleared the editor may predate the send gate.
		x.comp.KeepFailedDraft(m, true)
		return
	}
	x.countSubmit(m, guide, queue)
	// Keep the capture through synchronous validation. Once dispatch begins,
	// the request owns the input and the editor can start the next message.
	x.comp.Draft = m.Text
	x.comp.References = slices.Clone(m.References)
	x.comp.Attachments = slices.Clone(m.Attachments)
	x.submit(m, guide, queue, composerFingerprint(x.comp))
}

// releaseDraft hands the input to the pending operation before returning to
// the event loop. Form and module submissions never own the editor.
func (x *conversationActions) releaseDraft() {
	if x.restore == nil || x.settled != nil || x.restoreDraft != composerFingerprint(x.comp) {
		return
	}
	x.draftReleased = true
	x.comp.Draft, x.comp.References, x.comp.Attachments = "", nil, nil
	x.comp.Refresh(composer.DraftPart, composer.AttachmentsPart)
}

func (x *conversationActions) draftEmpty() bool {
	return x.comp.Draft == "" && len(x.comp.References)+len(x.comp.Attachments) == 0
}

func (x *conversationActions) recoverReleasedDraft() {
	if !x.draftReleased {
		return
	}
	x.draftReleased = false
	x.comp.KeepFailedDraft(*x.restore, x.owned())
}

// An unconfirmed send might have landed. Only restore it to an empty
// editor. Recovery may restore whitespace trimmed from the wire message.
func (x *conversationActions) restoreEmptyDraft() {
	if x.draftReleased && x.draftEmpty() {
		x.recoverReleasedDraft()
		x.restoreDraft = composerFingerprint(x.comp)
	}
}

// submit sends the captured message, keeping edits made while it is pending.
func (x *conversationActions) submit(m composer.Message, guide, queue bool, draft string) {
	failed := func() {
		x.recoverReleasedDraft()
		if x.settled != nil {
			x.settled(false)
		}
	}
	if x.readonly() || x.admitSubmission != nil && !x.admitSubmission() {
		x.unavailable()
		failed()
		return
	}
	if !x.r.validProjectEntities(x.cv, x.comp, m.References) {
		kit.Toast(x.c, kit.Failed, i18n.T(x.c, "reference_stale"))
		failed()
		return
	}
	draftSession := unsentDraft(x.cv)
	session, exists := x.r.session(x.cv.ID)
	if (x.settled != nil || draft == moduleMessageDraft) && (draftSession || !exists) {
		x.unavailable()
		failed()
		return
	}
	if draftSession {
		if pending := x.r.conversationCreations[x.cv.ID]; pending != nil {
			pending.resume()
			return
		}
		if x.r.conversationCreating[x.cv.ID] {
			return
		}
	}
	for _, attachment := range m.Attachments {
		if attachment.Status != composer.Ready || attachment.ID == "" {
			x.unavailable()
			failed()
			return
		}
	}
	sender := *x
	sender.restoreDraft = draft
	if draft != moduleMessageDraft {
		sender.restore = &m
	}
	x = &sender
	input := conversationInput(m)
	if exists && !draftSession && session.Project != nil && session.Delegation == nil && session.Config.Resource == nil && session.Config.Assistant == nil && session.Config.Mode != protocol.WorkModePlan {
		input.OutputRoute = x.r.App.ProjectOutputRoute(x.r.controller.Target(), *session.Project)
	}
	if !draftSession && x.mounted != nil && !x.mounted.closed && x.mounted.spec.TurnContext != nil {
		if ctxText := strings.TrimSpace(x.mounted.spec.TurnContext()); ctxText != "" {
			input.Context = ctxText
		}
	}
	if ctxText := strings.TrimSpace(x.extraContext); ctxText != "" {
		if input.Context != "" {
			input.Context += "\n\n"
		}
		input.Context += ctxText
	}
	var guideRun protocol.ConversationRun
	if guide && exists && !draftSession {
		switch {
		case !x.sessionBusy(session.ID):
			// The active run already ended between frame and send.
			guide = false
		case hasRecipientReference(input):
			// Addressed @member / @team messages require an independent turn
			// rather than guiding the active run.
			guide, queue = false, true
		default:
			if run, ok := x.activeRun(); ok && acceptsGuidance(run) {
				guideRun = run
			} else {
				// A queued, stopping, or compaction turn cannot take guidance; queue cleanly.
				guide, queue = false, true
			}
		}
	}
	var pending *conversationOutgoing
	if !guide && !queue {
		pending = x.prepareOutgoing(m)
		if pending != nil {
			// Publishing the staged input may synchronously drain a queued
			// configuration acknowledgement. Register the send first so it
			// cannot resume with the pre-save session revision.
			defer x.r.App.NotifySessionOn(x.cv.Node, x.cv.ID)
		}
	}
	if exists && session.Profile != nil && session.Profile.Source != x.r.controller.Target() {
		x.r.discardCapturedOutgoing(x.cv.ID, pending)
		x.r.reportCreation(x.c, &link.FaultError{Fault: protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "legacy remote model sessions cannot start new turns on this Node"}})
		failed()
		return
	}
	finish := func(output protocol.Output, err error) {
		// An unknown turn may already have landed. Only a definite result
		// settles the originating form, including later request reconciliation.
		if x.settled != nil && faultCode(err) != protocol.ErrorCodeOutcomeUnknown {
			x.settled(err == nil)
		}
		x.finishSubmission(output, false, err == nil)
	}
	// Direct composer guidance always joins the active turn under its frozen
	// settings: ignore any pending or changed composer model/mode/team edits.
	if guide && exists && !draftSession {
		x.releaseDraft()
		x.submitTurn(protocol.Command{Kind: "guide_turn", Data: protocol.CommandGuideTurnPayload{Recipient: guideRun.Turn, ExpectedRevision: session.Revision, Message: input}}, pending, func(output protocol.Output, err error) {
			finish(output, err)
			if queued, admitted := detail[protocol.QueuedTurn](output.Data); err == nil && admitted && queued.Session == session.ID && queued.ID != (protocol.TurnID{}) {
				x.guided(queued.ID, guideRun.Turn)
			}
		})
		return
	}
	settings := x.r.effectiveComposerMessage(x.comp, session, exists, x.fixedRole, x.hideModeControls, m)
	if x.mounted != nil && (x.hideModeControls || exists && isDiscussionOnlySession(session)) {
		settings.Permission = x.mounted.discussionPermission()
	}
	config, _, err := x.r.composerConfig(x.comp, settings)
	if err != nil {
		x.r.discardCapturedOutgoing(x.cv.ID, pending)
		if exists {
			x.r.report(x.c, err, "session_changed")
		} else {
			x.r.reportCreation(x.c, err)
		}
		failed()
		return
	}
	if draftSession {
		if config.Assistant == nil && (x.draft == nil || !x.draft.Association.IsGroupChat() && x.draft.Team == (protocol.TeamID{}) && x.draft.Role == (protocol.RoleID{}) && !x.draft.DefaultTeam) {
			x.r.rememberConfig(config, x.comp.Team)
		}
		x.start(m, config, !guide && !queue)
		return
	}
	if exists {
		x.releaseDraft()
		autoStart := queue && x.comp.Running
		admitted := func() bool {
			if x.admitSubmission == nil || x.admitSubmission() {
				return true
			}
			x.r.discardCapturedOutgoing(x.cv.ID, pending)
			failed()
			return false
		}
		submit := func(session protocol.Session) {
			if !admitted() {
				return
			}
			kind := "submit_turn"
			var data any = protocol.CommandSubmitTurnPayload{Session: session.ID, ExpectedRevision: session.Revision, Message: input}
			if queue {
				kind = "queue_turn"
				data = protocol.CommandQueueTurnPayload{Session: session.ID, ExpectedRevision: session.Revision, Message: input, AutoStart: autoStart}
			}
			x.submitTurn(protocol.Command{Kind: kind, Data: data}, pending, finish)
		}
		x.r.withComposerConfig(session, config, func(session protocol.Session) {
			if admitted() {
				x.r.withComposerTeam(session, x.comp, submit, failed)
			}
		}, failed)
		return
	}
	x.r.discardCapturedOutgoing(x.cv.ID, pending)
	x.unavailable()
	failed()
}

func (x *conversationActions) finishSubmission(output protocol.Output, draftSession, ok bool) {
	if !ok {
		return
	}
	var files []*composer.Attachment
	if x.restore != nil {
		files = x.restore.Attachments
	}
	x.r.attachmentsCommitted(files)
	unchanged := x.draftReleased && x.draftEmpty() || !x.draftReleased && composerFingerprint(x.comp) == x.restoreDraft
	if unchanged {
		x.comp.Draft = ""
		x.comp.References = nil
		x.comp.Attachments = nil
		if draftSession && x.transcriptSlot == "" && x.mounted == nil {
			x.r.App.Messages.FollowOutgoing("", x.cv.ID)
		}
	} else if draftSession {
		x.comp.Attachments = slices.DeleteFunc(x.comp.Attachments, func(a *composer.Attachment) bool {
			return slices.Contains(files, a)
		})
	}
	x.r.pluginCommandIntent(composerPluginScope(x.r, x.cv, x.comp), x.cv.ID, output)
}

func (x *conversationActions) activeRun() (protocol.ConversationRun, bool) {
	id, err := protocol.ParseSessionID(x.cv.ID)
	if err != nil {
		return protocol.ConversationRun{}, false
	}
	if state, ok := x.r.controller.Conversation(id); ok {
		return activeConversationRun(state.Snapshot.Page)
	}
	return protocol.ConversationRun{}, false
}

func activeConversationRun(page protocol.ConversationPage) (protocol.ConversationRun, bool) {
	for i := len(page.Runs) - 1; i >= 0; i-- {
		run := page.Runs[i]
		if run.Status == protocol.ConversationStatusRunning || run.Status == protocol.ConversationStatusStopping {
			return run, true
		}
	}
	return protocol.ConversationRun{}, false
}

func acceptsGuidance(run protocol.ConversationRun) bool {
	return run.Kind == protocol.ConversationRunKindTask && run.Status == protocol.ConversationStatusRunning
}

func isDiscussionOnlySession(s protocol.Session) bool {
	if s.Association.IsSailryBotDiscussionFor(s.Config.Silent) {
		return s.IsSailryBotDiscussion()
	}
	return s.Association.IsGroupChat() && s.Project == nil && s.ProjectTask == nil && s.Delegation == nil && s.Config.Assistant == nil && s.Config.Resource == nil
}

func hasRecipientReference(input protocol.ConversationInput) bool {
	for _, ref := range input.References {
		if ref.Target.Kind == "agent" || ref.Target.Kind == "team" {
			return true
		}
	}
	return false
}

func (x *conversationActions) sessionBusy(id protocol.SessionID) bool {
	state, ok := x.r.controller.Conversation(id)
	return ok && pageBusy(state.Snapshot.Page)
}

func (x *conversationActions) Stop() {
	if x.r.conversationPresentations[x.cv].preview {
		return
	}
	if x.readonly() {
		x.unavailable()
		return
	}
	// Stop belongs to the reply that exposed the control. The Node can
	// cancel it while it is still queued or acknowledge that it already ended.
	if x.cv.Running() {
		last := &x.cv.Turns[len(x.cv.Turns)-1]
		id, comp, r := last.ID, x.comp, x.r
		if last.Reply.Status == conversation.Stopping || comp.Stopping(id) {
			return
		}
		turn, err := protocol.ParseTurnID(id)
		if err != nil {
			x.unavailable()
			return
		}
		cmd := protocol.Command{Kind: "stop_turn", Data: protocol.CommandStopTurnPayload{Turn: turn}}
		request := r.executeScoped("", cmd, func(c *ui.Context, _ protocol.Output, err error) {
			if err == nil {
				return
			}
			comp.SetStopRequested(id, false)
			if c == nil {
				r.enqueue(func(c *ui.Context) { r.report(c, err, "session_changed") })
			} else {
				r.report(c, err, "session_changed")
			}
		}, r.deliverStopResult)
		if request != (protocol.RequestID{}) {
			comp.SetStopRequested(id, true)
		}
	} else if callbacks := x.comp.ActivityCallbacks; callbacks != nil && callbacks.StopChildren != nil {
		// A reply that ended can leave its subagents running.
		callbacks.StopChildren()
	}
}

// The session feed owns run transitions. A receipt only settles command
// bookkeeping and the button, so it need not project the entire window.
// Use the window's main-thread callback across content remounts. A transient
// progress callback could discard a receipt and leave the command busy.
func (r *Runtime) deliverStopResult(apply func(*ui.Context)) {
	root := r.localRuntime()
	root.mu.Lock()
	update := root.update
	root.mu.Unlock()
	if update == nil {
		root.enqueue(apply)
		return
	}
	update(func() {
		if root.ctx.Err() == nil && r.ctx.Err() == nil {
			apply(nil)
		}
	})
}

func (x *conversationActions) LoadOlder() {
	if !x.owned() {
		return
	}
	if id, err := protocol.ParseSessionID(x.cv.ID); err == nil {
		x.r.async(func() { _ = x.r.controller.LoadOlderConversation(x.r.ctx, id) })
	}
}
func (x *conversationActions) ReturnToLatest(ctx context.Context) {
	if !x.owned() {
		return
	}
	if id, err := protocol.ParseSessionID(x.cv.ID); err == nil {
		x.r.async(func() { x.r.controller.ReturnToLatest(ctx, id) })
	}
}
func (x *conversationActions) Quote(text string) {
	if x.comp.Draft != "" {
		x.comp.Draft += "\n\n"
	}
	x.comp.Draft += text
}
func (x *conversationActions) Read(turn, text string) {
	if x.owned() && x.r.readAloud != nil {
		x.r.readAloud(x.cv.ID, turn, text)
	} else {
		x.unavailable()
	}
}
func (x *conversationActions) Export(turn string, format conversation.ExportFormat) {
	if x.owned() && x.r.exportConversation != nil {
		x.r.exportConversation(x.cv.ID, turn, format)
	} else {
		x.unavailable()
	}
}
func (x *conversationActions) OpenChild(id string) {
	if x.owned() {
		x.r.openLiveChild(x.cv, id)
	}
}
func (x *conversationActions) OpenFile(file conversation.File) {
	if x.owned() {
		x.r.openAttachmentFile(x, file)
	}
}
func (x *conversationActions) FileAction(file conversation.File, action conversation.FileAction) {
	if x.owned() {
		x.r.attachmentFileAction(x, file, action)
	}
}
func (x *conversationActions) ImageAction(action kit.ImageAction, image conversation.Image) {
	if x.owned() {
		x.r.attachmentImageAction(x, action, image)
	}
}
func (x *conversationActions) Undo(turn, path string) {
	if !x.readonly() {
		x.r.undoWorkspaceTurn(x, turn, path)
	}
}
func (x *conversationActions) Review(turn, path string) {
	if x.owned() {
		x.r.reviewWorkspaceTurn(x, turn, path)
	}
}
func (x *conversationActions) Worktree(turn string) {
	if x.r.localRuntime().worktreeActions.ForkTurn != nil && !x.readonly() {
		x.r.forkWorkspaceTurn(x, turn)
	}
}
func (x *conversationActions) CreateWorktree() {
	if create := x.r.localRuntime().worktreeActions.Create; create != nil && !x.readonly() {
		create(x.r.workflowConversation(x.cv, x.comp))
	}
}
func (x *conversationActions) AddProject() {
	if !x.readonly() {
		x.r.App.Sidebar.OpenEditor(nil)
	}
}
func (x *conversationActions) CanManageTeams() bool {
	return x.r.localRuntime().App.Settings.HasSection(settings.Teams) && !x.readonly()
}
func (x *conversationActions) ManageTeams() {
	if !x.readonly() {
		x.r.openNodeSettings(settings.Teams)
	}
}
func (x *conversationActions) OpenChange(path string) {
	if x.owned() {
		x.r.openWorkspaceChange(x, path)
	}
}
func (x *conversationActions) Badge(id, button string) {
	if button == "" && x.r.invokePluginStatus(composerPluginScope(x.r, x.cv, x.comp), id) {
		return
	}
	x.unavailable()
}
func (x *conversationActions) StopCommand(id string) {
	if x.owned() {
		x.stopWorkspaceCommand(id)
	}
}
func (x *conversationActions) OpenService(port int) {
	if x.owned() {
		x.openCommandService(port)
	}
}
func (x *conversationActions) Upload(a *composer.Attachment) {
	if !x.readonly() && !x.attachmentsLocked() {
		x.r.uploadAttachment(x, a)
	}
}
func (x *conversationActions) Discard(a *composer.Attachment) {
	if !x.readonly() && !x.attachmentsLocked() {
		x.r.discardAttachment(x, a)
	}
}

func (x *conversationActions) attachmentsLocked() bool {
	return unsentDraft(x.cv) && x.r.draftSubmitted(x.cv) && x.r.guardedCreation(x.cv.ID) == nil
}

var _ shell.ConversationActions = (*conversationActions)(nil)
