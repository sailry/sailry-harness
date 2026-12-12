package store

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"math"
	"reflect"
	"slices"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const frozenRoleRecipientMessage = "select one role from the frozen session roster"

type inputRecipient struct {
	team protocol.TeamReference
	role protocol.RoleReference
}

func (recipient inputRecipient) teamSelection() *protocol.TeamSelection {
	if recipient.team.Revision == 0 {
		return nil
	}
	return &protocol.TeamSelection{ID: recipient.team.ID, Revision: &recipient.team.Revision}
}

func readInputRecipient(input protocol.ConversationInput) (inputRecipient, error) {
	var recipient inputRecipient
	for _, reference := range input.References {
		kind := reference.Target.Kind
		if kind != "team" && kind != "agent" {
			continue
		}
		if recipient != (inputRecipient{}) {
			if kind == "agent" && recipient.role.Revision != 0 {
				return inputRecipient{}, invalid(frozenRoleRecipientMessage)
			}
			return inputRecipient{}, invalid("select at most one agent or team recipient")
		}
		if kind == "team" {
			team, ok := protocol.DataAs[protocol.TeamReference](reference.Target.Data)
			if !ok || team.ID == (protocol.TeamID{}) || team.Revision == 0 || team.Revision > math.MaxInt64 {
				return inputRecipient{}, invalid("team recipient requires a team ID and revision")
			}
			recipient.team = team
		} else {
			role, ok := protocol.DataAs[protocol.RoleReference](reference.Target.Data)
			if !ok || role.ID == (protocol.RoleID{}) || role.Revision == 0 || role.Revision > math.MaxInt64 {
				return inputRecipient{}, invalid("agent recipient requires a role ID and revision")
			}
			recipient.role = role
		}
	}
	return recipient, nil
}

func readInputRoles(input protocol.ConversationInput) ([]protocol.RoleReference, error) {
	var roles []protocol.RoleReference
	seen := map[protocol.RoleID]bool{}
	for _, reference := range input.References {
		if reference.Target.Kind != "agent" {
			continue
		}
		role, ok := protocol.DataAs[protocol.RoleReference](reference.Target.Data)
		if !ok || role.ID == (protocol.RoleID{}) || role.Revision == 0 || role.Revision > math.MaxInt64 {
			return nil, invalid("agent recipient requires a role ID and revision")
		}
		if seen[role.ID] {
			return nil, invalid("references require distinct targets and bounded labels")
		}
		seen[role.ID] = true
		roles = append(roles, role)
	}
	return roles, nil
}

func allowMultiAgentRecipients(session protocol.Session) bool {
	return session.Delegation == nil &&
		!DiscussionOnly(session) && !IsTeamBotDiscussion(session) && !session.Association.IsDirectoryDiscussion()
}

