package contract

import (
	"math"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type AgentInstruction struct {
	Text     string   `json:"text"`
	AnyTools []string `json:"any_tools"`
}
type AgentInvocation struct {
	User                 protocol.User
	StorageUser          protocol.UserID
	ChildRole            *protocol.RoleProfile
	Hooks                protocol.HooksSettings
	Session              protocol.Session
	Worktree             protocol.Worktree
	Run                  protocol.ConversationRun
	Turn                 protocol.QueuedTurn
	Caller               protocol.NodeID
	Message              protocol.ConversationInput
	Provider             *protocol.ConversationProvider
	Secret               *protocol.Secret
	EffectiveCredential  *protocol.CredentialRef
	AuthorizationFailure *protocol.Fault
	Instructions         []AgentInstruction
	Compaction           CompactionPolicy
	// SkillKeys binds exact catalog names to durable package:skill selections.
	// The engine sets it once before constructing the turn's management tools.
	SkillKeys map[string]string `json:"-"`
	// Media holds the per-purpose model assignments frozen at admission.
	Media MediaCapture
	// Assistant is the declaration frozen by the turn's assistant binding.
	Assistant *protocol.PluginConversationDeclaration
	// ProjectTask is present only for the owner of the dispatched work session.
	ProjectTask *protocol.ProjectTaskWork
	// ConnectionTargets bounds the existing profiles reachable by this turn.
	// A delegated turn starts with its parent's capture, including an empty one.
	ConnectionTargets []protocol.ConnectionResource
	// FullConversationTools is true when the session's DirectoryDiscussion
	// registration opted into the full ordinary conversation toolset.
	FullConversationTools bool
}

// MediaAssignment is one purpose's binding as captured when a turn was admitted.
type MediaAssignment struct {
	// AIRevision pins a registered driver. A stale route never falls back to chat.
	AIRevision *uint64 `json:"ai_revision,omitempty"`
	Model      string  `json:"model"`
	// Provider is absent when the bound model could not run at admission. The
	// purpose then has no model; it never falls back to another one.
	Provider *protocol.ConversationProvider `json:"provider,omitempty"`
}

// MediaCapture holds the assigned purposes only. An absent purpose follows
// the conversation model.
type MediaCapture map[protocol.MediaKind]MediaAssignment

type CompactionPolicy struct {
	Percent    uint8
	UseDefault bool
}

// DefaultMaxAutoCompactionTokens caps percentage-based auto-compaction on
// large-window models (such as 1M-context models) so long-running sessions
// compact at whichever threshold is reached first: the percentage trigger or
// 400k tokens. Explicit per-model CompactionTokens overrides still take effect.
const DefaultMaxAutoCompactionTokens uint64 = 400_000

func (policy CompactionPolicy) WindowTrigger(contextLimit uint32) uint64 {
	trigger := uint64(contextLimit) * uint64(policy.Percent) / 100
	if trigger > 0 && policy.Percent < 100 && trigger > DefaultMaxAutoCompactionTokens {
		return DefaultMaxAutoCompactionTokens
	}
	return trigger
}

// IsLongTask is shared by run publication and the execution policy. A
// discussion may forward a request to a worker without running it itself.
func (inv *AgentInvocation) IsLongTask() bool {
	return inv.Message.LongTask && inv.Provider != nil && inv.Run.Kind == protocol.ConversationRunKindTask &&
		!inv.Run.Notice && inv.Run.Continuation == nil && inv.Session.Delegation == nil &&
		inv.Turn.Config.Mode != protocol.WorkModePlan && !DiscussionOnly(inv.Session)
}

// ExecutingBot returns the captured identity of the actor performing this turn.
// A roster describes candidates. Only a selected actor owns private Bot data.
func (inv *AgentInvocation) ExecutingBot() protocol.RoleID {
	if inv.Session.Delegation != nil {
		if inv.ChildRole != nil {
			return inv.ChildRole.ID
		}
		return protocol.RoleID{}
	}
	if inv.ProjectTask != nil && inv.ProjectTask.Role != nil {
		if role := inv.ProjectTaskRole(); role != nil {
			return role.ID
		}
		return protocol.RoleID{}
	}
	if DiscussionOnly(inv.Session) {
		if role, _ := inv.DiscussionRole(); role != nil {
			return role.ID
		}
		return protocol.RoleID{}
	}
	if inv.Turn.Roles.Team != nil {
		return protocol.RoleID{}
	}
	return inv.Turn.Roles.SelectedRole
}

func (inv *AgentInvocation) ProjectTaskRole() *protocol.RoleProfile {
	if inv.ProjectTask == nil || inv.ProjectTask.Role == nil {
		return nil
	}
	for i := range inv.Turn.Roles.Profiles {
		role := &inv.Turn.Roles.Profiles[i]
		if role.ID == inv.ProjectTask.Role.ID && role.Revision == inv.ProjectTask.Role.Revision {
			return role
		}
	}
	return nil
}

// GroupChatReplyRole returns the addressed or selected member role replying in
// a group chat, team Bot discussion, or coordinator-led group directory.
func (inv *AgentInvocation) GroupChatReplyRole() *protocol.RoleProfile {
	if inv.Run.Kind != protocol.ConversationRunKindTask {
		return nil
	}
	if inv.Session.Association.IsDirectoryDiscussion() && inv.Session.Association.Directory == DirectoryTeam {
		if inv.Turn.Roles.SelectedRole == (protocol.RoleID{}) {
			return nil
		}
		for i := range inv.Turn.Roles.Profiles {
			role := &inv.Turn.Roles.Profiles[i]
			if role.ID == inv.Turn.Roles.SelectedRole {
				return role
			}
		}
		return nil
	}
	if !inv.Session.Association.IsGroupChat() && !IsTeamBotDiscussion(inv.Session) {
		return nil
	}
	selected := inv.AddressedRole()
	if selected != nil {
		for i := range inv.Turn.Roles.Profiles {
			role := &inv.Turn.Roles.Profiles[i]
			if role.ID == selected.ID && role.Revision == selected.Revision && role.Name == inv.Turn.Roles.ReplySpeaker {
				return role
			}
		}
	}
	return nil
}

func (inv *AgentInvocation) DiscussionRole() (*protocol.RoleProfile, bool) {
	if inv.Session.Association.IsGroupChat() {
		return inv.GroupChatReplyRole(), true
	}
	if inv.Session.Association.IsDirectoryDiscussion() && inv.Session.Association.Directory == DirectoryTeam && inv.Turn.Roles.SelectedRole != (protocol.RoleID{}) {
		return inv.GroupChatReplyRole(), true
	}
	if role := inv.GroupChatReplyRole(); role != nil {
		return role, true
	}
	return BotRecipientRosterFor(inv.Session.Association, inv.Session.Config.Silent, inv.Turn.Roles)
}

func (inv *AgentInvocation) AddressedRoles() []protocol.RoleReference {
	roles, err := ReadInputRoles(inv.Message)
	if err != nil {
		return nil
	}
	return roles
}

func (inv *AgentInvocation) AddressedRole() *protocol.RoleReference {
	roles := inv.AddressedRoles()
	if len(roles) == 0 {
		return nil
	}
	return &roles[0]
}

func ReadInputRoles(input protocol.ConversationInput) ([]protocol.RoleReference, error) {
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

// BotRecipientRosterFor resolves a Bot recipient roster, including silent
// internal module discussions when silent is true.
func BotRecipientRosterFor(association *protocol.ConversationAssociation, silent bool, roles protocol.RoleSnapshot) (*protocol.RoleProfile, bool) {
	if !association.IsSailryBotDiscussionFor(silent) || association.IsGroupChat() || association.ID == "sailry" {
		return nil, true
	}
	if association.IsDirectoryDiscussion() {
		if roles.Execution != protocol.ConversationExecutionTeam {
			return nil, false
		}
		if association.Directory == DirectoryRole {
			if roles.Team == nil && len(roles.Profiles) == 1 && roles.Profiles[0].ID.String() == association.ID {
				return &roles.Profiles[0], true
			}
		} else if roles.Team != nil && roles.Team.ID.String() == association.ID {
			// A squad answers as itself, never as one of its members.
			return nil, true
		}
		return nil, false
	}
	if association.Kind == protocol.BotAssociationKind {
		// An owner-created Bot always answers on the model itself.
		return nil, roles.Execution == protocol.ConversationExecutionModel && roles.Team == nil && len(roles.Profiles) == 0
	}
	if association.Kind == protocol.ProjectLeadAssociationKind ||
		(!association.IsSailryBotDiscussion() && silent && association.IsSilentNativeDiscussion() &&
			!strings.HasPrefix(association.ID, "team:") && !strings.HasPrefix(association.ID, "role:")) {
		switch roles.Execution {
		case protocol.ConversationExecutionModel:
			return nil, roles.Team == nil && len(roles.Profiles) == 0
		case protocol.ConversationExecutionTeam:
			if roles.Team != nil {
				return nil, true
			}
			if len(roles.Profiles) == 1 {
				return &roles.Profiles[0], true
			}
			return nil, false
		default:
			return nil, false
		}
	}
	kind, id, _ := strings.Cut(association.ID, ":")
	if roles.Execution != protocol.ConversationExecutionTeam {
		return nil, false
	}
	if kind == "team" {
		return nil, roles.Team != nil && roles.Team.ID.String() == id
	}
	if roles.Team == nil && len(roles.Profiles) == 1 && roles.Profiles[0].ID.String() == id {
		return &roles.Profiles[0], true
	}
	return nil, false
}

// DiscussionOnly retains the existing group policy and also covers native
// Bot conversations that are not group chats. It does not route recipients.
func DiscussionOnly(session protocol.Session) bool {
	if session.Association.IsSailryBotDiscussionFor(session.Config.Silent) {
		return session.IsSailryBotDiscussion()
	}
	return session.Association.IsGroupChat()
}

// IsTeamBotDiscussion reports a projectless Sailry Bot discussion bound to a
// specific team (association ID "team:<id>" or a project lead with a captured
// team roster).
func IsTeamBotDiscussion(session protocol.Session) bool {
	return session.IsSailryBotDiscussion() && !session.Association.IsGroupChat() &&
		(strings.HasPrefix(session.Association.ID, "team:") || session.Association.Kind == protocol.ProjectLeadAssociationKind ||
			(!session.Association.IsSailryBotDiscussion() && session.Config.Silent && session.Association.IsSilentNativeDiscussion())) &&
		session.Roles.Team != nil
}

// GroupChatOperation is the native scoped operation allowlist for discussion.
func GroupChatOperation(operation protocol.ToolOperation) bool {
	return operation == protocol.ToolOperationStartProjectTask || operation == protocol.ToolOperationReadProjectTask ||
		operation == protocol.ToolOperationCreateProjectTodo || operation == protocol.ToolOperationAssignProjectTaskOwner
}
