package protocol

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

var externalToken = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

func validBoundedToken(value string, maxBytes int, required bool) bool {
	if value == "" {
		return !required
	}
	if len(value) > maxBytes || strings.TrimSpace(value) != value || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	return true
}

// ExternalRef links a Sailry task or group conversation to a third-party issue
// tracker or messaging channel (for example Feishu, GitHub Issues, or Linear)
// without overloading Sailry's internal RequestID or SessionID keys.
type ExternalRef struct {
	Provider  string `json:"provider"`
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Key       string `json:"key,omitempty"`
	URL       string `json:"url,omitempty"`
	Revision  string `json:"revision,omitempty"`
	UpdatedAt int64  `json:"updated_at,omitempty"`
}

func (r ExternalRef) Validate() error {
	if !externalToken.MatchString(r.Provider) {
		return fmt.Errorf("external ref requires a valid provider identifier")
	}
	if !externalToken.MatchString(r.Kind) {
		return fmt.Errorf("external ref requires a valid kind identifier")
	}
	if !validBoundedToken(r.ID, 256, true) || !validBoundedToken(r.Key, 128, false) || !validBoundedToken(r.Revision, 128, false) || r.UpdatedAt < 0 {
		return fmt.Errorf("external ref carries invalid identifier or metadata bounds")
	}
	if r.URL != "" {
		if len(r.URL) > 2048 || strings.TrimSpace(r.URL) != r.URL || strings.ContainsFunc(r.URL, func(ch rune) bool { return unicode.IsControl(ch) || unicode.IsSpace(ch) }) {
			return fmt.Errorf("external ref URL exceeds length limit or contains invalid characters")
		}
		parsed, err := url.Parse(r.URL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return fmt.Errorf("external ref URL must be an http or https URL")
		}
	}
	return nil
}

func (r *ExternalRef) UnmarshalJSON(data []byte) error { return Decode(data, r) }
func (r *ExternalRef) DecodeJSON(decoder *Decoder) error {
	type plain ExternalRef
	decoded := plain{}
	if err := decoder.Object(&decoded, []string{"provider", "kind", "id"}, true); err != nil {
		return err
	}
	ref := ExternalRef(decoded)
	if err := ref.Validate(); err != nil {
		return err
	}
	*r = ref
	return nil
}

// TaskFeedbackKind classifies proactive task lifecycle events delivered to the
// local notification center or reserved external channel/issue adapters.
type TaskFeedbackKind string

const (
	TaskFeedbackAssigned      TaskFeedbackKind = "assigned"
	TaskFeedbackStarted       TaskFeedbackKind = "started"
	TaskFeedbackStartFailed   TaskFeedbackKind = "start_failed"
	TaskFeedbackProgress      TaskFeedbackKind = "progress"
	TaskFeedbackNeedsInput    TaskFeedbackKind = "needs_input"
	TaskFeedbackNeedsApproval TaskFeedbackKind = "needs_approval"
	TaskFeedbackDelivered     TaskFeedbackKind = "delivered"
	TaskFeedbackLateDelivery  TaskFeedbackKind = "late_delivery"
	TaskFeedbackAccepted      TaskFeedbackKind = "accepted"
	TaskFeedbackReturned      TaskFeedbackKind = "returned"
)

func (k TaskFeedbackKind) Valid() bool {
	switch k {
	case TaskFeedbackAssigned, TaskFeedbackStarted, TaskFeedbackStartFailed,
		TaskFeedbackProgress, TaskFeedbackNeedsInput, TaskFeedbackNeedsApproval,
		TaskFeedbackDelivered, TaskFeedbackLateDelivery, TaskFeedbackAccepted,
		TaskFeedbackReturned:
		return true
	default:
		return false
	}
}

func (k TaskFeedbackKind) MarshalJSON() ([]byte, error) { return marshalEnum(k) }

func (k *TaskFeedbackKind) UnmarshalJSON(data []byte) error { return DecodeValue(data, k) }