// refreshProjectTeamRoles keeps an existing project session's team roster in
// sync with newly added or updated team members in the catalog, while keeping
// frozen rosters intact when an explicit older revision is referenced or the
// team was deleted.
func refreshProjectTeamRoles(ctx context.Context, db *sql.Conn, node protocol.NodeID, session *protocol.Session, input protocol.ConversationInput, plugin bool) error {
	if !allowMultiAgentRecipients(*session) || session.Profile != nil || session.Roles.Execution != protocol.ConversationExecutionTeam {
		return nil
	}
	if explicit, err := hasSessionExplicitRoles(ctx, db, session.ID); err != nil {
		return err
	} else if explicit {
		return nil
	}
	addressed, err := readInputRoles(input)
	if err != nil {
		return err
	}
	allInFrozen := true
	requiredRoles := make(map[protocol.RoleID]bool, len(addressed)+1)
	for _, ref := range addressed {
		requiredRoles[ref.ID] = true
		if !slices.ContainsFunc(session.Roles.Profiles, func(profile protocol.RoleProfile) bool {
			return profile.ID == ref.ID && profile.Revision == ref.Revision
		}) {
			allInFrozen = false
		}
	}
	if session.Roles.Team != nil {
		// If the message explicitly addresses role revisions that are already
		// present in the frozen snapshot, keep the frozen snapshot so callers
		// pinning an older revision continue to match.
		if len(addressed) > 0 && allInFrozen {
			return nil
		}
		team, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", session.Roles.Team.ID.String())
		if err != nil {
			if len(addressed) == 0 {
				return nil
			}
			return err
		}
		if team == nil {
			return nil
		}
		if team.Lead != nil {
			requiredRoles[*team.Lead] = true
		}
		var prevInherited *protocol.RoleModel
		if team.Lead != nil {
			if m, ok := session.Roles.Models[*team.Lead]; ok && isValidRoleModel(&m) {
				copyModel := m
				prevInherited = &copyModel
			} else if idx := slices.IndexFunc(session.Roles.Profiles, func(p protocol.RoleProfile) bool { return p.ID == *team.Lead }); idx >= 0 && isValidRoleModel(session.Roles.Profiles[idx].Model) {
				copyModel := *session.Roles.Profiles[idx].Model
				prevInherited = &copyModel
			}
		} else if session.Config.Provider != (protocol.ProviderID{}) && session.Config.Model != "" {
			prevInherited = &protocol.RoleModel{Provider: session.Config.Provider, Model: session.Config.Model}
		}
		frozenProfileHasModel := make(map[protocol.RoleID]bool, len(session.Roles.Profiles))
		for _, p := range session.Roles.Profiles {
			if isValidRoleModel(p.Model) {
				frozenProfileHasModel[p.ID] = true
			}
		}
		var filteredModels map[protocol.RoleID]protocol.RoleModel
		for id, m := range session.Roles.Models {
			if !slices.Contains(team.Members, id) {
				continue
			}
			if _, hasCatalog := team.MemberModels[id]; hasCatalog {
				continue
			}
			if prevInherited != nil && !frozenProfileHasModel[id] && m.Provider == prevInherited.Provider && m.Model == prevInherited.Model {
				continue
			}
			if filteredModels == nil {
				filteredModels = map[protocol.RoleID]protocol.RoleModel{}
			}
			filteredModels[id] = m
		}
		refreshed, err := captureSessionRoles(ctx, db, node, protocol.ConversationExecutionTeam, &protocol.TeamSelection{ID: session.Roles.Team.ID}, filteredModels, requiredRoles)
		if err != nil {
			if len(addressed) == 0 {
				// Best-effort refresh for unaddressed turns: never block normal chat
				// if an unused team member's provider or model is misconfigured.
				return nil
			}
			var f *protocol.Fault
			if errors.As(err, &f) && f.Code == protocol.ErrorCodeNotFound {
				return nil
			}
			return err
		}
		session.Roles = refreshed
		return nil
	}
	if session.Project != nil && !plugin && session.Roles.SelectedRole == (protocol.RoleID{}) && len(addressed) > 0 && !allInFrozen {
		catalogRoles, err := ReadRoles(ctx, db)
		if err != nil {
			return err
		}
		catalogIDs := make(map[protocol.RoleID]bool, len(catalogRoles))
		for _, r := range catalogRoles {
			catalogIDs[r.ID] = true
		}
		var filteredModels map[protocol.RoleID]protocol.RoleModel
		for id, m := range session.Roles.Models {
			if !catalogIDs[id] {
				continue
			}
			if filteredModels == nil {
				filteredModels = map[protocol.RoleID]protocol.RoleModel{}
			}
			filteredModels[id] = m
		}
		refreshed, err := captureSessionRoles(ctx, db, node, protocol.ConversationExecutionTeam, nil, filteredModels, requiredRoles)
		if err != nil {
			return err
		}
		session.Roles = refreshed
	}
	return nil
}

func rejectAddressedGuidance(message protocol.ConversationInput) error {
	for _, reference := range message.References {
		if reference.Target.Kind == "team" || reference.Target.Kind == "agent" {
			return fault(protocol.ErrorCodePermissionDenied, "an agent or team recipient requires a separate turn and cannot guide a running turn")
		}
	}
	return nil
}

