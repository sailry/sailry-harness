package store

import (
	"context"
	"database/sql"
	"slices"
	"sort"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func CaptureSessionRoles(ctx context.Context, db *sql.Conn, node protocol.NodeID, execution protocol.ConversationExecution, team *protocol.TeamSelection, models map[protocol.RoleID]protocol.RoleModel) (protocol.RoleSnapshot, error) {
	value := protocol.DefaultRoleSnapshot()
	value.Execution = execution
	value.Models = models
	if execution == protocol.ConversationExecutionModel {
		if team != nil || len(models) > 0 {
			return value, invalid("model execution cannot select a delegation roster")
		}
		return value, nil
	}
	if execution != protocol.ConversationExecutionTeam {
		return value, invalid("invalid execution selection")
	}
	var err error
	var requiredSpeaker protocol.RoleID
	if team == nil {
		value.Profiles, err = ReadRoles(ctx, db)
	} else {
		selected, e := readSelectedTeam(ctx, db, *team)
		if e != nil {
			return value, e
		}
		if selected.Lead != nil {
			requiredSpeaker = *selected.Lead
		}
		value.Team = &protocol.TeamReference{ID: selected.ID, Revision: selected.Revision}
		value.Instructions = selected.Instructions
		// The squad itself coordinates: its model reads the members'
		// descriptions and delegates.
		for _, id := range selected.Members {
			role, e := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", id.String())
			if e != nil {
				return value, e
			}
			if role == nil {
				return value, fault(protocol.ErrorCodeNotFound, "team role does not exist")
			}
			value.Profiles = append(value.Profiles, *role)
		}
		leadModel, e := resolveTeamLeadModel(ctx, db, *selected, value.Profiles)
		if e != nil {
			return value, e
		}
		effectiveModels := map[protocol.RoleID]protocol.RoleModel{}
		for id, model := range selected.MemberModels {
			if isValidRoleModel(&model) {
				effectiveModels[id] = model
			}
		}
		for id, model := range models {
			if isValidRoleModel(&model) {
				effectiveModels[id] = model
			}
		}
		if leadModel != nil {
			for _, role := range value.Profiles {
				if _, ok := effectiveModels[role.ID]; !ok && !isValidRoleModel(role.Model) {
					effectiveModels[role.ID] = *leadModel
				}
			}
		}
		value.Models = effectiveModels
	}
	if err != nil {
		return value, err
	}
	return completeRoleSnapshotForSpeaker(ctx, db, node, value, requiredSpeaker)
}
func CaptureGroupSpeakerRoles(ctx context.Context, db *sql.Conn, node protocol.NodeID, team *protocol.TeamSelection, models map[protocol.RoleID]protocol.RoleModel, speaker protocol.RoleID) (protocol.RoleSnapshot, error) {
	value := protocol.DefaultRoleSnapshot()
	value.Execution = protocol.ConversationExecutionTeam
	value.SelectedRole = speaker
	if team == nil {
		return value, invalid("group team selection is required")
	}
	selected, err := readSelectedTeam(ctx, db, *team)
	if err != nil {
		return value, err
	}
	value.Team = &protocol.TeamReference{ID: selected.ID, Revision: selected.Revision}
	value.Instructions = selected.Instructions
	for _, id := range selected.Members {
		role, e := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", id.String())
		if e != nil {
			return value, e
		}
		if role == nil {
			return value, fault(protocol.ErrorCodeNotFound, "team role does not exist")
		}
		value.Profiles = append(value.Profiles, *role)
	}
	leadModel, e := resolveTeamLeadModel(ctx, db, *selected, value.Profiles)
	if e != nil {
		return value, e
	}
	effectiveModels := map[protocol.RoleID]protocol.RoleModel{}
	for id, model := range selected.MemberModels {
		if isValidRoleModel(&model) {
			effectiveModels[id] = model
		}
	}
	for id, model := range models {
		if isValidRoleModel(&model) {
			effectiveModels[id] = model
		}
	}
	if leadModel != nil {
		for _, role := range value.Profiles {
			if _, ok := effectiveModels[role.ID]; !ok && !isValidRoleModel(role.Model) {
				effectiveModels[role.ID] = *leadModel
			}
		}
	}
	value.Models = effectiveModels
	return completeRoleSnapshotForSpeaker(ctx, db, node, value, speaker)
}

func completeRoleSnapshot(ctx context.Context, db *sql.Conn, node protocol.NodeID, value protocol.RoleSnapshot) (protocol.RoleSnapshot, error) {
	return completeRoleSnapshotForSpeaker(ctx, db, node, value, protocol.RoleID{})
}

func completeRoleSnapshotForSpeaker(ctx context.Context, db *sql.Conn, node protocol.NodeID, value protocol.RoleSnapshot, speaker protocol.RoleID) (protocol.RoleSnapshot, error) {
	required := map[protocol.ProviderID]bool{}
	optional := map[protocol.ProviderID]bool{}
	ids := map[protocol.RoleID]bool{}
	keys := map[string]bool{}
	for _, role := range value.Profiles {
		if err := ValidateRole(role); err != nil {
			return value, err
		}
		if ids[role.ID] || keys[role.Key] {
			return value, invalid("session roles must have distinct identities and keys")
		}
		ids[role.ID], keys[role.Key] = true, true
		if role.Model != nil {
			if speaker == (protocol.RoleID{}) || role.ID == speaker {
				required[role.Model.Provider] = true
			} else {
				optional[role.Model.Provider] = true
			}
		}
	}
	for id, model := range value.Models {
		if !ids[id] {
			return value, invalid("member model requires a role in the session roster")
		}
		if speaker == (protocol.RoleID{}) || id == speaker {
			required[model.Provider] = true
		} else {
			optional[model.Provider] = true
		}
	}
	captured := value.Providers
	value.Providers = []protocol.ConversationProvider{}
	ordered := []protocol.ProviderID{}
	for id := range required {
		ordered = append(ordered, id)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].String() < ordered[j].String() })
	for _, id := range ordered {
		provider, err := listedRoleProvider(ctx, db, id)
		if err != nil {
			index := slices.IndexFunc(captured, func(p protocol.ConversationProvider) bool { return p.ID == id })
			if index < 0 {
				return value, err
			}
			provider = captured[index]
		}
		provider, err = CaptureProvider(ctx, db, provider)
		if err != nil {
			return value, err
		}
		if provider.Credential != nil {
			if provider.Credential.Node != node {
				return value, fault(protocol.ErrorCodePermissionDenied, "role provider belongs to another Node")
			}
		}
		for _, role := range value.Profiles {
			if role.Model != nil && role.Model.Provider == id && (speaker == (protocol.RoleID{}) || role.ID == speaker) {
				if err = validateRoleModel(provider, *role.Model); err != nil {
					return value, err
				}
			}
		}
		for roleID, model := range value.Models {
			if model.Provider == id && (speaker == (protocol.RoleID{}) || roleID == speaker) {
				if err = validateRoleModel(provider, model); err != nil {
					return value, err
				}
			}
		}
		value.Providers = append(value.Providers, provider)
	}
	if speaker != (protocol.RoleID{}) && len(optional) > 0 {
		optOrdered := []protocol.ProviderID{}
		for id := range optional {
			if !required[id] {
				optOrdered = append(optOrdered, id)
			}
		}
		sort.Slice(optOrdered, func(i, j int) bool { return optOrdered[i].String() < optOrdered[j].String() })
		for _, id := range optOrdered {
			provider, err := listedRoleProvider(ctx, db, id)
			if err != nil {
				index := slices.IndexFunc(captured, func(p protocol.ConversationProvider) bool { return p.ID == id })
				if index < 0 {
					continue
				}
				provider = captured[index]
			}
			provider, err = CaptureProvider(ctx, db, provider)
			if err != nil {
				continue
			}
			if provider.Credential != nil && provider.Credential.Node != node {
				continue
			}
			value.Providers = append(value.Providers, provider)
		}
	}
	return value, nil
}
func SelectSessionRoles(ctx context.Context, db *sql.Conn, node protocol.NodeID, previous protocol.RoleSnapshot, references []protocol.RoleReference) (protocol.RoleSnapshot, error) {
	previous.Execution = protocol.ConversationExecutionTeam
	previous.SelectedRole = protocol.RoleID{}
	previous.Profiles = []protocol.RoleProfile{}
	ids := map[protocol.RoleID]bool{}
	for _, reference := range references {
		if ids[reference.ID] {
			return previous, invalid("session roles must be distinct")
		}
		ids[reference.ID] = true
		role, err := readSelectedRole(ctx, db, reference)
		if err != nil {
			return previous, err
		}
		previous.Profiles = append(previous.Profiles, *role)
	}
	models := map[protocol.RoleID]protocol.RoleModel{}
	for id, model := range previous.Models {
		if ids[id] {
			models[id] = model
		}
	}
	previous.Models = models
	return completeRoleSnapshot(ctx, db, node, previous)
}

