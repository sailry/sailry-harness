package live

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type draftComposerSnap struct {
	model         string
	mode          composer.Mode
	permission    composer.Permission
	team          string
	project       string
	role          string
	effort        float64
	rootDelivered uint64
	ownerCursor   uint64
	baseRevision  uint64
	features      map[string]string
}

type teamComposer struct {
	composer       *composer.State
	members        map[string]*composer.MemberModel
	revision       uint64
	observed       string
	draftConfig    string
	draftSnapValid bool
	draftSnap      draftComposerSnap
	autoAttempt    string
	saving         bool
	selecting      bool
	selection      *protocol.TeamSelection
	baseConfig     protocol.SessionConfig
	pending        *protocol.Command
	waiters        []func(bool)
}

func (team *teamComposer) inFlight() bool {
	return team != nil && (team.saving || team.selecting || team.pending != nil || len(team.waiters) != 0)
}

const defaultTeamID = "default"

func selectedRole(roles protocol.RoleSnapshot) string {
	if roles.Execution != protocol.ConversationExecutionTeam || roles.Team != nil {
		return ""
	}
	if roles.SelectedRole != (protocol.RoleID{}) {
		return roles.SelectedRole.String()
	}
	return ""
}

func selectedTeam(roles protocol.RoleSnapshot) string {
	if roles.Execution == protocol.ConversationExecutionModel {
		return ""
	}
	if roles.Team != nil {
		return roles.Team.ID.String()
	}
	if roles.SelectedRole != (protocol.RoleID{}) {
		return ""
	}
	return defaultTeamID
}

func memberChoice(comp *composer.State, role protocol.RoleProfile, roles protocol.RoleSnapshot, models []composer.Model) *composer.MemberModel {
	return memberChoiceWithTeam(comp, role, nil, nil, roles, models, true)
}

func teamLeadRoleModel(team protocol.TeamProfile, roles []protocol.RoleProfile) *protocol.RoleModel {
	roleModel := func(id protocol.RoleID) *protocol.RoleModel {
		if mm, ok := team.MemberModels[id]; ok && mm.Provider != (protocol.ProviderID{}) && mm.Model != "" {
			copy := mm
			return &copy
		}
		for i := range roles {
			if roles[i].ID == id && roles[i].Model != nil && roles[i].Model.Provider != (protocol.ProviderID{}) && roles[i].Model.Model != "" {
				copy := *roles[i].Model
				return &copy
			}
		}
		return nil
	}
	if team.Lead != nil {
		if m := roleModel(*team.Lead); m != nil {
			return m
		}
	} else if len(team.Members) == 1 {
		if m := roleModel(team.Members[0]); m != nil {
			return m
		}
	}
	if team.Model != nil && team.Model.Provider != (protocol.ProviderID{}) && team.Model.Model != "" {
		copy := *team.Model
		return &copy
	}
	return nil
}

func roleModelChoice(comp *composer.State, model *protocol.RoleModel, models []composer.Model) *composer.MemberModel {
	id, effort := roleModelView(model)
	if id == "" {
		return &composer.MemberModel{}
	}
	choice := &composer.MemberModel{Model: id, Features: maps.Clone(comp.Features), InheritFeatures: model.Features == nil}
	if model.Features != nil {
		choice.Features = maps.Clone(*model.Features)
	}
	for _, candidate := range models {
		if candidate.ID == id {
			if effort == "" {
				effort = candidate.DefaultEffort
			}
			choice.Effort = float64(max(0, slices.Index(candidate.Efforts, effort)))
			choice.Features = retainedMemberFeatures(choice.Features, candidate)
			break
		}
	}
	return choice
}

func memberChoiceWithTeam(comp *composer.State, role protocol.RoleProfile, teamModels map[protocol.RoleID]protocol.RoleModel, leadModel *protocol.RoleModel, roles protocol.RoleSnapshot, models []composer.Model, inheritComposer bool) *composer.MemberModel {
	model := role.Model
	overridden := false
	if teamOverride, ok := teamModels[role.ID]; ok {
		model = &teamOverride
		overridden = true
	}
	if override, ok := roles.Models[role.ID]; ok {
		model = &override
		overridden = true
	}
	if model == nil && leadModel != nil {
		model = leadModel
	}
	id, _ := roleModelView(model)
	if id == "" {
		if inheritComposer {
			return &composer.MemberModel{Model: comp.Model, Effort: comp.Effort, Features: maps.Clone(comp.Features), InheritFeatures: true}
		}
		return &composer.MemberModel{}
	}
	choice := roleModelChoice(comp, model, models)
	choice.Overridden = overridden
	return choice
}

func retainedMemberFeatures(selected map[string]string, model composer.Model) map[string]string {
	result := map[string]string{}
	for _, feature := range model.Features {
		value, chosen := selected[feature.ID]
		if chosen && slices.ContainsFunc(feature.Options, func(option composer.FeatureOption) bool { return option.ID == value }) {
			result[feature.ID] = value
		}
	}
	return result
}

func composerTeamKey(comp *composer.State) string {
	encoded, _ := json.Marshal(struct {
		Team   string
		Role   string
		Models map[string]*composer.MemberModel
	}{comp.Team, comp.Role, comp.MemberModels})
	return string(encoded)
}

func roleModelSummary(role protocol.RoleProfile, override *protocol.RoleModel, models []composer.Model) string {
	effective := role.Model
	if override != nil {
		effective = override
	}
	id, effort := roleModelView(effective)
	if id == "" {
		return ""
	}
	name := id
	for _, m := range models {
		if m.ID == id {
			name = m.Name
			break
		}
	}
	if effort != "" {
		return name + " · " + effort
	}
	return name
}

func roleCatalog(snapshot protocol.Snapshot, models []composer.Model) []composer.Role {
	out := make([]composer.Role, 0, len(snapshot.Roles))
	for _, role := range snapshot.Roles {
		out = append(out, composer.Role{
			ID:           role.ID.String(),
			Name:         role.Name,
			Description:  role.Description,
			ModelSummary: roleModelSummary(role, nil, models),
			Avatar:       roleAvatar(role.Appearance),
		})
	}
	return out
}