// captureTaskSettings routes a group chat recipient on an independent turn.
// Neither the selected lead nor the scoped roster changes the session defaults.
func captureTaskSettings(ctx context.Context, db *sql.Conn, node protocol.NodeID, request protocol.Request, session protocol.Session, input protocol.ConversationInput) (turnSettings, error) {
	var directoryGroupLead bool
	var directoryTeamHasModel bool
	if session.Association.IsDirectoryDiscussion() {
		if session.Project != nil || session.Delegation != nil || request.Plugin != nil {
			return turnSettings{}, fault(protocol.ErrorCodePermissionDenied, "a contact discussion requires its owner's private turn")
		}
		target, name, _, err := contactSelection(ctx, db, session.Association)
		if err != nil {
			return turnSettings{}, err
		}
		input, err = contactMessage(ctx, db, session.Association, input)
		if err != nil {
			return turnSettings{}, err
		}
		if target.Role != nil {
			var previousRole *protocol.RoleProfile
			if len(session.Roles.Profiles) == 1 && session.Roles.Profiles[0].ID == target.Role.ID {
				prev := session.Roles.Profiles[0]
				previousRole = &prev
			}
			// Earlier Desktop builds wrote the Bot's default role.Model into
			// session.Roles.Models as a session override. If the Bot's catalog
			// profile has since changed and the stored override matches the old
			// frozen default, drop the stale override before SelectSessionRoles
			// so completeRoleSnapshot does not fail on removed/disabled old
			// providers or capture stale providers.
			if previousRole != nil && previousRole.Model != nil && target.Role.Revision != previousRole.Revision {
				if override, ok := session.Roles.Models[target.Role.ID]; ok && reflect.DeepEqual(override, *previousRole.Model) {
					models := maps.Clone(session.Roles.Models)
					delete(models, target.Role.ID)
					session.Roles.Models = models
				}
			}
			session.Roles, err = SelectSessionRoles(ctx, db, node, session.Roles, []protocol.RoleReference{*target.Role})
			if err != nil {
				return turnSettings{}, err
			}
			session.Roles.SelectedRole = target.Role.ID
			session.Roles.Team = nil
			role := session.Roles.Profiles[0]
			if _, overridden := session.Roles.Models[role.ID]; overridden || role.Model != nil {
				if hasRemoteModelCapture(session, node) {
					return turnSettings{}, fault(protocol.ErrorCodeNotConfigured, "new turns require a model channel configured on this Node")
				}
				session.Profile = nil
				directoryTeamHasModel = true
			}
			session.Config, _, err = groupRoleConfig(session.Config, session.Roles, role)
			if err != nil {
				return turnSettings{}, err
			}
			session.Roles.ReplySpeaker = name
		} else {
			teamProfile, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", target.Team.ID.String())
			if err != nil {
				return turnSettings{}, err
			}
			if teamProfile != nil && teamProfile.Lead != nil {
				directoryGroupLead = true
				speakerID := *teamProfile.Lead
				recipient, err := readInputRecipient(input)
				if err != nil {
					return turnSettings{}, err
				}
				if recipient.role.Revision != 0 {
					speakerID = recipient.role.ID
				}
				if !slices.Contains(teamProfile.Members, speakerID) {
					return turnSettings{}, fault(protocol.ErrorCodePermissionDenied, "the selected group member is not available")
				}
				session.Roles, err = CaptureGroupSpeakerRoles(ctx, db, node, target.Team, teamProfile.MemberModels, speakerID)
				if err != nil {
					return turnSettings{}, err
				}
				var matched *protocol.RoleProfile
				for i := range session.Roles.Profiles {
					role := &session.Roles.Profiles[i]
					if role.ID == speakerID {
						matched = role
						break
					}
				}
				if matched == nil {
					return turnSettings{}, fault(protocol.ErrorCodePermissionDenied, "the selected group member is not available")
				}
				if recipient.role.Revision != 0 && matched.Revision != recipient.role.Revision {
					return turnSettings{}, invalid(frozenRoleRecipientMessage)
				}
				if _, overridden := session.Roles.Models[matched.ID]; overridden || matched.Model != nil {
					if hasRemoteModelCapture(session, node) {
						return turnSettings{}, fault(protocol.ErrorCodeNotConfigured, "new turns require a model channel configured on this Node")
					}
					session.Profile = nil
					directoryTeamHasModel = true
				}
				session.Config, _, err = groupRoleConfig(session.Config, session.Roles, *matched)
				if err != nil {
					return turnSettings{}, err
				}
				session.Roles.SelectedRole = matched.ID
				session.Roles.ReplySpeaker = matched.Name
			} else {
				session.Roles, err = CaptureSessionRoles(ctx, db, node, protocol.ConversationExecutionTeam, target.Team, nil)
				if err != nil {
					return turnSettings{}, err
				}
				if updatedCfg, cerr := configureSessionTeam(ctx, db, session.Config, target.Team); cerr != nil {
					return turnSettings{}, cerr
				} else if updatedCfg.Provider != session.Config.Provider || updatedCfg.Model != session.Config.Model ||
					updatedCfg.Effort != session.Config.Effort || !maps.Equal(updatedCfg.Features, session.Config.Features) {
					if hasRemoteModelCapture(session, node) {
						return turnSettings{}, fault(protocol.ErrorCodeNotConfigured, "new turns require a model channel configured on this Node")
					}
					session.Profile = nil
					session.Config = updatedCfg
					directoryTeamHasModel = true
				}
				session.Roles.SelectedRole = protocol.RoleID{}
				session.Roles.ReplySpeaker = name
			}
		}
	}
	var recipient inputRecipient
	var err error
	if allowMultiAgentRecipients(session) {
		hasTeamRef := slices.ContainsFunc(input.References, func(ref protocol.ConversationReference) bool {
			return ref.Target.Kind == "team"
		})
		if hasTeamRef {
			recipient, err = readInputRecipient(input)
			if err != nil {
				return turnSettings{}, err
			}
		} else {
			if _, err = readInputRoles(input); err != nil {
				return turnSettings{}, err
			}
			if err = refreshProjectTeamRoles(ctx, db, node, &session, input, request.Plugin != nil); err != nil {
				return turnSettings{}, err
			}
		}
	} else {
		recipient, err = readInputRecipient(input)
		if err != nil {
			return turnSettings{}, err
		}
	}
	group := session.Association.IsGroupChat() && DiscussionOnly(session)
	teamBot := IsTeamBotDiscussion(session)
	bot := session.IsSailryBotDiscussion()
	selection := recipient.teamSelection()
	addressed := recipient != (inputRecipient{})
	if (selection != nil && !group) || ((group || teamBot) && addressed && request.Plugin != nil) {
		return turnSettings{}, fault(protocol.ErrorCodePermissionDenied, "team and group chat recipients require a native group chat controller")
	}
	if group {
		if err = checkGroupChatRecipient(session, recipient); err != nil {
			return turnSettings{}, err
		}
	}
	var team *protocol.TeamReference
	var speaker string
	if selection != nil {
		team = &recipient.team
		if hasRemoteModelCapture(session, node) {
			return turnSettings{}, fault(protocol.ErrorCodeNotConfigured, "new turns require a model channel configured on this Node")
		}
		session.Roles, err = CaptureSessionRoles(ctx, db, node, protocol.ConversationExecutionTeam, selection, nil)
		if err != nil {
			return turnSettings{}, err
		}
		session.Config, err = configureSessionTeam(ctx, db, session.Config, selection)
		if err != nil {
			return turnSettings{}, err
		}
		// The team lead selects a model from the local Node catalogue rather
		// than from a provider snapshot retained by the session.
		session.Profile = nil
		selected, err := readSelectedTeam(ctx, db, *selection)
		if err != nil {
			return turnSettings{}, err
		}
		speaker = selected.Name
	} else if group && recipient.role.Revision != 0 {
		session.Roles, err = SelectSessionRoles(ctx, db, node, protocol.DefaultRoleSnapshot(), []protocol.RoleReference{recipient.role})
		if err != nil {
			return turnSettings{}, err
		}
		role := session.Roles.Profiles[0]
		if role.Model != nil {
			if hasRemoteModelCapture(session, node) {
				return turnSettings{}, fault(protocol.ErrorCodeNotConfigured, "new turns require a model channel configured on this Node")
			}
			session.Profile = nil
		}
		session.Config, _, err = groupRoleConfig(session.Config, session.Roles, role)
		if err != nil {
			return turnSettings{}, err
		}
		speaker = role.Name
	} else if teamBot && recipient.role.Revision != 0 {
		// Addressing a member of this team Bot's frozen roster lets that role
		// reply directly in this turn without changing the session's team identity.
		var matched *protocol.RoleProfile
		for i := range session.Roles.Profiles {
			role := &session.Roles.Profiles[i]
			if role.ID == recipient.role.ID && role.Revision == recipient.role.Revision {
				matched = role
				break
			}
		}
		if matched == nil {
			return turnSettings{}, invalid(frozenRoleRecipientMessage)
		}
		if _, overridden := session.Roles.Models[matched.ID]; overridden || matched.Model != nil {
			if hasRemoteModelCapture(session, node) {
				return turnSettings{}, fault(protocol.ErrorCodeNotConfigured, "new turns require a model channel configured on this Node")
			}
			session.Profile = nil
		}
		session.Config, _, err = groupRoleConfig(session.Config, session.Roles, *matched)
		if err != nil {
			return turnSettings{}, err
		}
		speaker = matched.Name
	}
	var plugins []protocol.PluginReference
	if group || bot {
		plugins = []protocol.PluginReference{}
	}
	if err = validateAgentReferences(ctx, db, session, input, plugins, team); err != nil {
		return turnSettings{}, err
	}
	settings, err := captureTurnSettings(ctx, db, node, session, protocol.ConversationRunKindTask)
	if err == nil && session.Association.IsDirectoryDiscussion() {
		settings.turn.Roles.ReplySpeaker = session.Roles.ReplySpeaker
		if directoryTeamHasModel || session.Association.Directory == DirectoryRole || directoryGroupLead {
			settings.configOverride, err = encode(settings.turn.Config)
		}
	}
	if err == nil && (group || teamBot) && addressed {
		settings.turn.Roles.ReplySpeaker = speaker
		if bot {
			settings.turn.Config = botTurnConfig(settings.turn.Config, session.Association, settings.turn.Roles)
		}
		settings.configOverride, err = encode(settings.turn.Config)
	}
	return settings, err
}