func readSelectedRole(ctx context.Context, db *sql.Conn, reference protocol.RoleReference) (*protocol.RoleProfile, error) {
	role, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", reference.ID.String())
	if err != nil {
		return nil, err
	}
	if role == nil {
		return nil, fault(protocol.ErrorCodeNotFound, "role does not exist")
	}
	if err = checkRevision(role.Revision, reference.Revision); err != nil {
		return nil, err
	}
	return role, nil
}
func AssignSessionMemberModel(ctx context.Context, db *sql.Conn, node protocol.NodeID, previous protocol.RoleSnapshot, role protocol.RoleID, model *protocol.RoleModel) (protocol.RoleSnapshot, error) {
	if !slices.ContainsFunc(previous.Profiles, func(p protocol.RoleProfile) bool { return p.ID == role }) {
		return previous, fault(protocol.ErrorCodeNotFound, "role is not in the session roster")
	}
	models := map[protocol.RoleID]protocol.RoleModel{}
	for id, v := range previous.Models {
		models[id] = v
	}
	if model == nil {
		delete(models, role)
	} else {
		models[role] = *model
	}
	previous.Models = models
	return completeRoleSnapshot(ctx, db, node, previous)
}
func RefreshTurnRoles(ctx context.Context, db *sql.Conn, node protocol.NodeID, snapshot *protocol.RoleSnapshot) error {
	for index, provider := range snapshot.Providers {
		if provider.Source != nil && provider.Source.Node != node ||
			provider.Credential != nil && provider.Credential.Node != node {
			return fault(protocol.ErrorCodeNotConfigured, "update role models to use channels configured on this Node")
		}
		captured, err := CaptureProvider(ctx, db, provider)
		if err != nil {
			return err
		}
		snapshot.Providers[index] = captured
	}
	return nil
}
func roleModelConfig(base protocol.SessionConfig, provider protocol.ConversationProvider, selection protocol.RoleModel) (protocol.SessionConfig, error) {
	if err := validateRoleModel(provider, selection); err != nil {
		return base, err
	}
	base.Provider, base.Model, base.Credential = provider.ID, selection.Model, provider.Credential
	for _, model := range provider.Models {
		if model.ID == selection.Model {
			base.Effort = model.DefaultEffort
			break
		}
	}
	if selection.Effort != nil {
		base.Effort = *selection.Effort
	}
	features := base.Features
	if selection.Features != nil {
		features = *selection.Features
	}
	base.Features = map[string]string{}
	for key, value := range features {
		candidate := base
		candidate.Features = map[string]string{key: value}
		if providers.ValidateSelection(provider, candidate) == nil {
			base.Features[key] = value
		}
	}
	return base, nil
}
func sessionTeamCommand(ctx context.Context, db *sql.Conn, node protocol.NodeID, command protocol.Command) (protocol.Output, []protocol.Event, error) {
	var id protocol.SessionID
	var revision uint64
	switch v := command.Data.(type) {
	case *protocol.CommandSetSessionRolesPayload:
		id, revision = v.Session, v.ExpectedRevision
	case *protocol.CommandSetSessionExecutionPayload:
		id, revision = v.Session, v.ExpectedRevision
	case *protocol.CommandSetSessionMemberModelPayload:
		id, revision = v.Session, v.ExpectedRevision
	default:
		return protocol.Output{}, nil, invalid("invalid session team command")
	}
	session, err := checkedSession(ctx, db, id, revision)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if session.Association.IsDirectoryDiscussion() {
		_, isMemberModel := command.Data.(*protocol.CommandSetSessionMemberModelPayload)
		if !isMemberModel || session.Association.Directory != DirectoryRole {
			return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "the contact determines its own conversation roster")
		}
	}
	if session.Association != nil && session.Association.Kind == protocol.NamedGroupChatAssociationKind {
		return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "named group chats select recipients per turn")
	}
	switch v := command.Data.(type) {
	case *protocol.CommandSetSessionRolesPayload:
		session.Roles, err = SelectSessionRoles(ctx, db, node, session.Roles, v.Roles)
	case *protocol.CommandSetSessionMemberModelPayload:
		session.Roles, err = AssignSessionMemberModel(ctx, db, node, session.Roles, v.Role, v.Model)
	case *protocol.CommandSetSessionExecutionPayload:
		if v.Role != nil {
			if v.Execution != protocol.ConversationExecutionTeam || v.Team != nil {
				return protocol.Output{}, nil, invalid("role selection requires team execution without a selected team")
			}
			initial := protocol.DefaultRoleSnapshot()
			initial.Models = v.Models
			session.Roles, err = SelectSessionRoles(ctx, db, node, initial, []protocol.RoleReference{*v.Role})
			if err == nil {
				session.Roles.SelectedRole = v.Role.ID
				if len(session.Roles.Profiles) == 1 {
					session.Config, _, err = groupRoleConfig(session.Config, session.Roles, session.Roles.Profiles[0])
				}
			}
		} else {
			session.Roles, err = CaptureSessionRoles(ctx, db, node, v.Execution, v.Team, v.Models)
			if err == nil && v.Execution == protocol.ConversationExecutionTeam {
				session.Config, err = configureSessionTeam(ctx, db, session.Config, v.Team)
			}
		}
	}
	if err != nil {
		return protocol.Output{}, nil, err
	}
	return reviseSession(ctx, db, session)
}