func teamCatalog(snapshot protocol.Snapshot, roles protocol.RoleSnapshot, models []composer.Model) []composer.Team {
	all := composer.Team{ID: defaultTeamID, Name: i18n.In("en", "team_default")}
	for _, role := range snapshot.Roles {
		override, overridden := roles.Models[role.ID]
		var ov *protocol.RoleModel
		if overridden {
			ov = &override
		}
		all.Members = append(all.Members, composer.Member{
			ID:           role.ID.String(),
			Name:         role.Name,
			ModelSummary: roleModelSummary(role, ov, models),
			Overridden:   overridden,
			Avatar:       roleAvatar(role.Appearance),
		})
	}
	var result []composer.Team
	if len(all.Members) != 0 || roles.Execution == protocol.ConversationExecutionTeam && roles.Team == nil && roles.SelectedRole == (protocol.RoleID{}) {
		result = append(result, all)
	}
	for _, team := range snapshot.Teams {
		view := composer.Team{ID: team.ID.String(), Name: team.Name, Avatar: teamAvatar(team.Appearance)}
		if team.Lead != nil {
			view.LeadID = team.Lead.String()
		}
		leadModel := teamLeadRoleModel(team, snapshot.Roles)
		for _, id := range team.Members {
			for _, role := range snapshot.Roles {
				if role.ID == id {
					if team.Lead != nil && *team.Lead == id {
						view.LeadName = role.Name
					}
					override, overridden := team.MemberModels[id]
					var ov *protocol.RoleModel
					if overridden {
						ov = &override
					}
					if sessionOv, ok := roles.Models[id]; ok {
						ov, overridden = &sessionOv, true
					}
					if ov == nil && role.Model == nil && leadModel != nil {
						ov = leadModel
					}
					view.Members = append(view.Members, composer.Member{
						ID:           id.String(),
						Name:         role.Name,
						ModelSummary: roleModelSummary(role, ov, models),
						Overridden:   overridden,
						Avatar:       roleAvatar(role.Appearance),
					})
					break
				}
			}
		}
		result = append(result, view)
	}
	if roles.Execution == protocol.ConversationExecutionTeam && roles.SelectedRole == (protocol.RoleID{}) {
		id := selectedTeam(roles)
		index := slices.IndexFunc(result, func(team composer.Team) bool { return team.ID == id })
		liveGroup := false
		if id != defaultTeamID {
			for _, team := range snapshot.Teams {
				if team.ID.String() == id && team.Lead != nil {
					liveGroup = true
					break
				}
			}
		}
		if !liveGroup {
			if index < 0 {
				result = append(result, composer.Team{ID: id, Name: id})
				index = len(result) - 1
			}
			result[index].Members = nil
			for _, role := range roles.Profiles {
				override, overridden := roles.Models[role.ID]
				var ov *protocol.RoleModel
				if overridden {
					ov = &override
				}
				result[index].Members = append(result[index].Members, composer.Member{
					ID:           role.ID.String(),
					Name:         role.Name,
					ModelSummary: roleModelSummary(role, ov, models),
					Overridden:   overridden,
					Avatar:       roleAvatar(role.Appearance),
				})
			}
		}
	}
	return result
}

func teamCatalogChanged(id string, snapshot protocol.Snapshot, roles protocol.RoleSnapshot) bool {
	if selectedTeam(roles) != id {
		return true
	}
	if id == "" {
		return false
	}
	profiles := snapshot.Roles
	if id != defaultTeamID {
		index := slices.IndexFunc(snapshot.Teams, func(team protocol.TeamProfile) bool { return team.ID.String() == id })
		if index < 0 {
			return false
		}
		team := snapshot.Teams[index]
		if roles.Team == nil || roles.Team.Revision != team.Revision {
			return true
		}
		profiles = nil
		for _, role := range snapshot.Roles {
			if slices.Contains(team.Members, role.ID) {
				profiles = append(profiles, role)
			}
		}
	}
	if len(profiles) != len(roles.Profiles) {
		return true
	}
	for _, role := range profiles {
		if !slices.ContainsFunc(roles.Profiles, func(captured protocol.RoleProfile) bool {
			return captured.ID == role.ID && captured.Revision == role.Revision
		}) {
			return true
		}
	}
	return false
}

