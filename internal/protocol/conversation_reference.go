// Hand-maintained v1 protocol declarations; keep them consistent with the fixtures and tolerance tests.

package protocol

import (
	"encoding/json"
)

type ConversationReferenceTarget struct {
	Kind string
	Data any
}
type ConversationReferenceTargetDatabasePayload struct {
	Connection DatabaseID     `json:"connection"`
	Database   *string        `json:"database"`
	Table      *DatabaseTable `json:"table"`
}

func DefaultConversationReferenceTargetDatabasePayload() ConversationReferenceTargetDatabasePayload {
	return ConversationReferenceTargetDatabasePayload{
		Connection: DatabaseID{},
		Database:   nil,
		Table:      nil,
	}
}
func (value *ConversationReferenceTargetDatabasePayload) UnmarshalJSON(data []byte) error {
	type plain ConversationReferenceTargetDatabasePayload
	decoded := plain{}
	if err := DecodeObject(data, &decoded, []string{"connection"}, false); err != nil {
		return err
	}
	*value = ConversationReferenceTargetDatabasePayload(decoded)
	return nil
}
func (value ConversationReferenceTargetDatabasePayload) MarshalJSON() ([]byte, error) {
	type plain ConversationReferenceTargetDatabasePayload
	encoded := plain(value)
	return json.Marshal(encoded)
}

type ConversationReferenceTargetSkillPayload struct {
	Package string `json:"package"`
	Name    string `json:"name"`
}

// ConversationReferenceTargetEntityPayload identifies a product-owned entity
// referenced in a conversation (such as a board task) without coupling the
// protocol to product-specific item types.
type ConversationReferenceTargetEntityPayload struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Project string `json:"project,omitempty"`
	Summary string `json:"summary,omitempty"`
}

func (value *ConversationReferenceTargetEntityPayload) UnmarshalJSON(data []byte) error {
	type plain ConversationReferenceTargetEntityPayload
	decoded := plain{}
	if err := DecodeObject(data, &decoded, []string{"type", "id"}, false); err != nil {
		return err
	}
	*value = ConversationReferenceTargetEntityPayload(decoded)
	return nil
}
func (value ConversationReferenceTargetEntityPayload) MarshalJSON() ([]byte, error) {
	type plain ConversationReferenceTargetEntityPayload
	encoded := plain(value)
	return json.Marshal(encoded)
}

func DefaultConversationReferenceTargetSkillPayload() ConversationReferenceTargetSkillPayload {
	return ConversationReferenceTargetSkillPayload{
		Package: "",
		Name:    "",
	}
}
func (value *ConversationReferenceTargetSkillPayload) UnmarshalJSON(data []byte) error {
	type plain ConversationReferenceTargetSkillPayload
	decoded := plain{}
	if err := DecodeObject(data, &decoded, []string{"package", "name"}, false); err != nil {
		return err
	}
	*value = ConversationReferenceTargetSkillPayload(decoded)
	return nil
}
func (value ConversationReferenceTargetSkillPayload) MarshalJSON() ([]byte, error) {
	type plain ConversationReferenceTargetSkillPayload
	encoded := plain(value)
	return json.Marshal(encoded)
}

var conversationReferenceTargetVariants = variantFactories{"ssh": func() any { return new(SshID) },
	"database":    func() any { return new(ConversationReferenceTargetDatabasePayload) },
	"file":        func() any { return new(string) },
	"directory":   func() any { return new(string) },
	"agent":       func() any { return new(RoleReference) },
	"team":        func() any { return new(TeamReference) },
	"session":     func() any { return new(SessionID) },
	"plugin":      func() any { return new(string) },
	"skill":       func() any { return new(ConversationReferenceTargetSkillPayload) },
	"host":        nil,
	"project":     nil,                                  // The conversation's current project.
	"project_ref": func() any { return new(ProjectID) }, // A specific project in the Node catalog.
	"worktree":    nil,
	"attachment":  func() any { return new(AttachmentID) },
	"entity":      func() any { return new(ConversationReferenceTargetEntityPayload) }}

func (value ConversationReferenceTarget) MarshalJSON() ([]byte, error) {
	return MarshalUnion("kind", "data", value.Kind, value.Data, conversationReferenceTargetVariants)
}
func (value *ConversationReferenceTarget) UnmarshalJSON(data []byte) error {
	kind, decoded, err := UnmarshalUnion(data, "kind", "data", conversationReferenceTargetVariants, false)
	if err != nil {
		return err
	}
	value.Kind, value.Data = kind, decoded
	return nil
}

type ConversationReference struct {
	Node   *NodeID                     `json:"node,omitempty"`
	Target ConversationReferenceTarget `json:"target"`
	Label  string                      `json:"label"`
}

func DefaultConversationReference() ConversationReference {
	return ConversationReference{
		Target: ConversationReferenceTarget{},
		Label:  "",
	}
}
func (value *ConversationReference) UnmarshalJSON(data []byte) error { return Decode(data, value) }
func (value *ConversationReference) DecodeJSON(decoder *Decoder) error {
	type plain ConversationReference
	decoded := plain{}
	if err := decoder.Object(&decoded, []string{"target", "label"}, false); err != nil {
		return err
	}
	*value = ConversationReference(decoded)
	return nil
}
func (value ConversationReference) MarshalJSON() ([]byte, error) {
	type plain ConversationReference
	encoded := plain(value)
	return json.Marshal(encoded)
}
