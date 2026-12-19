// Hand-maintained v1 protocol declarations; keep them consistent with the fixtures and tolerance tests.

package protocol

import (
	"encoding/json"
)

type ConversationObservationSummary struct {
	Recent        []ConversationObservationRequest  `json:"recent"`
	Latency       ConversationObservationLatency    `json:"latency"`
	Phases        ConversationObservationPhases     `json:"phases"`
	Calls         uint64                            `json:"calls"`
	Replies       uint64                            `json:"replies"`
	Compactions   uint64                            `json:"compactions"`
	Tools         map[string]uint64                 `json:"tools"`
	Children      uint64                            `json:"children"`
	CacheRead     *uint64                           `json:"cache_read"`
	Reasoning     *uint64                           `json:"reasoning"`
	ModelUs       uint64                            `json:"model_us"`
	OutputUs      uint64                            `json:"output_us"`
	OutputTokens  uint64                            `json:"output_tokens"`
	OutputSamples uint64                            `json:"output_samples"`
	Composition   []ConversationObservationCategory `json:"composition"`
}

func DefaultConversationObservationSummary() ConversationObservationSummary {
	return ConversationObservationSummary{
		Recent:        []ConversationObservationRequest{},
		Latency:       DefaultConversationObservationLatency(),
		Phases:        DefaultConversationObservationPhases(),
		Calls:         0,
		Replies:       0,
		Compactions:   0,
		Tools:         map[string]uint64{},
		Children:      0,
		CacheRead:     nil,
		Reasoning:     nil,
		ModelUs:       0,
		OutputUs:      0,
		OutputTokens:  0,
		OutputSamples: 0,
		Composition:   []ConversationObservationCategory{},
	}
}
func (value *ConversationObservationSummary) UnmarshalJSON(data []byte) error {
	type plain ConversationObservationSummary
	decoded := plain{}
	decoded.Latency = DefaultConversationObservationLatency()
	decoded.Phases = DefaultConversationObservationPhases()
	if err := DecodeObject(data, &decoded, []string{"recent", "calls", "replies", "compactions", "tools", "children", "model_us", "output_us", "output_tokens", "output_samples", "composition"}, false); err != nil {
		return err
	}
	*value = ConversationObservationSummary(decoded)
	return nil
}
func (value ConversationObservationSummary) MarshalJSON() ([]byte, error) {
	type plain ConversationObservationSummary
	encoded := plain(value)
	encoded.Recent = normalizeCollections(encoded.Recent)
	encoded.Tools = normalizeCollections(encoded.Tools)
	encoded.Composition = normalizeCollections(encoded.Composition)
	return json.Marshal(encoded)
}

type ConversationObservationLatency struct {
	// PairedResponseUs and WaitingUs cover the same attempts with ordered response and first output.
	PairedResponseUs *uint64 `json:"paired_response_us,omitempty"`
	ResponseUs       *uint64 `json:"response_us"`
	FirstTokenUs     *uint64 `json:"first_token_us"`
	WaitingUs        *uint64 `json:"waiting_us"`
	ElapsedUs        *uint64 `json:"elapsed_us"`
}

func DefaultConversationObservationLatency() ConversationObservationLatency {
	return ConversationObservationLatency{
		ResponseUs:   nil,
		FirstTokenUs: nil,
		WaitingUs:    nil,
		ElapsedUs:    nil,
	}
}
func (value *ConversationObservationLatency) UnmarshalJSON(data []byte) error {
	type plain ConversationObservationLatency
	decoded := plain{}
	decoded.ResponseUs = nil
	decoded.FirstTokenUs = nil
	decoded.WaitingUs = nil
	decoded.ElapsedUs = nil
	if err := DecodeObject(data, &decoded, []string{}, false); err != nil {
		return err
	}
	*value = ConversationObservationLatency(decoded)
	return nil
}
func (value ConversationObservationLatency) MarshalJSON() ([]byte, error) {
	type plain ConversationObservationLatency
	encoded := plain(value)
	return json.Marshal(encoded)
}

type ConversationObservationRequest struct {
	ID           string                           `json:"id"`
	Turn         TurnID                           `json:"turn"`
	TurnIndex    *uint64                          `json:"turn_index,omitempty"`
	Model        string                           `json:"model"`
	ContextLimit *uint32                          `json:"context_limit"`
	TimestampMs  int64                            `json:"timestamp_ms"`
	Boundary     *uint64                          `json:"boundary"`
	Attempts     []ConversationObservationAttempt `json:"attempts"`
}