func readSelectedTeam(ctx context.Context, db *sql.Conn, selection protocol.TeamSelection) (*protocol.TeamProfile, error) {
	team, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", selection.ID.String())
	if err != nil {
		return nil, err
	}
	if team == nil {
		return nil, fault(protocol.ErrorCodeNotFound, "team does not exist")
	}
	if selection.Revision != nil {
		if err = checkRevision(team.Revision, *selection.Revision); err != nil {
			return nil, err
		}
	}
	return team, nil
}

func isValidRoleModel(m *protocol.RoleModel) bool {
	return m != nil && m.Provider != (protocol.ProviderID{}) && strings.TrimSpace(m.Model) != ""
}

// resolveTeamMemberModel resolves the effective model for a Bot using the
// unified precedence chain:
//
//	Team.MemberModels[role] > Role.Model > Team Lead effective model
//
// When team is nil (standalone Bot), it returns Role.Model (or nil).
func resolveTeamMemberModel(ctx context.Context, db *sql.Conn, team *protocol.TeamProfile, roleID protocol.RoleID, profiles []protocol.RoleProfile) (*protocol.RoleModel, error) {
	if team != nil {
		if mm, ok := team.MemberModels[roleID]; ok && isValidRoleModel(&mm) {
			cp := mm
			return &cp, nil
		}
	}
	foundProfile := false
	for i := range profiles {
		if profiles[i].ID == roleID {
			foundProfile = true
			if isValidRoleModel(profiles[i].Model) {
				cp := *profiles[i].Model
				return &cp, nil
			}
			break
		}
	}
	if !foundProfile {
		role, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", roleID.String())
		if err != nil {
			return nil, err
		}
		if role != nil && isValidRoleModel(role.Model) {
			cp := *role.Model
			return &cp, nil
		}
	}
	if team != nil {
		return resolveTeamLeadModel(ctx, db, *team, profiles)
	}
	return nil, nil
}