func (r *Runtime) projectTeamComposer(cv *viewmodel.Conversation, comp *composer.State, ctx *composer.Context, language string) {
	if r.teams == nil {
		return
	}
	snapshot := r.snapshot()
	session, exists := r.session(cv.ID)
	ctx.Roles = roleCatalog(snapshot, ctx.Models)
	catalogRoles := session.Roles
	if exists && isDirectoryTeamSession(session) {
		catalogRoles = protocol.RoleSnapshot{Execution: session.Roles.Execution, Team: session.Roles.Team}
	}
	ctx.Teams = teamCatalog(snapshot, catalogRoles, ctx.Models)
	if root := r.localRuntime(); root != nil {
		nodeID := r.controller.Target()
		ctx.EditRole = func(id string) { (&windowViewHost{runtime: root}).openRosterEditor(nodeID, "bot", id) }
		ctx.EditTeam = func(id string) { (&windowViewHost{runtime: root}).openRosterEditor(nodeID, "group", id) }
	}
	ctx.SaveRoleModel = func(roleID string, choice *composer.MemberModel) {
		r.saveRoleModel(roleID, choice)
	}
	ctx.SaveTeamMemberModel = func(teamID, roleID string, choice *composer.MemberModel) {
		r.saveTeamMemberModel(teamID, roleID, choice)
	}
	r.teams.locale = language
	if len(ctx.Teams) != 0 && ctx.Teams[0].ID == defaultTeamID {
		ctx.Teams[0].Name = i18n.In(language, "team_default")
	}
	state := r.teams.composers[cv.ID]
	if state == nil {
		state = &teamComposer{composer: comp, members: map[string]*composer.MemberModel{}}
		r.teams.composers[cv.ID] = state
		if exists {
			r.applyTeamComposer(comp, session, ctx.Models)
		} else {
			comp.MemberModels = map[string]*composer.MemberModel{}
		}
		state.revision = session.Revision
		state.observed = composerTeamKey(comp)
		if !exists && unsentDraft(cv) {
			state.draftConfig = r.composerKey(comp) + "\x00" + comp.Team
			state.draftSnapValid = false
		}
	}
	if exists && session.Revision != state.revision && !state.saving {
		if composerTeamKey(comp) == state.observed {
			r.applyTeamComposer(comp, session, ctx.Models)
			state.observed = composerTeamKey(comp)
		}
		state.revision = session.Revision
	}
	sessionID := cv.ID
	readonly := ctx.Readonly
	comp.SelectTeam = func(id string) bool {
		if r.teams == nil {
			return false
		}
		state := r.teams.composers[sessionID]
		if readonly || state == nil || state.saving || state.pending != nil || r.composerSaving[sessionID] {
			return false
		}
		snapshot := r.snapshot()
		session, exists := r.session(sessionID)
		changed := id != comp.Team || exists && teamCatalogChanged(id, snapshot, session.Roles)
		if !changed {
			return true
		}
		state.selecting, state.selection, state.autoAttempt = exists, nil, ""
		comp.Team, comp.Role, comp.MemberModels = id, "", nil
		if id == defaultTeamID {
			if _, _, ok := r.composerModel(comp.Model); !ok {
				r.defaultComposerModel(comp)
			}
		}
		for _, team := range snapshot.Teams {
			if team.ID.String() != id {
				continue
			}
			revision := team.Revision
			if exists {
				state.selection = &protocol.TeamSelection{ID: team.ID, Revision: &revision}
			}
			if leadModel := teamLeadRoleModel(team, snapshot.Roles); !exists && r.validRoleModel(leadModel) {
				models := r.models()
				if catalog := r.composerCatalogs[sessionID]; catalog != nil && len(catalog.models) > 0 {
					models = catalog.models
				}
				choice := roleModelChoice(comp, leadModel, models)
				if choice.Model != "" {
					comp.Model, comp.Effort, comp.Features = choice.Model, choice.Effort, choice.Features
				}
			}
			break
		}
		return true
	}
	comp.SelectRole = func(id string) bool {
		if r.teams == nil {
			return false
		}
		state := r.teams.composers[sessionID]
		if readonly || state == nil || state.saving || state.pending != nil || r.composerSaving[sessionID] {
			return false
		}
		_, exists := r.session(sessionID)
		if id == comp.Role && comp.Team == "" {
			return true
		}
		state.selecting, state.selection, state.autoAttempt = exists, nil, ""
		comp.Role, comp.Team, comp.MemberModels = id, "", nil
		snapshot := r.snapshot()
		for _, role := range snapshot.Roles {
			if role.ID.String() == id {
				if !exists && r.validRoleModel(role.Model) {
					models := r.models()
					if catalog := r.composerCatalogs[sessionID]; catalog != nil && len(catalog.models) > 0 {
						models = catalog.models
					}
					choice := roleModelChoice(comp, role.Model, models)
					if choice.Model != "" {
						comp.Model, comp.Effort, comp.Features = choice.Model, choice.Effort, choice.Features
					}
				}
				break
			}
		}
		return true
	}
	// A changed execution starts with that catalog's inherited member choices.
	if comp.MemberModels == nil {
		comp.MemberModels = map[string]*composer.MemberModel{}
	}
	if state.members == nil {
		state.members = map[string]*composer.MemberModel{}
	}
	members := map[string]bool{}
	var teamModels map[protocol.RoleID]protocol.RoleModel
	var teamLeadModel *protocol.RoleModel
	namedTeam := comp.Team != "" && comp.Team != defaultTeamID
	if namedTeam {
		for _, tm := range snapshot.Teams {
			if tm.ID.String() == comp.Team {
				teamModels = tm.MemberModels
				teamLeadModel = teamLeadRoleModel(tm, snapshot.Roles)
				break
			}
		}
	}
	for _, team := range ctx.Teams {
		if team.ID == comp.Team {
			for _, member := range team.Members {
				members[member.ID] = true
				profiles := snapshot.Roles
				roles := protocol.DefaultRoleSnapshot()
				if exists && !state.selecting && selectedTeam(session.Roles) == comp.Team && !isDirectoryTeamSession(session) {
					profiles, roles = session.Roles.Profiles, session.Roles
				}
				for _, role := range profiles {
					if role.ID.String() != member.ID {
						continue
					}
					base := memberChoiceWithTeam(comp, role, teamModels, teamLeadModel, roles, ctx.Models, !namedTeam)
					choice := comp.MemberModels[member.ID]
					_, wasOverridden := roles.Models[role.ID]
					if _, hasTeamOverride := teamModels[role.ID]; hasTeamOverride {
						wasOverridden = true
					}
					if choice == nil || (!choice.Overridden && !wasOverridden) || reflect.DeepEqual(choice, state.members[member.ID]) {
						comp.MemberModels[member.ID] = base
					} else if !choice.Overridden && wasOverridden {
						// Preserve a local reset-to-default until set_session_member_model commits.
						comp.MemberModels[member.ID] = memberChoiceWithTeam(comp, role, nil, teamLeadModel, protocol.DefaultRoleSnapshot(), ctx.Models, !namedTeam)
					}
					copy := *base
					copy.Features = maps.Clone(base.Features)
					state.members[member.ID] = &copy
					break
				}
			}
		}
	}
	if targetRole := comp.Role; targetRole != "" && comp.Team == "" {
		members[targetRole] = true
		for _, role := range snapshot.Roles {
			if role.ID.String() != targetRole {
				continue
			}
			roleBase := protocol.DefaultRoleSnapshot()
			var configFallback *protocol.RoleModel
			if exists && !state.selecting && selectedRole(session.Roles) == targetRole {
				roleBase = singleRoleSessionSnapshot(session, role)
				configFallback = sessionRoleConfigFallback(session, role.ID)
			}
			base := memberChoiceWithTeam(comp, role, nil, configFallback, roleBase, ctx.Models, false)
			choice := comp.MemberModels[targetRole]
			if choice == nil || reflect.DeepEqual(choice, state.members[targetRole]) {
				comp.MemberModels[targetRole] = base
			}
			copy := *base
			copy.Features = maps.Clone(base.Features)
			state.members[targetRole] = &copy
			break
		}
	}
	for id := range comp.MemberModels {
		if !members[id] {
			delete(comp.MemberModels, id)
			delete(state.members, id)
		}
	}
	comp.TeamLocked = state.saving || state.pending != nil || r.composerSaving[cv.ID]
	key := composerTeamKey(comp)
	if !exists || ctx.Readonly || state.saving || state.pending != nil || r.composerSaving[cv.ID] || r.composerOutgoing[cv.ID] != nil || r.conversationCreating[cv.ID] || !state.selecting && key == state.observed || key == state.autoAttempt {
		return
	}
	state.autoAttempt = key
	r.withComposerTeam(session, comp, func(protocol.Session) {}, func() {})
}