// refreshSelectedRoleSession refreshes an existing single-role session (such as
// a project task session bound to a Bot) against the current Role catalog when
// the Role profile or its source group's member-model override has changed.
// Directory discussions already refresh their contact in captureTaskSettings.
func refreshSelectedRoleSession(ctx context.Context, db *sql.Conn, node protocol.NodeID, session *protocol.Session) (bool, error) {
	if session.Profile != nil || session.Delegation != nil || session.Association.IsDirectoryDiscussion() ||
		session.Roles.Execution != protocol.ConversationExecutionTeam || session.Roles.Team != nil || session.Roles.SelectedRole == (protocol.RoleID{}) {
		return false, nil
	}
	roleID := session.Roles.SelectedRole
	latest, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", roleID.String())
	if err != nil {
		return false, err
	}
	if latest == nil {
		// Role was removed from the catalog; keep the session's frozen snapshot.
		return false, nil
	}
	var previousRole *protocol.RoleProfile
	if len(session.Roles.Profiles) == 1 && session.Roles.Profiles[0].ID == roleID {
		prev := session.Roles.Profiles[0]
		previousRole = &prev
	}
	if previousRole != nil && previousRole.Model != nil && latest.Revision != previousRole.Revision {
		if override, ok := session.Roles.Models[roleID]; ok && reflect.DeepEqual(override, *previousRole.Model) {
			models := maps.Clone(session.Roles.Models)
			delete(models, roleID)
			session.Roles.Models = models
		}
	}
	var sourceTeam *protocol.TeamProfile
	if session.Project != nil {
		if user, uerr := CurrentUser(ctx, db); uerr == nil {
			if work, werr := readProjectTaskWorkForSession(ctx, db, user.ID, session.ID); werr == nil && work != nil && work.SourceGroup != nil {
				if team, terr := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", work.SourceGroup.String()); terr == nil && team != nil {
					sourceTeam = team
				}
			}
		}
	}
	_, hasSessionOverride := session.Roles.Models[roleID]
	roleUpdated := previousRole == nil || latest.Revision != previousRole.Revision
	var resolvedGroupCfg *protocol.SessionConfig
	groupChanged := false
	if !hasSessionOverride && sourceTeam != nil {
		if desired, derr := resolveTeamMemberModel(ctx, db, sourceTeam, roleID, []protocol.RoleProfile{*latest}); derr == nil && isValidRoleModel(desired) {
			if provider, perr := listedRoleProvider(ctx, db, desired.Provider); perr == nil {
				if nextCfg, rerr := roleModelConfig(session.Config, provider, *desired); rerr == nil {
					if latest.ReadOnly {
						nextCfg.Mode = protocol.WorkModePlan
					}
					resolvedGroupCfg = &nextCfg
					groupChanged = session.Config.Provider != nextCfg.Provider ||
						session.Config.Model != nextCfg.Model ||
						session.Config.Effort != nextCfg.Effort ||
						!maps.Equal(session.Config.Features, nextCfg.Features)
				}
			}
		}
	}
	if !roleUpdated && !groupChanged {
		return false, nil
	}
	roles, err := SelectSessionRoles(ctx, db, node, session.Roles, []protocol.RoleReference{{ID: latest.ID, Revision: latest.Revision}})
	if err != nil {
		return false, err
	}
	roles.SelectedRole = latest.ID
	roles.Team = nil
	session.Roles = roles
	role := session.Roles.Profiles[0]
	if !hasSessionOverride && resolvedGroupCfg != nil {
		session.Config = *resolvedGroupCfg
		return true, nil
	}
	cfg, _, err := groupRoleConfig(session.Config, session.Roles, role)
	if err != nil {
		return false, err
	}
	session.Config = cfg
	return true, nil
}