func DefaultConversationObservationRequest() ConversationObservationRequest {
	return ConversationObservationRequest{
		ID:           "",
		Turn:         TurnID{},
		TurnIndex:    nil,
		Model:        "",
		ContextLimit: nil,
		TimestampMs:  0,
		Boundary:     nil,
		Attempts:     []ConversationObservationAttempt{},
	}
}
func (value *ConversationObservationRequest) UnmarshalJSON(data []byte) error {
	type plain ConversationObservationRequest
	decoded := plain{}
	decoded.TurnIndex = nil
	if err := DecodeObject(data, &decoded, []string{"id", "turn", "model", "timestamp_ms", "attempts"}, false); err != nil {
		return err
	}
	*value = ConversationObservationRequest(decoded)
	return nil
}
func (value ConversationObservationRequest) MarshalJSON() ([]byte, error) {
	type plain ConversationObservationRequest
	encoded := plain(value)
	encoded.Attempts = normalizeCollections(encoded.Attempts)
	return json.Marshal(encoded)
}

type ConversationObservationAttempt struct {
	Index     uint64 `json:"index"`
	Transport string `json:"transport"`
	Reused    *bool  `json:"reused"`
	// RequestBytes counts the final serialized body. Timing offsets are from
	// attempt start: DispatchUs precedes HTTP I/O; RequestSentUs follows a
	// successful request write. Missing transport facts remain nil.
	RequestBytes      *uint64                           `json:"request_bytes,omitempty"`
	DispatchUs        *uint64                           `json:"dispatch_us,omitempty"`
	RequestSentUs     *uint64                           `json:"request_sent_us,omitempty"`
	HeadersUs         *uint64                           `json:"headers_us"`
	ResponseUs        *uint64                           `json:"response_us"`
	FirstTokenUs      *uint64                           `json:"first_token_us"`
	ElapsedUs         *uint64                           `json:"elapsed_us"`
	Status            *uint16                           `json:"status"`
	Outcome           ConversationObservationOutcome    `json:"outcome"`
	Categories        []ConversationObservationCategory `json:"categories"`
	CompleteContext   bool                              `json:"complete_context"`
	Usage             *ConversationUsage                `json:"usage"`
	CacheReported     bool                              `json:"cache_reported"`
	ReasoningReported bool                              `json:"reasoning_reported"`
	ReasoningStreamed bool                              `json:"reasoning_streamed"`
	ResponsesBoundary *ConversationResponsesBoundary    `json:"responses_boundary,omitempty"`
}

// ConversationResponsesBoundary compares the serialized bodies of adjacent
// observed Responses attempts. PreviousTurn is set for a cross-turn comparison.
type ConversationResponsesBoundary struct {
	Transport           *ConversationResponsesTransport `json:"transport,omitempty"`
	PreviousRequestID   string                          `json:"previous_request_id"`
	PreviousAttempt     uint64                          `json:"previous_attempt"`
	PreviousTurn        TurnID                          `json:"previous_turn,omitzero"`
	AfterRestart        bool                            `json:"after_restart,omitempty"`
	PreviousCachedInput *uint64                         `json:"previous_cached_input,omitempty"`
	PreviousInputTokens *uint64                         `json:"previous_input_tokens,omitempty"`
	InstructionsEqual   bool                            `json:"instructions_equal"`
	// Only the engine's out-of-prefix counters changed, not a request override.
	RuntimeMeterOnly       bool                               `json:"runtime_meter_only,omitempty"`
	InstructionsBytes      *ConversationResponsesFieldBytes   `json:"instructions_bytes,omitempty"`
	ToolsEqual             bool                               `json:"tools_equal"`
	CacheOptionsEqual      bool                               `json:"cache_options_equal"`
	CacheKeyState          string                             `json:"cache_key_state,omitempty"` // absent, equal, added, removed or changed; never the key itself.
	OtherFieldsEqual       bool                               `json:"other_fields_equal"`
	SharedInputItems       uint64                             `json:"shared_input_items"`
	SharedInputBytes       *uint64                            `json:"shared_input_bytes,omitempty"`
	PreviousInputItems     uint64                             `json:"previous_input_items"`
	InputItems             uint64                             `json:"input_items"`
	InputItemBytes         *ConversationResponsesFieldBytes   `json:"input_item_bytes,omitempty"`
	FirstInputDifference   *ConversationResponsesDifference   `json:"first_input_difference,omitempty"`
	InputChanges           []ConversationResponsesInputChange `json:"input_changes,omitempty"`
	InputReorderIncomplete bool                               `json:"input_reorder_incomplete,omitempty"`
}

// ConversationResponsesTransport compares local HTTP observations, not the
// gateway's internal routing. Missing connection facts are unknown, not false.
type ConversationResponsesTransport struct {
	RouteEqual        bool   `json:"route_equal"`
	AffinityEqual     bool   `json:"affinity_equal"`
	AffinityPresent   bool   `json:"affinity_present"`
	PreviousStatus    uint16 `json:"previous_status"`
	PreviousHTTPMajor int    `json:"previous_http_major,omitempty"`
	HTTPMajor         int    `json:"http_major,omitempty"`
	ConnectionReused  *bool  `json:"connection_reused,omitempty"`
	// Presence only. A gateway can ignore these headers or strip them downstream.
	TurnStateSent     *bool `json:"turn_state_sent,omitempty"`
	TurnStateReceived *bool `json:"turn_state_received,omitempty"`
}