func (r *Runtime) applyTeamComposer(comp *composer.State, session protocol.Session, models []composer.Model) {
	comp.Team = selectedTeam(session.Roles)
	comp.Role = selectedRole(session.Roles)
	comp.MemberModels = map[string]*composer.MemberModel{}
	snapshot := r.snapshot()
	var teamModels map[protocol.RoleID]protocol.RoleModel
	var teamLeadModel *protocol.RoleModel
	namedTeam := comp.Team != "" && comp.Team != defaultTeamID
	if namedTeam {
		for _, tm := range snapshot.Teams {
			if tm.ID.String() == comp.Team {
				teamModels = tm.MemberModels
				teamLeadModel = teamLeadRoleModel(tm, snapshot.Roles)
				break
			}
		}
	}
	profiles, roles := session.Roles.Profiles, session.Roles
	if isDirectoryTeamSession(session) {
		profiles, roles = snapshot.Roles, protocol.DefaultRoleSnapshot()
	} else if comp.Role != "" && comp.Team == "" {
		for _, role := range snapshot.Roles {
			if role.ID.String() == comp.Role {
				profiles = []protocol.RoleProfile{role}
				roles = singleRoleSessionSnapshot(session, role)
				teamLeadModel = sessionRoleConfigFallback(session, role.ID)
				break
			}
		}
	}
	inheritComposer := !namedTeam && comp.Role == ""
	for _, role := range profiles {
		comp.MemberModels[role.ID.String()] = memberChoiceWithTeam(comp, role, teamModels, teamLeadModel, roles, models, inheritComposer)
	}
}

// sessionRoleConfigFallback exposes a single-role session's actual running
// model (such as a Group-dispatched task resolved from Team.MemberModels or
// Team Lead inheritance) as an un-overridden fallback for display when the Bot
// itself has no standalone Role.Model configured.
func sessionRoleConfigFallback(session protocol.Session, roleID protocol.RoleID) *protocol.RoleModel {
	if session.Config.Provider == (protocol.ProviderID{}) || session.Config.Model == "" {
		return nil
	}
	if session.Roles.SelectedRole != roleID && !(len(session.Roles.Profiles) == 1 && session.Roles.Profiles[0].ID == roleID) {
		return nil
	}
	m := &protocol.RoleModel{
		Provider: session.Config.Provider,
		Model:    session.Config.Model,
	}
	if session.Config.Effort != (protocol.Effort{}) {
		effort := session.Config.Effort
		m.Effort = &effort
	}
	if len(session.Config.Features) > 0 {
		features := maps.Clone(session.Config.Features)
		m.Features = &features
	}
	return m
}

// singleRoleSessionSnapshot drops a stale session override that still matches
// the role's previous frozen default after the catalog role has changed.
func singleRoleSessionSnapshot(session protocol.Session, catalogRole protocol.RoleProfile) protocol.RoleSnapshot {
	roles := session.Roles
	if len(roles.Profiles) != 1 || roles.Profiles[0].ID != catalogRole.ID || roles.Profiles[0].Model == nil || catalogRole.Revision == roles.Profiles[0].Revision {
		return roles
	}
	if override, ok := roles.Models[catalogRole.ID]; ok && reflect.DeepEqual(override, *roles.Profiles[0].Model) {
		cleaned := maps.Clone(roles.Models)
		delete(cleaned, catalogRole.ID)
		roles.Models = cleaned
	}
	return roles
}

func (r *Runtime) validRoleModel(m *protocol.RoleModel) bool {
	if m == nil || m.Provider == (protocol.ProviderID{}) || m.Model == "" {
		return false
	}
	_, _, ok := r.composerModel(modelKey(m.Provider, m.Model))
	return ok
}

func (r *Runtime) resolvedRoleModelForComposer(session protocol.Session, hasSession bool, role protocol.RoleProfile, comp *composer.State) bool {
	if r.validRoleModel(role.Model) {
		return true
	}
	if comp != nil {
		if m := comp.MemberModels[role.ID.String()]; m != nil && m.Model != "" {
			if _, _, ok := r.composerModel(m.Model); ok {
				return true
			}
		}
	}
	if hasSession {
		if m, ok := session.Roles.Models[role.ID]; ok && r.validRoleModel(&m) {
			return true
		}
		if role.Model != nil {
			return false
		}
		if r.validRoleModel(&protocol.RoleModel{Provider: session.Config.Provider, Model: session.Config.Model}) &&
			(session.Roles.SelectedRole == role.ID || (len(session.Roles.Profiles) == 1 && session.Roles.Profiles[0].ID == role.ID)) {
			return true
		}
	}
	return false
}

func (r *Runtime) resolvedTeamModelForComposer(session protocol.Session, hasSession bool, tm protocol.TeamProfile, roles []protocol.RoleProfile) bool {
	leadModel := teamLeadRoleModel(tm, roles)
	if r.validRoleModel(leadModel) {
		return true
	}
	if hasSession && isFixedRosterSession(session) && session.Roles.Team != nil && session.Roles.Team.ID == tm.ID && leadModel != nil {
		// Fixed-roster Team sessions resolve the Team Lead's configured model
		// at submit time; a stale Lead model cannot be worked around by
		// session.Config and must surface the Team configuration notice.
		return false
	}
	if hasSession && r.validRoleModel(&protocol.RoleModel{Provider: session.Config.Provider, Model: session.Config.Model}) &&
		session.Roles.Team != nil && session.Roles.Team.ID == tm.ID {
		return true
	}
	return false
}

