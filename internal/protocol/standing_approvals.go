// Hand-maintained v1 protocol declarations; keep them consistent with the fixtures and tolerance tests.

package protocol

import "encoding/json"

// StandingApprovalID identifies one user-created scoped standing approval grant.
type StandingApprovalID = RequestID

// NewStandingApprovalID allocates a fresh standing approval identifier.
func NewStandingApprovalID() StandingApprovalID { return NewRequestID() }

// ParseStandingApprovalID parses a canonical UUID standing approval identifier.
func ParseStandingApprovalID(value string) (StandingApprovalID, error) {
	return ParseRequestID(value)
}

// StandingApprovalScope constrains where a standing approval grant applies.
type StandingApprovalScope struct {
	Project *ProjectID `json:"project,omitempty"`
}

func DefaultStandingApprovalScope() StandingApprovalScope {
	return StandingApprovalScope{Project: nil}
}
func (value *StandingApprovalScope) UnmarshalJSON(data []byte) error { return Decode(data, value) }
func (value *StandingApprovalScope) DecodeJSON(decoder *Decoder) error {
	type plain StandingApprovalScope
	decoded := plain{}
	if err := decoder.Object(&decoded, nil, true); err != nil {
		return err
	}
	*value = StandingApprovalScope(decoded)
	return nil
}
func (value StandingApprovalScope) MarshalJSON() ([]byte, error) {
	type plain StandingApprovalScope
	encoded := plain(value)
	return json.Marshal(encoded)
}

// StandingApproval describes a user-created scoped standing approval grant for
// one native module and tool operation.
type StandingApproval struct {
	ID          StandingApprovalID    `json:"id"`
	Revision    uint64                `json:"revision"`
	Module      string                `json:"module"`
	Operation   ToolOperation         `json:"operation"`
	Scope       StandingApprovalScope `json:"scope"`
	MaxUses     *uint64               `json:"max_uses,omitempty"`
	Uses        uint64                `json:"uses"`
	ExpiresAtMs *int64                `json:"expires_at_ms,omitempty"`
	CreatedAtMs int64                 `json:"created_at_ms"`
	RevokedAtMs *int64                `json:"revoked_at_ms,omitempty"`
	Note        string                `json:"note,omitempty"`
}

func DefaultStandingApproval() StandingApproval {
	return StandingApproval{
		ID:          StandingApprovalID{},
		Revision:    0,
		Module:      "",
		Operation:   ToolOperation(""),
		Scope:       DefaultStandingApprovalScope(),
		MaxUses:     nil,
		Uses:        0,
		ExpiresAtMs: nil,
		CreatedAtMs: 0,
		RevokedAtMs: nil,
		Note:        "",
	}
}

// Active reports whether the grant is unrevoked, unexpired at nowMs, and still
// has remaining uses under MaxUses (if bounded).
func (value StandingApproval) Active(nowMs int64) bool {
	if value.RevokedAtMs != nil {
		return false
	}
	if value.ExpiresAtMs != nil && *value.ExpiresAtMs <= nowMs {
		return false
	}
	if value.MaxUses != nil && value.Uses >= *value.MaxUses {
		return false
	}
	return true
}

func (value *StandingApproval) UnmarshalJSON(data []byte) error { return Decode(data, value) }
func (value *StandingApproval) DecodeJSON(decoder *Decoder) error {
	type plain StandingApproval
	decoded := plain{}
	if err := decoder.Object(&decoded, []string{"id", "revision", "module", "operation", "scope", "uses", "created_at_ms"}, true); err != nil {
		return err
	}
	*value = StandingApproval(decoded)
	return nil
}
func (value StandingApproval) MarshalJSON() ([]byte, error) {
	type plain StandingApproval
	encoded := plain(value)
	return json.Marshal(encoded)
}

// StandingApprovalDraft is the user-authored specification for creating a
// standing approval grant from Desktop Settings.
type StandingApprovalDraft struct {
	Module      string                `json:"module"`
	Operation   ToolOperation         `json:"operation"`
	Scope       StandingApprovalScope `json:"scope"`
	MaxUses     *uint64               `json:"max_uses,omitempty"`
	ExpiresAtMs *int64                `json:"expires_at_ms,omitempty"`
	Note        string                `json:"note,omitempty"`
}