// ConversationResponsesDifference describes the two items at zero-based index
// SharedInputItems when both inputs continue past the exact item prefix.
// It does not imply that one item replaced the other.
type ConversationResponsesDifference struct {
	PreviousKind  ConversationResponsesInputKind `json:"previous_kind"`
	CurrentKind   ConversationResponsesInputKind `json:"current_kind"`
	PreviousBytes uint64                         `json:"previous_bytes"`
	CurrentBytes  uint64                         `json:"current_bytes"`
}

// ConversationResponsesFieldBytes counts serialized value bytes on each side.
// InputItemBytes sums whole items like SharedInputBytes, not array delimiters.
// A missing field has zero bytes.
type ConversationResponsesFieldBytes struct {
	Previous uint64 `json:"previous"`
	Current  uint64 `json:"current"`
}

type ConversationResponsesInputKind string

const (
	ConversationResponsesInputUser             ConversationResponsesInputKind = "user"
	ConversationResponsesInputAssistant        ConversationResponsesInputKind = "assistant"
	ConversationResponsesInputToolCall         ConversationResponsesInputKind = "tool_call"
	ConversationResponsesInputToolOutput       ConversationResponsesInputKind = "tool_output"
	ConversationResponsesInputDeveloperContext ConversationResponsesInputKind = "developer_context"
	ConversationResponsesInputReasoning        ConversationResponsesInputKind = "reasoning"
	ConversationResponsesInputOther            ConversationResponsesInputKind = "other"
)

// ConversationResponsesInputSize sums complete serialized items, including
// JSON quoting and escapes, excluding array delimiters and inter-item whitespace.
type ConversationResponsesInputSize struct {
	Items uint64 `json:"items"`
	Bytes uint64 `json:"bytes"`
}

// Added and Removed count unmatched occurrences of exact items. Reordered counts
// retained occurrences whose relative order changed with another retained item.
// InputReorderIncomplete indicates duplicate counts prevented complete matching.
type ConversationResponsesInputChange struct {
	Kind      ConversationResponsesInputKind `json:"kind"`
	Added     ConversationResponsesInputSize `json:"added,omitzero"`
	Removed   ConversationResponsesInputSize `json:"removed,omitzero"`
	Reordered ConversationResponsesInputSize `json:"reordered,omitzero"`
}

func DefaultConversationObservationAttempt() ConversationObservationAttempt {
	return ConversationObservationAttempt{
		Index:             0,
		Transport:         "",
		Reused:            nil,
		HeadersUs:         nil,
		ResponseUs:        nil,
		FirstTokenUs:      nil,
		ElapsedUs:         nil,
		Status:            nil,
		Outcome:           ConversationObservationOutcome(""),
		Categories:        []ConversationObservationCategory{},
		CompleteContext:   false,
		Usage:             nil,
		CacheReported:     false,
		ReasoningReported: false,
		ReasoningStreamed: false,
	}
}
func (value *ConversationObservationAttempt) UnmarshalJSON(data []byte) error {
	type plain ConversationObservationAttempt
	decoded := plain{}
	decoded.ResponseUs = nil
	decoded.ReasoningStreamed = false
	if err := DecodeObject(data, &decoded, []string{"index", "transport", "outcome", "categories", "complete_context", "cache_reported", "reasoning_reported"}, false); err != nil {
		return err
	}
	*value = ConversationObservationAttempt(decoded)
	return nil
}
func (value ConversationObservationAttempt) MarshalJSON() ([]byte, error) {
	type plain ConversationObservationAttempt
	encoded := plain(value)
	encoded.Categories = normalizeCollections(encoded.Categories)
	return json.Marshal(encoded)
}

type ConversationObservationOutcome string

const (
	ConversationObservationOutcomeSucceeded ConversationObservationOutcome = "succeeded"
	ConversationObservationOutcomeFailed    ConversationObservationOutcome = "failed"
	ConversationObservationOutcomeCancelled ConversationObservationOutcome = "cancelled"
)

