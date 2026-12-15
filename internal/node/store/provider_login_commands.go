package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func StartSessionProvider(ctx context.Context, db *sql.Conn, draft protocol.ConversationStart) (protocol.ProviderID, error) {
	if err := bindDirectoryDraft(ctx, db, &draft); err != nil {
		return protocol.ProviderID{}, err
	}
	if err := prepareStartAssociation(&draft); err != nil {
		return protocol.ProviderID{}, err
	}
	if draft.Association.IsDirectoryDiscussion() {
		if _, err := prepareContactStart(ctx, db, &draft, false); err != nil {
			return protocol.ProviderID{}, err
		}
	}
	if draft.Association != nil && draft.Association.Members != nil {
		if err := validateAgentInput(draft.Message); err != nil {
			return protocol.ProviderID{}, err
		}
	}
	config, err := startSessionConfig(ctx, db, draft)
	if err != nil {
		return protocol.ProviderID{}, err
	}
	roles := protocol.DefaultRoleSnapshot()
	if draft.Team != nil {
		roles.Team = &protocol.TeamReference{ID: draft.Team.ID}
	}
	if len(draft.Models) > 0 {
		roles.Models = draft.Models
	}
	return TaskInputProvider(ctx, db, protocol.Session{Config: config, Project: draft.Project, Association: draft.Association, Roles: roles}, draft.Message)
}

// TaskInputProvider resolves the recipient's provider for native command login
// preflight. Turn admission rechecks the recipient against the same catalogue.
func TaskInputProvider(ctx context.Context, db *sql.Conn, session protocol.Session, input protocol.ConversationInput) (protocol.ProviderID, error) {
	filtered, err := contactMessage(ctx, db, session.Association, input)
	if err != nil {
		return protocol.ProviderID{}, err
	}
	var recipient inputRecipient
	if allowMultiAgentRecipients(session) && !slices.ContainsFunc(filtered.References, func(ref protocol.ConversationReference) bool {
		return ref.Target.Kind == "team"
	}) {
		if _, err = readInputRoles(filtered); err != nil {
			return protocol.ProviderID{}, err
		}
	} else {
		recipient, err = readInputRecipient(filtered)
		if err != nil {
			return protocol.ProviderID{}, err
		}
	}
	if err = checkGroupChatRecipient(session, recipient); err != nil {
		return protocol.ProviderID{}, err
	}
	selection := recipient.teamSelection()
	if selection == nil {
		if session.Association.IsDirectoryDiscussion() {
			if session.Association.Directory == DirectoryRole {
				if roleID, err := protocol.ParseRoleID(session.Association.ID); err == nil {
					if override, ok := session.Roles.Models[roleID]; ok {
						return override.Provider, nil
					}
					role, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", roleID.String())
					if err != nil {
						return protocol.ProviderID{}, err
					}
					if role != nil && role.Model != nil {
						return role.Model.Provider, nil
					}
				}
				return session.Config.Provider, nil
			}
			if isDefaultTeamDirectory(session.Association) {
				if recipient.role.Revision != 0 {
					role, err := readSelectedRole(ctx, db, recipient.role)
					if err != nil {
						return protocol.ProviderID{}, err
					}
					if role.Model != nil {
						return role.Model.Provider, nil
					}
				}
				return session.Config.Provider, nil
			}
			if session.Association.Directory == DirectoryTeam {
				team, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", session.Association.ID)
				if err != nil {
					return protocol.ProviderID{}, err
				}
				if team != nil && team.Lead != nil {
					speakerID := *team.Lead
					if recipient.role.Revision != 0 {
						speakerID = recipient.role.ID
					}
					resolved, err := resolveTeamMemberModel(ctx, db, team, speakerID, nil)
					if err != nil {
						return protocol.ProviderID{}, err
					}
					if isValidRoleModel(resolved) {
						return resolved.Provider, nil
					}
				}
				return session.Config.Provider, nil
			}
		}
		teamBot := session.Project == nil && session.Association.IsSailryBotDiscussionFor(session.Config.Silent) &&
			!session.Association.IsGroupChat() &&
			(strings.HasPrefix(session.Association.ID, "team:") || session.Association.Kind == protocol.ProjectLeadAssociationKind && session.Roles.Team != nil)
		if (session.Association.IsGroupChat() || teamBot) && recipient.role.Revision != 0 {
			if override, ok := session.Roles.Models[recipient.role.ID]; ok {
				return override.Provider, nil
			}
			role, err := readSelectedRole(ctx, db, recipient.role)
			if err != nil {
				return protocol.ProviderID{}, err
			}
			if role.Model != nil {
				return role.Model.Provider, nil
			}
		}
		if provider, ok, err := selectedRoleSessionProvider(ctx, db, session); err != nil {
			return protocol.ProviderID{}, err
		} else if ok {
			return provider, nil
		}
		return session.Config.Provider, nil
	}
	if !session.Association.IsGroupChat() {
		return protocol.ProviderID{}, fault(protocol.ErrorCodePermissionDenied, "team recipients require a native group chat")
	}
	config, err := configureSessionTeam(ctx, db, session.Config, selection)
	return config.Provider, err
}