// composerRecipientModelIssue reports whether the currently selected Bot or
// named Team in an ordinary conversation lacks a bound model (or lead model)
// and therefore must block sending with an actionable notice.
func (r *Runtime) composerRecipientModelIssue(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State, ctx *composer.Context) (bool, *composer.TrayNotice) {
	if ctx.FixedRecipient.Role != "" || ctx.FixedRecipient.Team != "" {
		return false, nil
	}
	var session protocol.Session
	var hasSession bool
	if cv != nil {
		session, hasSession = r.session(cv.ID)
	}
	snapshot := r.snapshot()
	if comp.Role != "" && comp.Team == "" {
		for _, role := range snapshot.Roles {
			if role.ID.String() != comp.Role {
				continue
			}
			if r.resolvedRoleModelForComposer(session, hasSession, role, comp) {
				return false, nil
			}
			notice := &composer.TrayNotice{
				Text:    i18n.T(c, "composer_notice_bot_no_model"),
				Warning: true, ModelHint: true,
			}
			if ctx.EditRole != nil {
				roleID := comp.Role
				notice.ActionLabel = i18n.T(c, "composer_select_model")
				notice.OnAction = func() { ctx.EditRole(roleID) }
			}
			return true, notice
		}
		return false, nil
	}
	if comp.Team != "" && comp.Team != defaultTeamID {
		for _, tm := range snapshot.Teams {
			if tm.ID.String() != comp.Team {
				continue
			}
			if r.resolvedTeamModelForComposer(session, hasSession, tm, snapshot.Roles) {
				return false, nil
			}
			notice := &composer.TrayNotice{
				Text:    i18n.T(c, "composer_notice_team_no_model"),
				Warning: true, ModelHint: true,
			}
			if ctx.EditTeam != nil {
				teamID := comp.Team
				notice.ActionLabel = i18n.T(c, "composer_select_model")
				notice.OnAction = func() { ctx.EditTeam(teamID) }
			}
			return true, notice
		}
	}
	return false, nil
}

func selectedMemberModels(comp *composer.State, models []composer.Model, roles protocol.RoleSnapshot) (map[protocol.RoleID]protocol.RoleModel, error) {
	result := map[protocol.RoleID]protocol.RoleModel{}
	if comp.Team == "" && comp.Role == "" {
		return result, nil
	}
	for _, role := range roles.Profiles {
		choice := comp.MemberModels[role.ID.String()]
		if choice == nil || !choice.Overridden {
			continue
		}
		model, err := composerMemberModel(choice, models)
		if err != nil {
			return nil, err
		}
		if model != nil {
			previous := role.Model
			if override, exists := roles.Models[role.ID]; exists {
				previous = &override
			}
			base := memberChoice(comp, role, roles, models)
			if previous != nil && choice.Model == base.Model && choice.Effort == base.Effort {
				model.Effort = previous.Effort
			}
			if previous != nil && previous.Features != nil && choice.Model == base.Model && maps.Equal(choice.Features, base.Features) {
				model.Features = previous.Features
			}
			result[role.ID] = *model
		}
	}
	return result, nil
}

// withComposerTeam serializes exact team writes before admitting user input.
func (r *Runtime) withComposerTeam(session protocol.Session, comp *composer.State, done func(protocol.Session), failed func()) {
	r.withComposerTeamAttempt(session, comp, false, done, failed)
}