func DefaultStandingApprovalDraft() StandingApprovalDraft {
	return StandingApprovalDraft{
		Module:      "",
		Operation:   ToolOperation(""),
		Scope:       DefaultStandingApprovalScope(),
		MaxUses:     nil,
		ExpiresAtMs: nil,
		Note:        "",
	}
}
func (value *StandingApprovalDraft) UnmarshalJSON(data []byte) error { return Decode(data, value) }
func (value *StandingApprovalDraft) DecodeJSON(decoder *Decoder) error {
	type plain StandingApprovalDraft
	decoded := plain{}
	if err := decoder.Object(&decoded, []string{"module", "operation", "scope"}, true); err != nil {
		return err
	}
	*value = StandingApprovalDraft(decoded)
	return nil
}
func (value StandingApprovalDraft) MarshalJSON() ([]byte, error) {
	type plain StandingApprovalDraft
	encoded := plain(value)
	return json.Marshal(encoded)
}

type CommandListStandingApprovalsPayload struct {
	Module         string     `json:"module,omitempty"`
	Project        *ProjectID `json:"project,omitempty"`
	IncludeHistory bool       `json:"include_history,omitempty"`
}

func DefaultCommandListStandingApprovalsPayload() CommandListStandingApprovalsPayload {
	return CommandListStandingApprovalsPayload{}
}
func (value *CommandListStandingApprovalsPayload) UnmarshalJSON(data []byte) error {
	return Decode(data, value)
}
func (value *CommandListStandingApprovalsPayload) DecodeJSON(decoder *Decoder) error {
	type plain CommandListStandingApprovalsPayload
	decoded := plain{}
	if err := decoder.Object(&decoded, nil, true); err != nil {
		return err
	}
	*value = CommandListStandingApprovalsPayload(decoded)
	return nil
}
func (value CommandListStandingApprovalsPayload) MarshalJSON() ([]byte, error) {
	type plain CommandListStandingApprovalsPayload
	encoded := plain(value)
	return json.Marshal(encoded)
}

type CommandRevokeStandingApprovalPayload struct {
	ID               StandingApprovalID `json:"id"`
	ExpectedRevision uint64             `json:"expected_revision"`
}

func DefaultCommandRevokeStandingApprovalPayload() CommandRevokeStandingApprovalPayload {
	return CommandRevokeStandingApprovalPayload{}
}
func (value *CommandRevokeStandingApprovalPayload) UnmarshalJSON(data []byte) error {
	return Decode(data, value)
}
func (value *CommandRevokeStandingApprovalPayload) DecodeJSON(decoder *Decoder) error {
	type plain CommandRevokeStandingApprovalPayload
	decoded := plain{}
	if err := decoder.Object(&decoded, []string{"id", "expected_revision"}, true); err != nil {
		return err
	}
	*value = CommandRevokeStandingApprovalPayload(decoded)
	return nil
}
func (value CommandRevokeStandingApprovalPayload) MarshalJSON() ([]byte, error) {
	type plain CommandRevokeStandingApprovalPayload
	encoded := plain(value)
	return json.Marshal(encoded)
}

type EventStandingApprovalsChangedPayload struct {
	Revision uint64 `json:"revision"`
}

func DefaultEventStandingApprovalsChangedPayload() EventStandingApprovalsChangedPayload {
	return EventStandingApprovalsChangedPayload{}
}
func (value *EventStandingApprovalsChangedPayload) UnmarshalJSON(data []byte) error {
	return Decode(data, value)
}
func (value *EventStandingApprovalsChangedPayload) DecodeJSON(decoder *Decoder) error {
	type plain EventStandingApprovalsChangedPayload
	decoded := plain{}
	if err := decoder.Object(&decoded, []string{"revision"}, true); err != nil {
		return err
	}
	*value = EventStandingApprovalsChangedPayload(decoded)
	return nil
}
func (value EventStandingApprovalsChangedPayload) MarshalJSON() ([]byte, error) {
	type plain EventStandingApprovalsChangedPayload
	encoded := plain(value)
	return json.Marshal(encoded)
}

func init() {
	commandVariants["list_standing_approvals"] = func() any { return new(CommandListStandingApprovalsPayload) }
	commandVariants["create_standing_approval"] = func() any { return new(StandingApprovalDraft) }
	commandVariants["revoke_standing_approval"] = func() any { return new(CommandRevokeStandingApprovalPayload) }
	outputVariants["standing_approvals"] = func() any { return new([]StandingApproval) }
	outputVariants["standing_approval"] = func() any { return new(StandingApproval) }
	eventVariants["standing_approvals_changed"] = func() any { return new(EventStandingApprovalsChangedPayload) }
}