func (value ConversationObservationOutcome) MarshalJSON() ([]byte, error) { return marshalEnum(value) }
func (value *ConversationObservationOutcome) UnmarshalJSON(data []byte) error {
	var decoded string
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	switch ConversationObservationOutcome(decoded) {
	case ConversationObservationOutcomeSucceeded, ConversationObservationOutcomeFailed, ConversationObservationOutcomeCancelled:
		*value = ConversationObservationOutcome(decoded)
		return nil
	default:
		return unknownEnum(data, value, decoded)
	}
}
func (value ConversationObservationOutcome) MarshalText() ([]byte, error) {
	if _, err := value.MarshalJSON(); err != nil {
		return nil, err
	}
	return []byte(value), nil
}
func (value *ConversationObservationOutcome) UnmarshalText(data []byte) error {
	encoded, err := json.Marshal(string(data))
	if err != nil {
		return err
	}
	return value.UnmarshalJSON(encoded)
}

type ConversationObservationCategory struct {
	Kind   ConversationObservationCategoryKind `json:"kind"`
	Items  *uint64                             `json:"items"`
	Tokens *uint64                             `json:"tokens"`
	Method *string                             `json:"method"`
	// Characters counts estimated text; OpaqueBytes counts excluded string
	// payloads such as signatures and media, without estimating their tokens.
	Characters  *uint64 `json:"characters,omitempty"`
	OpaqueBytes *uint64 `json:"opaque_bytes,omitempty"`
}

func DefaultConversationObservationCategory() ConversationObservationCategory {
	return ConversationObservationCategory{
		Kind:   ConversationObservationCategoryKind(""),
		Items:  nil,
		Tokens: nil,
		Method: nil,
	}
}
func (value *ConversationObservationCategory) UnmarshalJSON(data []byte) error {
	type plain ConversationObservationCategory
	decoded := plain{}
	if err := DecodeObject(data, &decoded, []string{"kind"}, false); err != nil {
		return err
	}
	*value = ConversationObservationCategory(decoded)
	return nil
}
func (value ConversationObservationCategory) MarshalJSON() ([]byte, error) {
	type plain ConversationObservationCategory
	encoded := plain(value)
	return json.Marshal(encoded)
}

type ConversationObservationCategoryKind string

const (
	ConversationObservationCategoryKindSystem    ConversationObservationCategoryKind = "system"
	ConversationObservationCategoryKindTools     ConversationObservationCategoryKind = "tools"
	ConversationObservationCategoryKindUser      ConversationObservationCategoryKind = "user"
	ConversationObservationCategoryKindSkills    ConversationObservationCategoryKind = "skills"
	ConversationObservationCategoryKindInjected  ConversationObservationCategoryKind = "injected"
	ConversationObservationCategoryKindAssistant ConversationObservationCategoryKind = "assistant"
	ConversationObservationCategoryKindResults   ConversationObservationCategoryKind = "results"
)

func (value ConversationObservationCategoryKind) MarshalJSON() ([]byte, error) {
	return marshalEnum(value)
}
func (value *ConversationObservationCategoryKind) UnmarshalJSON(data []byte) error {
	var decoded string
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	switch ConversationObservationCategoryKind(decoded) {
	case ConversationObservationCategoryKindSystem, ConversationObservationCategoryKindTools, ConversationObservationCategoryKindUser, ConversationObservationCategoryKindSkills, ConversationObservationCategoryKindInjected, ConversationObservationCategoryKindAssistant, ConversationObservationCategoryKindResults:
		*value = ConversationObservationCategoryKind(decoded)
		return nil
	default:
		return unknownEnum(data, value, decoded)
	}
}
func (value ConversationObservationCategoryKind) MarshalText() ([]byte, error) {
	if _, err := value.MarshalJSON(); err != nil {
		return nil, err
	}
	return []byte(value), nil
}
func (value *ConversationObservationCategoryKind) UnmarshalText(data []byte) error {
	encoded, err := json.Marshal(string(data))
	if err != nil {
		return err
	}
	return value.UnmarshalJSON(encoded)
}

type ConversationObservationPhases struct {
	ActiveUs  *uint64 `json:"active_us"`
	WaitingUs *uint64 `json:"waiting_us"`
	OutputUs  *uint64 `json:"output_us"`
	ToolsUs   *uint64 `json:"tools_us"`
	OtherUs   *uint64 `json:"other_us"`
}

func DefaultConversationObservationPhases() ConversationObservationPhases {
	return ConversationObservationPhases{
		ActiveUs:  nil,
		WaitingUs: nil,
		OutputUs:  nil,
		ToolsUs:   nil,
		OtherUs:   nil,
	}
}
func (value *ConversationObservationPhases) UnmarshalJSON(data []byte) error {
	type plain ConversationObservationPhases
	decoded := plain{}
	if err := DecodeObject(data, &decoded, []string{}, false); err != nil {
		return err
	}
	*value = ConversationObservationPhases(decoded)
	return nil
}
func (value ConversationObservationPhases) MarshalJSON() ([]byte, error) {
	type plain ConversationObservationPhases
	encoded := plain(value)
	return json.Marshal(encoded)
}
