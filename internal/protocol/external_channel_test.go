package protocol

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestExternalRefAndChannelContracts(t *testing.T) {
	t.Parallel()

	ref := ExternalRef{
		Provider: "feishu",
		Kind:     "chat",
		ID:       "oc_123456",
		Key:      "FEISHU-42",
		URL:      "https://open.feishu.cn/open-apis/im/v1/chats/oc_123456",
		Revision: "v1",
	}
	if err := ref.Validate(); err != nil {
		t.Fatalf("valid ExternalRef rejected: %v", err)
	}

	// Reject malformed URLs, untrimmed strings, control chars, or invalid tokens.
	badRefs := []ExternalRef{
		{Provider: "Feishu!", Kind: "chat", ID: "oc_1"},
		{Provider: "github", Kind: "issue", ID: ""},
		{Provider: "github", Kind: "issue", ID: " 123 "},
		{Provider: "github", Kind: "issue", ID: "123\n456"},
		{Provider: "github", Kind: "issue", ID: strings.Repeat("a", 257)},
		{Provider: "github", Kind: "issue", ID: "1", URL: "javascript:alert(1)"},
		{Provider: "github", Kind: "issue", ID: "1", URL: "https://example.com/a "},
		{Provider: "github", Kind: "issue", ID: "1", UpdatedAt: -1},
	}
	for i, bad := range badRefs {
		if err := bad.Validate(); err == nil {
			t.Fatalf("case %d: expected invalid ExternalRef %+v to fail", i, bad)
		}
	}

	// ConversationAssociation with optional Channel round-trips cleanly.
	assoc := ConversationAssociation{
		Namespace: "example-product",
		Kind:      NamedGroupChatAssociationKind,
		ID:        "group:0123456789abcdef0123456789abcdef",
		Members:   &GroupChatMembers{},
		Channel:   &ref,
	}
	raw, err := json.Marshal(assoc)
	if err != nil {
		t.Fatalf("marshal ConversationAssociation: %v", err)
	}
	var decoded ConversationAssociation
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal ConversationAssociation: %v", err)
	}
	if decoded.Channel == nil || *decoded.Channel != ref {
		t.Fatalf("decoded Channel = %+v, want %+v", decoded.Channel, ref)
	}

	// Invalid Channel inside ConversationAssociation must fail decode.
	badAssocJSON := `{"namespace":"example-product","kind":"group_chat","id":"sailry","channel":{"provider":"BAD!","kind":"chat","id":"1"}}`
	if err := json.Unmarshal([]byte(badAssocJSON), new(ConversationAssociation)); err == nil {
		t.Fatal("expected ConversationAssociation with invalid channel to fail decode")
	}

	// ConversationInput preserves optional thread_id and reply_to while remaining omitted when empty.
	emptyInput := DefaultConversationInput()
	emptyInput.Text = "hello"
	emptyRaw, err := json.Marshal(emptyInput)
	if err != nil {
		t.Fatalf("marshal empty ConversationInput: %v", err)
	}
	if strings.Contains(string(emptyRaw), "thread_id") || strings.Contains(string(emptyRaw), "reply_to") {
		t.Fatalf("expected thread_id/reply_to omitted when empty, got %s", emptyRaw)
	}
	threaded := DefaultConversationInput()
	threaded.Text = "follow-up"
	threaded.ThreadID = "om_thread_99"
	threaded.ReplyTo = "om_msg_12"
	threadedRaw, err := json.Marshal(threaded)
	if err != nil {
		t.Fatalf("marshal threaded ConversationInput: %v", err)
	}
	var decodedInput ConversationInput
	if err := json.Unmarshal(threadedRaw, &decodedInput); err != nil {
		t.Fatalf("unmarshal threaded ConversationInput: %v", err)
	}
	if decodedInput.ThreadID != "om_thread_99" || decodedInput.ReplyTo != "om_msg_12" {
		t.Fatalf("decoded thread fields = %+v", decodedInput)
	}

	// TaskFeedbackEvent validation + full JSON round-trip.
	ev := TaskFeedbackEvent{
		Key:          "task:1:delivered:rev3:w2",
		Kind:         TaskFeedbackDelivered,
		Node:         NodeID{1},
		Project:      NewProjectID(),
		Item:         1,
		Revision:     3,
		WorkID:       NewRequestID(),
		WorkRevision: 2,
		Session:      NewSessionID(),
		Owner:        "role:lead",
		Executor:     "role:worker",
		Title:        "Ship Kanban V1",
		Summary:      "Ready for review",
		Detail:       "All tests pass.",
		At:           1700000000000,
		ExternalRefs: []ExternalRef{ref},
	}
	if err := ev.Validate(); err != nil {
		t.Fatalf("valid TaskFeedbackEvent rejected: %v", err)
	}
	evRaw, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal TaskFeedbackEvent: %v", err)
	}
	var decodedEv TaskFeedbackEvent
	if err := json.Unmarshal(evRaw, &decodedEv); err != nil {
		t.Fatalf("unmarshal TaskFeedbackEvent: %v", err)
	}
	if !reflect.DeepEqual(decodedEv, ev) {
		t.Fatalf("TaskFeedbackEvent round-trip mismatch:\n got: %+v\nwant: %+v", decodedEv, ev)
	}

	badEv := ev
	badEv.Kind = "unknown_kind"
	if err := badEv.Validate(); err == nil {
		t.Fatal("expected invalid TaskFeedbackKind to fail")
	}
	badKeyEv := ev
	badKeyEv.Key = " spaced-key "
	if err := badKeyEv.Validate(); err == nil {
		t.Fatal("expected untrimmed TaskFeedbackEvent.Key to fail")
	}
	if err := json.Unmarshal([]byte(`{"key":"k","kind":"bogus","node":"`+ev.Node.String()+`","title":"x","at":1}`), new(TaskFeedbackEvent)); err == nil {
		t.Fatal("expected bogus TaskFeedbackKind JSON to fail unmarshal")
	}

	// NativeModuleCall profile scope allows omitted project_id; default scope requires it.
	profileCall := NativeModuleCall{
		Module: "assistant",
		Scope:  NativeModuleScopeProfile,
		Action: "board_list",
		Input:  json.RawMessage(`{}`),
	}
	profileRaw, err := json.Marshal(profileCall)
	if err != nil {
		t.Fatalf("marshal profile NativeModuleCall: %v", err)
	}
	var decodedCall NativeModuleCall
	if err := json.Unmarshal(profileRaw, &decodedCall); err != nil {
		t.Fatalf("unmarshal profile NativeModuleCall: %v", err)
	}
	if decodedCall.Scope != NativeModuleScopeProfile || decodedCall.ProjectID != (ProjectID{}) {
		t.Fatalf("decoded profile NativeModuleCall = %+v", decodedCall)
	}
	defaultMissingProject := `{"module":"assistant","action":"board_list","input":{}}`
	if err := json.Unmarshal([]byte(defaultMissingProject), new(NativeModuleCall)); err == nil {
		t.Fatal("expected default-scope NativeModuleCall without project_id to fail")
	}
	invalidScope := `{"module":"assistant","scope":"global","action":"board_list","input":{}}`
	if err := json.Unmarshal([]byte(invalidScope), new(NativeModuleCall)); err == nil {
		t.Fatal("expected unknown NativeModuleCall scope to fail")
	}
}
