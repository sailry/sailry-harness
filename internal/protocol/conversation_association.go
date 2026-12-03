// Hand-maintained v1 protocol declarations; keep them consistent with the fixtures and tolerance tests.

package protocol

import (
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
)

// GroupChatAssociationKind identifies an open group chat.
const GroupChatAssociationKind = "group_chat"

// NamedGroupChatAssociationKind identifies a group chat with a member list.
const NamedGroupChatAssociationKind = "named_group_chat"

// ProjectLeadAssociationKind identifies a project's dedicated lead discussion.
const ProjectLeadAssociationKind = "project_lead"

// BotAssociationKind identifies an owner-created Bot's own discussion: ID
// "bot:<32 lowercase hex>". The built-in Bot keeps group_chat "sailry".
const BotAssociationKind = "bot"

// LegacyAssistantAssociationKind identifies legacy native Bot discussions.
const LegacyAssistantAssociationKind = "assistant"

type ConversationAssociation struct {
	Namespace string `json:"namespace"`
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	// RequestedDirectory is a draft hint for a compiled native module. The
	// Node consumes it on admission, so transcripts keep their wire identity.
	RequestedDirectory string `json:"directory,omitempty"`
	// Directory is the verified Node-local scope restored from the session.
	Directory string `json:"-"`
	// Members is required to start a named group chat. Legacy group chats
	// omit it, and an explicit empty list allows no recipients.
	Members *GroupChatMembers `json:"members,omitempty"`
	// Channel optionally binds this conversation to an external messaging room,
	// thread, or issue tracker entity (for example Feishu or GitHub Issues).
	Channel *ExternalRef `json:"channel,omitempty"`
}

// GroupChatMembers selects team and standalone role identities independently.
// Each addressed turn still captures the current revision of its recipient.
type GroupChatMembers struct {
	Teams []TeamID `json:"teams,omitempty"`
	Roles []RoleID `json:"roles,omitempty"`
}

func (value *GroupChatMembers) UnmarshalJSON(data []byte) error { return Decode(data, value) }
func (value *GroupChatMembers) DecodeJSON(decoder *Decoder) error {
	type plain GroupChatMembers
	decoded := plain{}
	if err := decoder.Object(&decoded, nil, true); err != nil {
		return err
	}
	*value = GroupChatMembers(decoded)
	return nil
}

// AllowsTeam reports whether a team can be addressed in the group chat.
func (value *GroupChatMembers) AllowsTeam(id TeamID) bool {
	return value == nil || slices.Contains(value.Teams, id)
}

// AllowsRole reports whether a role can be addressed independently of its teams.
func (value *GroupChatMembers) AllowsRole(id RoleID) bool {
	return value == nil || slices.Contains(value.Roles, id)
}

// IsGroupChat reports whether the association describes an open or named group.
func (value *ConversationAssociation) IsGroupChat() bool {
	return value != nil && (value.Kind == GroupChatAssociationKind || value.Kind == NamedGroupChatAssociationKind)
}

// IsNativeDiscussionNamespace reports whether namespace identifies a native
// product discussion rather than an unset or plugin namespace.
func IsNativeDiscussionNamespace(namespace string) bool {
	return namespace != "" && namespace != "plugin" && !strings.HasPrefix(namespace, "plugin:")
}

// IsDirectoryDiscussion reports whether the Node bound a personal directory
// participant to this native association.
func (value *ConversationAssociation) IsDirectoryDiscussion() bool {
	return value != nil && value.Directory != ""
}

// ProjectLeadID returns the target project ID when the association identifies a
// valid native project lead discussion.
func (value *ConversationAssociation) ProjectLeadID() (ProjectID, bool) {
	if value == nil || !IsNativeDiscussionNamespace(value.Namespace) || value.Kind != ProjectLeadAssociationKind || value.Members != nil {
		return ProjectID{}, false
	}
	id, ok := strings.CutPrefix(value.ID, "project:")
	if !ok {
		return ProjectID{}, false
	}
	parsed, err := ParseProjectID(id)
	if err != nil || parsed == (ProjectID{}) || parsed.String() != id {
		return ProjectID{}, false
	}
	return parsed, true
}

