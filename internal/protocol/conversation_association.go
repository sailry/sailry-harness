// Hand-maintained v1 protocol declarations; keep them consistent with the fixtures and tolerance tests.

package protocol

import (
	"encoding/json"
	"slices"
)

// GroupChatAssociationKind identifies an open group chat.
const GroupChatAssociationKind = "group_chat"

// NamedGroupChatAssociationKind identifies a group chat with a member list.
const NamedGroupChatAssociationKind = "named_group_chat"

type ConversationAssociation struct {
	Namespace string `json:"namespace"`
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	// Members is required to start a named group chat. Legacy group chats
	// omit it, and an explicit empty list allows no recipients.
	Members *GroupChatMembers `json:"members,omitempty"`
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