// selectedRoleSessionProvider mirrors refreshSelectedRoleSession for login
// preflight so changing a Role's model checks credentials for the new provider.
func selectedRoleSessionProvider(ctx context.Context, db *sql.Conn, session protocol.Session) (protocol.ProviderID, bool, error) {
	if session.Profile != nil || session.Delegation != nil || session.Association.IsDirectoryDiscussion() ||
		session.Roles.Execution != protocol.ConversationExecutionTeam || session.Roles.Team != nil || session.Roles.SelectedRole == (protocol.RoleID{}) {
		return protocol.ProviderID{}, false, nil
	}
	roleID := session.Roles.SelectedRole
	latest, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", roleID.String())
	if err != nil || latest == nil {
		return protocol.ProviderID{}, false, err
	}
	var previousRole *protocol.RoleProfile
	if len(session.Roles.Profiles) == 1 && session.Roles.Profiles[0].ID == roleID {
		prev := session.Roles.Profiles[0]
		previousRole = &prev
	}
	override, hasSessionOverride := session.Roles.Models[roleID]
	if hasSessionOverride && previousRole != nil && previousRole.Model != nil && latest.Revision != previousRole.Revision && reflect.DeepEqual(override, *previousRole.Model) {
		hasSessionOverride = false
	}
	if hasSessionOverride {
		return override.Provider, true, nil
	}
	if session.Project != nil {
		if user, uerr := CurrentUser(ctx, db); uerr == nil {
			if work, werr := readProjectTaskWorkForSession(ctx, db, user.ID, session.ID); werr == nil && work != nil && work.SourceGroup != nil {
				if team, terr := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", work.SourceGroup.String()); terr == nil && team != nil {
					if resolved, rerr := resolveTeamMemberModel(ctx, db, team, roleID, []protocol.RoleProfile{*latest}); rerr == nil && isValidRoleModel(resolved) {
						return resolved.Provider, true, nil
					}
				}
			}
		}
	}
	if previousRole == nil || latest.Revision != previousRole.Revision {
		if latest.Model != nil {
			return latest.Model.Provider, true, nil
		}
	}
	return protocol.ProviderID{}, false, nil
}