func (r *Runtime) withComposerTeamAttempt(session protocol.Session, comp *composer.State, retried bool, done func(protocol.Session), failed func()) {
	if r.teams == nil || delegated(session) {
		if !delegated(session) {
			done(session)
		} else {
			r.discardUnsubmitted(session.ID.String())
			failed()
		}
		return
	}
	id := session.ID.String()
	state := r.teams.composers[id]
	if state == nil {
		for key, draft := range r.teams.composers {
			if draft.composer == comp {
				state = draft
				delete(r.teams.composers, key)
				break
			}
		}
		if state == nil {
			state = &teamComposer{composer: comp, revision: session.Revision}
		}
		r.teams.composers[id] = state
	}
	if state.saving {
		state.waiters = append(state.waiters, r.afterComposerSave(id, func(current protocol.Session) {
			r.withComposerTeam(current, comp, done, failed)
		}, failed))
		return
	}
	if session.Archived || isFixedRosterSession(session) {
		state.observed = composerTeamKey(comp)
		state.revision = session.Revision
		done(session)
		return
	}
	directoryRoleSession := isDirectoryRoleSession(session)
	if directoryRoleSession && state.pending != nil && state.pending.Kind == "set_session_team" {
		state.pending = nil
	}
	var command protocol.Command
	var err error
	if state.pending != nil {
		command = *state.pending
	} else if !directoryRoleSession && (state.selecting || selectedTeam(session.Roles) != comp.Team || selectedRole(session.Roles) != comp.Role) {
		command, err = r.teamSelectionCommand(session, comp)
	} else {
		models, modelErr := selectedMemberModels(comp, r.models(), session.Roles)
		if modelErr != nil {
			r.enqueue(func(c *ui.Context) {
				if !r.failUnsubmitted(c, id, modelErr) {
					r.report(c, modelErr, "session_changed")
				}
				failed()
			})
			return
		}
		// Preserve the frozen roster while changing a member's override in place.
		for _, role := range session.Roles.Profiles {
			before, beforeOK := session.Roles.Models[role.ID]
			after, afterOK := models[role.ID]
			if beforeOK != afterOK || beforeOK && !reflect.DeepEqual(before, after) {
				var value *protocol.RoleModel
				if afterOK {
					copy := after
					value = &copy
				}
				command = protocol.Command{Kind: "set_session_member_model", Data: protocol.CommandSetSessionMemberModelPayload{Session: session.ID, ExpectedRevision: session.Revision, Role: role.ID, Model: value}}
				break
			}
		}
	}
	if err != nil {
		if faultCode(err) == protocol.ErrorCodeNotFound {
			r.reconcileNotFoundTeamSelection(id, comp, state, false)
		}
		r.enqueue(func(c *ui.Context) {
			if !r.failUnsubmitted(c, id, err) {
				r.report(c, err, "session_changed")
			}
			failed()
		})
		return
	}
	if command.Kind == "" {
		state.observed = composerTeamKey(comp)
		state.revision = session.Revision
		done(session)
		return
	}
	if state.pending == nil {
		state.baseConfig = session.Config
	}
	state.saving = true
	r.executeScoped("session-team/"+id, command, func(c *ui.Context, out protocol.Output, err error) {
		state.saving = false
		if teamOutcome(err) == kit.Uncertain {
			state.pending = &command
		} else {
			state.pending = nil
		}
		if err == nil {
			updated, valid := detail[protocol.Session](out.Data)
			if !valid || updated.ID != session.ID || updated.Revision == 0 {
				err = fileActionFault(protocol.ErrorCodeOutcomeUnknown, "session team result is unavailable")
				state.pending = &command
			} else {
				if current, exists := r.session(id); !exists || updated.Revision > current.Revision {
					r.admittedSessions[id] = updated
				}
				state.selecting = false
				state.selection = nil
			}
		}
		waiters := state.waiters
		state.waiters = nil
		if err != nil {
			if !retried && state.pending == nil && faultCode(err) == protocol.ErrorCodeRevisionConflict {
				current, exists := r.session(id)
				teamRefreshed := false
				if state.selection != nil {
					found := false
					for _, tm := range r.snapshot().Teams {
						if tm.ID == state.selection.ID {
							found = true
							if state.selection.Revision == nil || *state.selection.Revision != tm.Revision {
								rev := tm.Revision
								state.selection = &protocol.TeamSelection{ID: tm.ID, Revision: &rev}
								teamRefreshed = true
							}
							break
						}
					}
					if !found {
						state.selection = nil
					}
				}
				if exists && (current.Revision > session.Revision || teamRefreshed) {
					state.waiters = append(waiters, state.waiters...)
					r.withComposerTeamAttempt(current, comp, true, done, failed)
					return
				}
			}
			if state.pending == nil {
				state.selecting = false
				state.selection = nil
			}
			// Reconcile stale deleted team/role selection on ErrorCodeNotFound
			// so subsequent sends do not loop on the missing catalog entry.
			if faultCode(err) == protocol.ErrorCodeNotFound && command.Kind == "set_session_team" {
				r.reconcileNotFoundTeamSelection(id, comp, state, true)
			}
			if !r.failUnsubmitted(c, id, err) {
				r.report(c, err, "session_changed")
			}
			failed()
			for _, waiter := range waiters {
				waiter(false)
			}
			return
		}
		current, _ := r.session(id)
		effort := ""
		if chosen := comp.Chosen(r.models()); chosen.Reasoning {
			effort = comp.EffortName(nil, chosen)
		}
		if config, _, err := r.composerConfig(comp, composer.Message{Model: comp.Model, Effort: effort, Features: comp.Features, Mode: comp.Mode, Permission: comp.Permission}); err == nil {
			r.applyComposer(comp, composerConfigAfterTeam(state.baseConfig, config, current.Config))
			baseline, _ := json.Marshal(current.Config)
			r.composerObserved[id] = string(baseline)
			delete(r.composerObservedConfig, id)
			r.composerRevisions[id] = current.Revision
		}
		r.project()
		r.withComposerTeam(current, comp, done, failed)
		for _, waiter := range waiters {
			waiter(true)
		}
	})
}

func (r *Runtime) reconcileNotFoundTeamSelection(id string, comp *composer.State, state *teamComposer, fromServer bool) {
	state.selecting = false
	state.selection = nil
	snap := r.snapshot()
	hasTeam := func(tid string) bool {
		if tid == "" || tid == defaultTeamID {
			return true
		}
		for _, tm := range snap.Teams {
			if tm.ID.String() == tid {
				return true
			}
		}
		return false
	}
	hasRole := func(rid string) bool {
		if rid == "" {
			return true
		}
		for _, rl := range snap.Roles {
			if rl.ID.String() == rid {
				return true
			}
		}
		return false
	}
	current, exists := r.session(id)
	changed := false
	if !hasTeam(comp.Team) || (fromServer && comp.Team != "" && comp.Team != defaultTeamID) {
		fallback := ""
		if exists {
			candidate := selectedTeam(current.Roles)
			if candidate != comp.Team && hasTeam(candidate) {
				fallback = candidate
			}
		}
		if comp.Team != fallback {
			comp.Team = fallback
			changed = true
		}
	}
	if !hasRole(comp.Role) || (fromServer && comp.Role != "") {
		fallback := ""
		if exists {
			candidate := selectedRole(current.Roles)
			if candidate != comp.Role && hasRole(candidate) {
				fallback = candidate
			}
		}
		if comp.Role != fallback {
			comp.Role = fallback
			changed = true
		}
	}
	if changed {
		state.observed = composerTeamKey(comp)
		r.project()
	}
}

func composerMemberModel(choice *composer.MemberModel, models []composer.Model) (*protocol.RoleModel, error) {
	if choice == nil {
		return nil, nil
	}
	state := composer.New(choice.Model)
	state.Effort = choice.Effort
	effort := ""
	if chosen := state.Chosen(models); chosen.Reasoning {
		effort = state.EffortName(nil, chosen)
	}
	model, err := modelDraft(choice.Model, effort, nil)
	if model != nil && !choice.InheritFeatures {
		features := maps.Clone(choice.Features)
		model.Features = &features
	}
	return model, err
}

func (r *Runtime) saveRoleModel(roleID string, choice *composer.MemberModel) {
	if r.teams == nil || choice == nil || roleID == "" {
		return
	}
	snapshot := r.snapshot()
	var target *protocol.RoleProfile
	for i := range snapshot.Roles {
		if snapshot.Roles[i].ID.String() == roleID {
			copy := snapshot.Roles[i]
			target = &copy
			break
		}
	}
	if target == nil || target.Source != nil {
		return
	}
	if !choice.Overridden {
		target.Model = nil
	} else {
		model, err := composerMemberModel(choice, r.models())
		if err != nil {
			r.enqueue(func(c *ui.Context) { r.report(c, err, "teams_role_invalid") })
			return
		}
		target.Model = model
	}
	command := protocol.Command{Kind: "put_role", Data: protocol.CommandPutRolePayload{Role: *target, ExpectedRevision: target.Revision}}
	r.executeScoped("composer-role-model/"+roleID, command, func(c *ui.Context, output protocol.Output, err error) {
		if err != nil {
			r.report(c, err, "teams_role_conflict")
			return
		}
		r.applyTeamOutput(output)
		r.requestUpdate(c)
	})
}