func startSessionConfig(ctx context.Context, db *sql.Conn, draft protocol.ConversationStart) (protocol.SessionConfig, error) {
	config := draft.Config
	if draft.UseExplicitConfig && config == nil {
		return protocol.SessionConfig{}, invalid("the selected configuration is required")
	}
	if config == nil {
		defaults, err := ReadDefaults(ctx, db)
		if err != nil {
			return protocol.SessionConfig{}, err
		}
		config = defaults.Config
	}
	if config == nil {
		fallback, err := fallbackStartModel(ctx, db, draft)
		if err != nil {
			return protocol.SessionConfig{}, err
		}
		if fallback != nil {
			base := protocol.DefaultSessionConfig()
			base.Mode = protocol.WorkModeCode
			base.Permission = protocol.PermissionAsk
			resolved, err := startModelConfig(ctx, db, base, *fallback)
			if err != nil {
				return protocol.SessionConfig{}, err
			}
			config = &resolved
		}
	}
	if config == nil {
		return protocol.SessionConfig{}, protocol.NewConfigurationFault(protocol.ConfigurationDefaultsMissing, "Node model defaults are not configured")
	}
	if draft.Association != nil && draft.Association.Members != nil && !draft.Association.IsSailryBotDiscussionFor(draft.Silent) && (config.Resource != nil || config.Assistant != nil) {
		return protocol.SessionConfig{}, invalid("named group chat cannot use a connection or assistant scope")
	}
	selected := *config
	if !draft.UseExplicitConfig && (selected.Provider == (protocol.ProviderID{}) || selected.Model == "") {
		wantMode, wantPerm := selected.Mode, selected.Permission
		defaults, err := ReadDefaults(ctx, db)
		if err != nil {
			return protocol.SessionConfig{}, err
		}
		if defaults.Config != nil && defaults.Config.Provider != (protocol.ProviderID{}) && defaults.Config.Model != "" {
			selected = *defaults.Config
		} else {
			fallback, err := fallbackStartModel(ctx, db, draft)
			if err != nil {
				return protocol.SessionConfig{}, err
			}
			if fallback != nil {
				resolved, err := startModelConfig(ctx, db, selected, *fallback)
				if err != nil {
					return protocol.SessionConfig{}, err
				}
				selected = resolved
			}
		}
		if wantMode != "" {
			selected.Mode = wantMode
		}
		if wantPerm != "" {
			selected.Permission = wantPerm
		}
	}
	if selected.Mode == "" {
		selected.Mode = protocol.WorkModeCode
	}
	if selected.Permission == "" {
		selected.Permission = protocol.PermissionAsk
	}
	if !draft.UseExplicitConfig && draft.Role != nil && draft.Role.ID != (protocol.RoleID{}) {
		if role, rerr := readSelectedRole(ctx, db, *draft.Role); rerr == nil && role != nil {
			if role.ReadOnly {
				selected.Mode = protocol.WorkModePlan
			}
			selection := role.Model
			if override, ok := draft.Models[role.ID]; ok && isValidRoleModel(&override) {
				cp := override
				selection = &cp
			}
			if isValidRoleModel(selection) {
				if cfg, cerr := startModelConfig(ctx, db, selected, *selection); cerr == nil {
					selected = cfg
				}
			}
		}
	}
	if draft.Project == nil && draft.Association.IsSailryBotDiscussionFor(draft.Silent) {
		if draft.Config != nil && config.Assistant != nil {
			return protocol.SessionConfig{}, fault(protocol.ErrorCodePermissionDenied, "a Bot discussion cannot bind a plugin assistant")
		}
		selected = discussionConfig(selected)
	}
	if draft.Execution == protocol.ConversationExecutionTeam && !draft.UseExplicitConfig {
		if draft.Model != nil {
			return protocol.SessionConfig{}, invalid("a model selection requires model execution")
		}
		return configureSessionTeam(ctx, db, selected, draft.Team)
	}
	if draft.Model != nil {
		return startModelConfig(ctx, db, selected, *draft.Model)
	}
	return selected, nil
}