// resolveStatisticsSessionConfig returns the effective provider/model for an
// idle session's compaction budget when its Bot or group lead catalog model has
// changed since the session revision was recorded.
func resolveStatisticsSessionConfig(ctx context.Context, db *sql.Conn, session protocol.Session) protocol.SessionConfig {
	cfg := session.Config
	if session.Profile != nil || session.Delegation != nil {
		return cfg
	}
	if session.Association.IsDirectoryDiscussion() {
		switch session.Association.Directory {
		case DirectoryRole:
			roleID, err := protocol.ParseRoleID(session.Association.ID)
			if err != nil {
				return cfg
			}
			latest, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", roleID.String())
			if err != nil || latest == nil {
				return cfg
			}
			override, hasOverride := session.Roles.Models[roleID]
			if hasOverride && len(session.Roles.Profiles) == 1 && session.Roles.Profiles[0].ID == roleID &&
				session.Roles.Profiles[0].Model != nil && latest.Revision != session.Roles.Profiles[0].Revision &&
				reflect.DeepEqual(override, *session.Roles.Profiles[0].Model) {
				hasOverride = false
			}
			if hasOverride {
				cfg.Provider, cfg.Model = override.Provider, override.Model
				return cfg
			}
			if latest.Model != nil {
				cfg.Provider, cfg.Model = latest.Model.Provider, latest.Model.Model
			}
			return cfg
		case DirectoryTeam:
			if session.Association.ID == DefaultTeamContactID {
				if cfg.Model == "" {
					if roles, err := ReadRoles(ctx, db); err == nil {
						for _, role := range roles {
							if isValidRoleModel(role.Model) {
								cfg.Provider, cfg.Model = role.Model.Provider, role.Model.Model
								break
							}
						}
					}
				}
				return cfg
			}
			team, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", session.Association.ID)
			if err != nil || team == nil {
				return cfg
			}
			if leadModel, err := resolveTeamLeadModel(ctx, db, *team, nil); err == nil && leadModel != nil {
				cfg.Provider, cfg.Model = leadModel.Provider, leadModel.Model
			}
			return cfg
		}
		return cfg
	}
	if session.Roles.Execution == protocol.ConversationExecutionTeam && session.Roles.Team == nil && session.Roles.SelectedRole != (protocol.RoleID{}) {
		roleID := session.Roles.SelectedRole
		latest, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", roleID.String())
		if err != nil || latest == nil {
			return cfg
		}
		var previousRole *protocol.RoleProfile
		if len(session.Roles.Profiles) == 1 && session.Roles.Profiles[0].ID == roleID {
			prev := session.Roles.Profiles[0]
			previousRole = &prev
		}
		override, hasOverride := session.Roles.Models[roleID]
		if hasOverride && previousRole != nil && previousRole.Model != nil && latest.Revision != previousRole.Revision && reflect.DeepEqual(override, *previousRole.Model) {
			hasOverride = false
		}
		if hasOverride {
			cfg.Provider, cfg.Model = override.Provider, override.Model
			return cfg
		}
		if session.Project != nil {
			if user, uerr := CurrentUser(ctx, db); uerr == nil {
				if work, werr := readProjectTaskWorkForSession(ctx, db, user.ID, session.ID); werr == nil && work != nil && work.SourceGroup != nil {
					if team, terr := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", work.SourceGroup.String()); terr == nil && team != nil {
						if resolved, rerr := resolveTeamMemberModel(ctx, db, team, roleID, []protocol.RoleProfile{*latest}); rerr == nil && isValidRoleModel(resolved) {
							cfg.Provider, cfg.Model = resolved.Provider, resolved.Model
							return cfg
						}
					}
				}
			}
		}
		if (previousRole == nil || latest.Revision != previousRole.Revision) && latest.Model != nil {
			cfg.Provider, cfg.Model = latest.Model.Provider, latest.Model.Model
		}
	}
	return cfg
}