func (k *TaskFeedbackKind) DecodeJSON(decoder *Decoder) error {
	decoded, err := decoder.String()
	if err != nil {
		return err
	}
	kind := TaskFeedbackKind(decoded)
	if kind.Valid() {
		*k = kind
		return nil
	}
	return settleEnum(decoder.tolerance, k, decoded)
}

func (k TaskFeedbackKind) MarshalText() ([]byte, error) {
	if _, err := k.MarshalJSON(); err != nil {
		return nil, err
	}
	return []byte(k), nil
}

func (k *TaskFeedbackKind) UnmarshalText(data []byte) error {
	encoded, err := json.Marshal(string(data))
	if err != nil {
		return err
	}
	return k.UnmarshalJSON(encoded)
}

// TaskFeedbackEvent is a canonical, deduplicable task notification payload.
// Key uniquely identifies the fact so retries, reconnects, or multi-role
// recipients never trigger duplicate alerts.
type TaskFeedbackEvent struct {
	Key           string           `json:"key"`
	Kind          TaskFeedbackKind `json:"kind"`
	Node          NodeID           `json:"node"`
	Project       ProjectID        `json:"project,omitzero"`
	Item          uint64           `json:"item,omitempty"`
	Revision      uint64           `json:"revision,omitempty"`
	WorkID        RequestID        `json:"work_id,omitzero"`
	WorkRevision  uint64           `json:"work_revision,omitempty"`
	Session       SessionID        `json:"session,omitzero"`
	SourceSession SessionID        `json:"source_session,omitzero"`
	SourceTurn    TurnID           `json:"source_turn,omitzero"`
	SourceGroup   string           `json:"source_group,omitempty"`
	ParentTask    RequestID        `json:"parent_task,omitzero"`
	Owner         string           `json:"owner,omitempty"`
	Executor      string           `json:"executor,omitempty"`
	Actor         string           `json:"actor,omitempty"`
	Title         string           `json:"title"`
	Summary       string           `json:"summary,omitempty"`
	Detail        string           `json:"detail,omitempty"`
	At            int64            `json:"at"`
	ExternalRefs  []ExternalRef    `json:"external_refs,omitempty"`
}

func (e TaskFeedbackEvent) Validate() error {
	return e.validate(Authored)
}

func (e TaskFeedbackEvent) validate(tolerance Tolerance) error {
	if !validBoundedToken(e.Key, 256, true) {
		return fmt.Errorf("task feedback event requires a bounded deduplication key")
	}
	if tolerance == PeerData {
		if !validBoundedToken(string(e.Kind), 128, true) {
			return fmt.Errorf("invalid task feedback kind %q", e.Kind)
		}
	} else if !e.Kind.Valid() {
		return fmt.Errorf("invalid task feedback kind %q", e.Kind)
	}
	if e.Node == (NodeID{}) || strings.TrimSpace(e.Title) == "" || len(e.Title) > 512 || strings.ContainsFunc(e.Title, unicode.IsControl) {
		return fmt.Errorf("task feedback event requires a valid node and title")
	}
	if len(e.Summary) > 512 || len(e.Detail) > 8192 || !validBoundedToken(e.Owner, 256, false) ||
		!validBoundedToken(e.Executor, 256, false) || !validBoundedToken(e.Actor, 256, false) ||
		!validBoundedToken(e.SourceGroup, 256, false) ||
		e.At < 0 || len(e.ExternalRefs) > 32 {
		return fmt.Errorf("task feedback event carries invalid metadata bounds")
	}
	for _, ref := range e.ExternalRefs {
		if err := ref.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func (e *TaskFeedbackEvent) UnmarshalJSON(data []byte) error { return Decode(data, e) }

func (e *TaskFeedbackEvent) DecodeJSON(decoder *Decoder) error {
	type plain TaskFeedbackEvent
	decoded := plain{}
	if err := decoder.Object(&decoded, []string{"key", "kind", "node", "title", "at"}, true); err != nil {
		return err
	}
	event := TaskFeedbackEvent(decoded)
	if err := event.validate(decoder.tolerance); err != nil {
		return err
	}
	*e = event
	return nil
}