// startModelConfig applies a start's model selection over its resolved
// configuration with the provider's current captured channel.
func startModelConfig(ctx context.Context, db *sql.Conn, base protocol.SessionConfig, selection protocol.RoleModel) (protocol.SessionConfig, error) {
	saved, err := currentProvider(ctx, db, selection.Provider, nil)
	if err != nil {
		return protocol.SessionConfig{}, err
	}
	provider, err := CaptureProvider(ctx, db, *saved.Provider)
	if err != nil {
		return protocol.SessionConfig{}, err
	}
	return roleModelConfig(base, provider, selection)
}

func fallbackStartModel(ctx context.Context, db *sql.Conn, draft protocol.ConversationStart) (*protocol.RoleModel, error) {
	if draft.Model != nil && draft.Model.Provider != (protocol.ProviderID{}) && draft.Model.Model != "" {
		return draft.Model, nil
	}
	if draft.Execution != protocol.ConversationExecutionTeam || draft.UseExplicitConfig {
		return nil, nil
	}
	if draft.Team != nil {
		team, err := readSelectedTeam(ctx, db, *draft.Team)
		if err != nil {
			return nil, err
		}
		if leadModel, err := resolveTeamLeadModel(ctx, db, *team, nil); err != nil {
			return nil, err
		} else if isValidRoleModel(leadModel) {
			return leadModel, nil
		}
		for _, roleID := range team.Members {
			if override, ok := team.MemberModels[roleID]; ok && isValidRoleModel(&override) {
				cp := override
				return &cp, nil
			}
			role, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", roleID.String())
			if err != nil || role == nil {
				continue
			}
			if isValidRoleModel(role.Model) {
				return role.Model, nil
			}
		}
		return nil, nil
	}
	if draft.Role != nil {
		if override, ok := draft.Models[draft.Role.ID]; ok && isValidRoleModel(&override) {
			cp := override
			return &cp, nil
		}
		role, err := readSelectedRole(ctx, db, *draft.Role)
		if err != nil {
			return nil, err
		}
		if role.Model != nil && role.Model.Provider != (protocol.ProviderID{}) && role.Model.Model != "" {
			return role.Model, nil
		}
	}
	return nil, nil
}

func PluginTransactionProviders(ctx context.Context, db *sql.Conn, request protocol.Request) ([]protocol.ProviderID, error) {
	if request.Plugin == nil {
		return nil, fault(protocol.ErrorCodePermissionDenied, "plugin transaction requires captured provenance")
	}
	input, err := providerPayload[protocol.CommandPluginTransactionPayload](request.Command)
	if err != nil || len(input.Operations) == 0 || len(input.Operations) > 64 {
		return nil, invalid("plugin transaction must contain 1 to 64 operations")
	}
	info, err := ReadPluginVersion(ctx, db, request.Plugin.Package)
	if err != nil {
		return nil, err
	}
	info.Summary.Enabled = true
	providers, seen := []protocol.ProviderID{}, map[protocol.ProviderID]bool{}
	for _, operation := range input.Operations {
		command, err := pluginTransactionCommand(operation, request.Plugin.Package)
		if err != nil {
			return nil, err
		}
		var session protocol.SessionID
		switch value := command.Data.(type) {
		case *protocol.CommandSubmitTurnPayload:
			session = value.Session
		case *protocol.CommandContinueTurnPayload:
			session = value.Session
		default:
			continue
		}
		// Only operations that need a provider are authorized in this read
		// phase. Other operations may depend on earlier writes in the atomic
		// transaction, which checks each command immediately before executing it.
		nested := request
		nested.Command = command
		if err := CheckPluginRequest(ctx, db, nested, info); err != nil {
			return nil, err
		}
		current, err := ReadSession(ctx, db, session)
		if err != nil {
			return nil, err
		}
		if provider := current.Config.Provider; !seen[provider] {
			providers, seen[provider] = append(providers, provider), true
		}
	}
	return providers, nil
}