// IsSailryBotDiscussion identifies a native product Bot recipient. A
// recipient is stable even when the conversation's model or roster changes.
func (value *ConversationAssociation) IsSailryBotDiscussion() bool {
	if value == nil || !IsNativeDiscussionNamespace(value.Namespace) {
		return false
	}
	if value.IsDirectoryDiscussion() {
		return value.Members == nil && value.Channel == nil
	}
	switch value.Kind {
	case GroupChatAssociationKind:
		return value.Members == nil && value.ID == "sailry"
	case NamedGroupChatAssociationKind:
		id, ok := strings.CutPrefix(value.ID, "group:")
		var key [16]byte
		if value.Members == nil || !ok || len(id) != hex.EncodedLen(len(key)) || strings.ToLower(id) != id {
			return false
		}
		_, err := hex.Decode(key[:], []byte(id))
		return err == nil && key != [16]byte{}
	case ProjectLeadAssociationKind:
		_, ok := value.ProjectLeadID()
		return ok
	case BotAssociationKind:
		id, ok := strings.CutPrefix(value.ID, "bot:")
		var key [16]byte
		if value.Members != nil || !ok || len(id) != hex.EncodedLen(len(key)) || strings.ToLower(id) != id {
			return false
		}
		_, err := hex.Decode(key[:], []byte(id))
		return err == nil && key != [16]byte{}
	case LegacyAssistantAssociationKind:
		if value.Members != nil {
			return false
		}
		kind, id, ok := strings.Cut(value.ID, ":")
		if !ok {
			return value.ID == "sailry"
		}
		// Team and role IDs share the same canonical UUID encoding.
		if kind != "team" && kind != "role" {
			return false
		}
		parsed, err := ParseRoleID(id)
		return err == nil && parsed != (RoleID{}) && parsed.String() == id
	default:
		return false
	}
}

// IsSilentNativeDiscussion reports whether the association identifies a native
// module's silent internal discussion (no group member list or external
// channel). Combined with Session.Config.Silent or ConversationStart.Silent,
// it lets native modules isolate internal turns without hardcoding
// module-specific association kinds in Harness.
func (value *ConversationAssociation) IsSilentNativeDiscussion() bool {
	return value != nil && IsNativeDiscussionNamespace(value.Namespace) &&
		strings.TrimSpace(value.Kind) != "" &&
		value.Members == nil && value.Channel == nil &&
		strings.TrimSpace(value.ID) != ""
}

// IsSailryBotDiscussionFor reports whether the association identifies a native
// Bot discussion, including silent internal module discussions when silent is
// true.
func (value *ConversationAssociation) IsSailryBotDiscussionFor(silent bool) bool {
	return value.IsSailryBotDiscussion() || (silent && value.IsSilentNativeDiscussion())
}

// IsSailryBotDiscussion excludes execution and plugin assistant sessions, even
// if their history uses an association with the same recipient identity.
func (value Session) IsSailryBotDiscussion() bool {
	return value.Project == nil && value.ProjectTask == nil && value.Delegation == nil && value.Config.Assistant == nil && value.Association.IsSailryBotDiscussionFor(value.Config.Silent)
}

// SameIdentity reports whether both associations identify the same target.
func (value ConversationAssociation) SameIdentity(other ConversationAssociation) bool {
	return value.Namespace == other.Namespace && value.Kind == other.Kind && value.ID == other.ID
}

func DefaultConversationAssociation() ConversationAssociation {
	return ConversationAssociation{
		Namespace: "",
		Kind:      "",
		ID:        "",
	}
}
func (value *ConversationAssociation) UnmarshalJSON(data []byte) error { return Decode(data, value) }
func (value *ConversationAssociation) DecodeJSON(decoder *Decoder) error {
	type plain ConversationAssociation
	decoded := plain{}
	if err := decoder.Object(&decoded, []string{"namespace", "kind", "id"}, true); err != nil {
		return err
	}
	if decoded.Channel != nil {
		if err := decoded.Channel.Validate(); err != nil {
			return err
		}
	}
	*value = ConversationAssociation(decoded)
	return nil
}
func (value ConversationAssociation) MarshalJSON() ([]byte, error) {
	type plain ConversationAssociation
	encoded := plain(value)
	return json.Marshal(encoded)
}

type ConversationAssociationAssociatedSessions struct {
	Sessions   []Session  `json:"sessions"`
	NextBefore *SessionID `json:"next_before"`
}

func DefaultConversationAssociationAssociatedSessions() ConversationAssociationAssociatedSessions {
	return ConversationAssociationAssociatedSessions{
		Sessions:   []Session{},
		NextBefore: nil,
	}
}
func (value *ConversationAssociationAssociatedSessions) UnmarshalJSON(data []byte) error {
	type plain ConversationAssociationAssociatedSessions
	decoded := plain{}
	if err := DecodeObject(data, &decoded, []string{"sessions"}, false); err != nil {
		return err
	}
	*value = ConversationAssociationAssociatedSessions(decoded)
	return nil
}
func (value ConversationAssociationAssociatedSessions) MarshalJSON() ([]byte, error) {
	type plain ConversationAssociationAssociatedSessions
	encoded := plain(value)
	encoded.Sessions = normalizeCollections(encoded.Sessions)
	return json.Marshal(encoded)
}