func groupRoleConfig(config protocol.SessionConfig, roles protocol.RoleSnapshot, role protocol.RoleProfile) (protocol.SessionConfig, *protocol.ConversationProvider, error) {
	if role.ReadOnly {
		config.Mode = protocol.WorkModePlan
	}
	selection := role.Model
	if override, ok := roles.Models[role.ID]; ok {
		selection = &override
	}
	if selection == nil {
		return config, nil, nil
	}
	for _, provider := range roles.Providers {
		if provider.ID == selection.Provider {
			config, err := roleModelConfig(config, provider, *selection)
			return config, &provider, err
		}
	}
	return config, nil, fault(protocol.ErrorCodeNotConfigured, "captured role provider is unavailable")
}

// Group role turns queued by older Nodes captured the recipient and its model
// for an internal child. Bind that frozen recipient directly before claiming
// the turn, without consulting the current role catalog or replaying any call.
func bindLegacyGroupRole(ctx context.Context, db *sql.Conn, queued *protocol.ConversationQueuedMessage) error {
	turn := &queued.Turn
	if turn.Roles.ReplySpeaker != "" {
		return nil
	}
	recipient, err := readInputRecipient(queued.Message)
	if err != nil || recipient.role.Revision == 0 {
		return err
	}
	for _, role := range turn.Roles.Profiles {
		if role.ID != recipient.role.ID || role.Revision != recipient.role.Revision {
			continue
		}
		config, provider, err := groupRoleConfig(turn.Config, turn.Roles, role)
		if err != nil {
			return err
		}
		settings, err := readTurnSettings(ctx, db, turn.ID)
		if err != nil {
			return err
		}
		settings.turn.Config, settings.turn.Roles.ReplySpeaker = config, role.Name
		settings.configOverride, err = encode(config)
		if err != nil {
			return err
		}
		if provider != nil {
			captured, err := captureTurnProvider(ctx, db, *provider, config.Model)
			if err != nil {
				return err
			}
			settings.provider, err = encode(captured)
			if err != nil {
				return err
			}
		}
		if err = saveTurnSettings(ctx, db, turn.ID, settings); err != nil {
			return err
		}
		*turn = settings.turn
		return nil
	}
	return invalid(frozenRoleRecipientMessage)
}