func (r *Runtime) saveTeamMemberModel(teamID, roleID string, choice *composer.MemberModel) {
	if r.teams == nil || choice == nil || teamID == "" || teamID == defaultTeamID || roleID == "" {
		return
	}
	rid, err := protocol.ParseRoleID(roleID)
	if err != nil {
		return
	}
	snapshot := r.snapshot()
	var target *protocol.TeamProfile
	for i := range snapshot.Teams {
		if snapshot.Teams[i].ID.String() == teamID {
			copy := snapshot.Teams[i]
			target = &copy
			break
		}
	}
	if target == nil || target.Source != nil {
		return
	}
	updated := maps.Clone(target.MemberModels)
	if !choice.Overridden {
		delete(updated, rid)
		if len(updated) == 0 {
			updated = nil
		}
	} else {
		model, err := composerMemberModel(choice, r.models())
		if err != nil {
			r.enqueue(func(c *ui.Context) { r.report(c, err, "team_invalid") })
			return
		}
		if model != nil {
			if updated == nil {
				updated = map[protocol.RoleID]protocol.RoleModel{}
			}
			updated[rid] = *model
		}
	}
	target.MemberModels = updated
	command := protocol.Command{Kind: "put_team", Data: protocol.CommandPutTeamPayload{Team: *target, ExpectedRevision: target.Revision}}
	r.executeScoped("composer-team-model/"+teamID+"/"+roleID, command, func(c *ui.Context, output protocol.Output, err error) {
		if err != nil {
			r.report(c, err, "team_conflict")
			return
		}
		r.applyTeamOutput(output)
		r.requestUpdate(c)
	})
}

// groupMemberMentions follows the same coordinator-led team as directory admission.
func (r *Runtime) groupMemberMentions(session protocol.Session, draft *viewapi.ConversationDraft) bool {
	if isDefaultDirectoryTeamSession(session) || draft != nil && draft.DefaultTeam {
		return true
	}
	var id protocol.TeamID
	if isDirectoryTeamSession(session) {
		id = session.Roles.Team.ID
	} else if draft != nil && draft.Association != nil && draft.Association.RequestedDirectory == "team" {
		id = draft.Team
	}
	if id == (protocol.TeamID{}) {
		return false
	}
	for _, team := range r.snapshot().Teams {
		if team.ID == id {
			return team.Lead != nil
		}
	}
	return false
}

func isDirectoryTeamSession(session protocol.Session) bool {
	return session.Project == nil &&
		session.Association != nil &&
		session.Association.Members == nil &&
		session.Association.Channel == nil &&
		session.Roles.Team != nil &&
		session.Association.ID == session.Roles.Team.ID.String()
}

func isDirectoryRoleSession(session protocol.Session) bool {
	if session.Project != nil || session.Association == nil || session.Association.Members != nil || session.Association.Channel != nil {
		return false
	}
	if session.Association.IsDirectoryDiscussion() {
		return session.Association.Directory == "role"
	}
	return protocol.IsNativeDiscussionNamespace(session.Association.Namespace) &&
		session.Roles.Team == nil &&
		len(session.Roles.Profiles) == 1 &&
		session.Association.ID == session.Roles.Profiles[0].ID.String()
}

func isDefaultDirectoryTeamSession(session protocol.Session) bool {
	if session.Project != nil || session.Association == nil || session.Association.Members != nil || session.Association.Channel != nil ||
		session.Association.ID != "default" || session.Roles.Team != nil {
		return false
	}
	if session.Association.IsDirectoryDiscussion() {
		return session.Association.Directory == "team"
	}
	return protocol.IsNativeDiscussionNamespace(session.Association.Namespace) &&
		session.Roles.Execution == protocol.ConversationExecutionTeam
}

// isFixedRosterSession reports whether the Node rejects set_session_team and
// set_session_member_model on this session because its contact or named group
// chat determines the roster.
func isFixedRosterSession(session protocol.Session) bool {
	if isDirectoryTeamSession(session) || isDefaultDirectoryTeamSession(session) {
		return true
	}
	if session.Association == nil {
		return false
	}
	if session.Association.Kind == protocol.NamedGroupChatAssociationKind {
		return true
	}
	return session.Association.IsDirectoryDiscussion() && session.Association.Directory != "role"
}

func (r *Runtime) composerExecution(comp *composer.State) (protocol.CommandSetSessionExecutionPayload, error) {
	value := protocol.CommandSetSessionExecutionPayload{Execution: protocol.ConversationExecutionTeam, Models: map[protocol.RoleID]protocol.RoleModel{}}
	if comp.Role != "" && comp.Team == "" {
		snapshot := r.snapshot()
		for _, role := range snapshot.Roles {
			if role.ID.String() == comp.Role {
				value.Role = &protocol.RoleReference{ID: role.ID, Revision: role.Revision}
				roles := protocol.DefaultRoleSnapshot()
				roles.Profiles = []protocol.RoleProfile{role}
				models, err := selectedMemberModels(comp, r.models(), roles)
				if err != nil {
					return value, err
				}
				value.Models = models
				return value, nil
			}
		}
		return value, fileActionFault(protocol.ErrorCodeNotFound, "selected role is unavailable")
	}
	if comp.Team == "" {
		value.Execution = protocol.ConversationExecutionModel
		return value, nil
	}
	snapshot := r.snapshot()
	roles := protocol.DefaultRoleSnapshot()
	roles.Profiles = snapshot.Roles
	if comp.Team != defaultTeamID {
		id, err := protocol.ParseTeamID(comp.Team)
		if err != nil {
			return value, err
		}
		for _, team := range snapshot.Teams {
			if team.ID == id {
				revision := team.Revision
				value.Team = &protocol.TeamSelection{ID: id, Revision: &revision}
				roles.Profiles = nil
				for _, role := range snapshot.Roles {
					if slices.Contains(team.Members, role.ID) {
						roles.Profiles = append(roles.Profiles, role)
					}
				}
				break
			}
		}
		if value.Team == nil {
			return value, fileActionFault(protocol.ErrorCodeNotFound, "selected team is unavailable")
		}
	}
	models, err := selectedMemberModels(comp, r.models(), roles)
	if err != nil {
		return value, err
	}
	value.Models = models
	return value, nil
}