func resolveTeamLeadModel(ctx context.Context, db *sql.Conn, team protocol.TeamProfile, profiles []protocol.RoleProfile) (*protocol.RoleModel, error) {
	roleModel := func(id protocol.RoleID) (*protocol.RoleModel, error) {
		if mm, ok := team.MemberModels[id]; ok && isValidRoleModel(&mm) {
			copy := mm
			return &copy, nil
		}
		for i := range profiles {
			if profiles[i].ID == id {
				if isValidRoleModel(profiles[i].Model) {
					copy := *profiles[i].Model
					return &copy, nil
				}
				return nil, nil
			}
		}
		role, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", id.String())
		if err != nil {
			return nil, err
		}
		if role != nil && isValidRoleModel(role.Model) {
			copy := *role.Model
			return &copy, nil
		}
		return nil, nil
	}
	if team.Lead != nil {
		if model, err := roleModel(*team.Lead); err != nil || model != nil {
			return model, err
		}
	}
	if isValidRoleModel(team.Model) {
		copy := *team.Model
		return &copy, nil
	}
	if team.Lead == nil && len(team.Members) == 1 {
		if model, err := roleModel(team.Members[0]); err != nil || model != nil {
			return model, err
		}
	}
	return nil, nil
}

func configureSessionTeam(ctx context.Context, db *sql.Conn, config protocol.SessionConfig, selection *protocol.TeamSelection) (protocol.SessionConfig, error) {
	if selection == nil {
		return config, nil
	}
	team, err := readSelectedTeam(ctx, db, *selection)
	if err != nil {
		return config, err
	}
	leadModel, err := resolveTeamLeadModel(ctx, db, *team, nil)
	if err != nil || leadModel == nil {
		return config, err
	}
	provider, err := listedRoleProvider(ctx, db, leadModel.Provider)
	if err != nil {
		return config, err
	}
	return roleModelConfig(config, provider, *leadModel)
}