func (r *Runtime) teamSelectionCommand(session protocol.Session, comp *composer.State) (protocol.Command, error) {
	value, err := r.composerExecution(comp)
	if err != nil {
		return protocol.Command{}, err
	}
	value.Session, value.ExpectedRevision = session.ID, session.Revision
	if r.teams != nil {
		if state := r.teams.composers[session.ID.String()]; state != nil && state.selection != nil && state.selection.ID.String() == comp.Team {
			value.Team = state.selection
		}
	}

	return protocol.Command{Kind: "set_session_team", Data: value}, nil
}

type recipientScope struct {
	members *protocol.GroupChatMembers
	group   bool
	team    string
	role    protocol.RoleID
}

func mentionScope(s protocol.Session, exists bool, selected string, draft *viewapi.ConversationDraft) recipientScope {
	if exists {
		if isDirectoryTeamSession(s) {
			return recipientScope{team: s.Roles.Team.ID.String()}
		}
		if isDefaultDirectoryTeamSession(s) {
			return recipientScope{team: defaultTeamID}
		}
		if s.Association.IsGroupChat() && s.Project == nil && s.Delegation == nil && s.Config.Resource == nil && s.Config.Assistant == nil {
			return recipientScope{group: true, members: s.Association.Members}
		}
		if s.Project == nil && s.Delegation == nil && s.Config.Resource == nil && s.Config.Assistant == nil {
			if draft != nil && draft.Project == (protocol.ProjectID{}) {
				if draft.DefaultTeam {
					return recipientScope{team: defaultTeamID}
				}
				if draft.Team != (protocol.TeamID{}) {
					return recipientScope{team: draft.Team.String()}
				}
				if draft.Role != (protocol.RoleID{}) {
					return recipientScope{role: draft.Role}
				}
			}
		}
		if s.Project != nil && s.Delegation == nil && s.Config.Resource == nil && s.Config.Assistant == nil && s.Roles.Execution == protocol.ConversationExecutionTeam {
			if s.Roles.Team != nil {
				return recipientScope{team: s.Roles.Team.ID.String()}
			}
			if s.Roles.SelectedRole == (protocol.RoleID{}) && (selected == "" || selected == defaultTeamID) {
				return recipientScope{team: defaultTeamID}
			}
		}
		return recipientScope{}
	}
	scope := recipientScope{team: selected}
	if draft != nil {
		scope.role = draft.Role
		if draft.DefaultTeam {
			scope.team = defaultTeamID
		} else if draft.Team != (protocol.TeamID{}) {
			scope.team = draft.Team.String()
		}
		scope.group = draft.Association.IsGroupChat() && draft.Project == (protocol.ProjectID{}) && draft.Role == (protocol.RoleID{}) && draft.Team == (protocol.TeamID{}) && !draft.DefaultTeam
		if scope.group {
			scope.members = draft.Association.Members
		}
	}
	return scope
}

func groupTeamReferences(teams []protocol.TeamProfile, roles []protocol.RoleProfile, members *protocol.GroupChatMembers) []composer.Reference {
	rows := make([]composer.Reference, 0, len(teams))
	for _, team := range teams {
		if !members.AllowsTeam(team.ID) {
			continue
		}
		ref := protocol.TeamReference{ID: team.ID, Revision: team.Revision}
		encoded, _ := json.Marshal(ref)
		rows = append(rows, composer.Reference{ID: team.ID.String(), Kind: composer.TeamReference, Label: team.Name, Description: team.Description, Alias: team.Key, Icon: icons.Users, Members: memberAvatars(roles, team.Members), Insert: string(encoded)})
	}
	return rows
}

func (r *Runtime) teamReferences(cv *viewmodel.Conversation, scope recipientScope) []composer.Reference {
	var agents []composer.Reference
	snapshot := r.snapshot()
	var roles []protocol.RoleProfile
	if scope.group {
		roles = snapshot.Roles
	} else if scope.role != (protocol.RoleID{}) {
		for i, role := range snapshot.Roles {
			if role.ID == scope.role {
				roles = snapshot.Roles[i : i+1]
				break
			}
		}
		if len(roles) == 0 {
			if s, ok := r.session(cv.ID); ok {
				roles = s.Roles.Profiles
			}
		}
	} else if scope.team == defaultTeamID {
		roles = snapshot.Roles
	} else if scope.team != "" {
		foundTeam := false
		for _, team := range snapshot.Teams {
			if team.ID.String() != scope.team {
				continue
			}
			foundTeam = true
			for _, role := range snapshot.Roles {
				if slices.Contains(team.Members, role.ID) {
					roles = append(roles, role)
				}
			}
			break
		}
		if !foundTeam {
			if s, ok := r.session(cv.ID); ok {
				roles = s.Roles.Profiles
			}
		}
	} else if s, ok := r.session(cv.ID); ok {
		roles = s.Roles.Profiles
	}
	for _, role := range roles {
		if !scope.members.AllowsRole(role.ID) {
			continue
		}
		encoded, _ := json.Marshal(protocol.RoleReference{ID: role.ID, Revision: role.Revision})
		agents = append(agents, composer.Reference{ID: role.ID.String(), Kind: composer.Agent, Label: role.Name, Description: role.Description, Alias: role.Key, Icon: icons.Bot, Avatar: roleAvatar(role.Appearance), Insert: string(encoded)})
	}
	rows := []composer.Reference{}
	if len(agents) > 0 {
		rows = append(rows, composer.Reference{ID: "agents", Kind: composer.Page, Label: "reference_agents", Description: "reference_agents_description", Key: true, Alias: "agents", Group: "reference_group_context", Icon: icons.Bot, Children: agents})
	}
	rows = append(rows, r.pluginReferences()...)
	return rows
}
