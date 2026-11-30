package protocol

import (
	"encoding/json"
	"testing"
)

func TestConversationReferenceTargetEntityRoundTrip(t *testing.T) {
	in := ConversationReference{
		Label: "#T-12 Rate limiter",
		Target: ConversationReferenceTarget{
			Kind: "entity",
			Data: ConversationReferenceTargetEntityPayload{
				Type:    "task",
				ID:      "12",
				Project: "proj-1",
				Summary: "Harbor API · In progress",
			},
		},
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal entity ref: %v", err)
	}
	var out ConversationReference
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal entity ref: %v", err)
	}
	if out.Target.Kind != "entity" {
		t.Fatalf("kind = %q, want entity", out.Target.Kind)
	}
	payload, ok := out.Target.Data.(*ConversationReferenceTargetEntityPayload)
	if !ok || payload.Type != "task" || payload.ID != "12" || payload.Project != "proj-1" {
		t.Fatalf("unexpected decoded payload: %#v", out.Target.Data)
	}
}

func TestConversationReferenceTargetEntityRejectsMissingRequiredFields(t *testing.T) {
	var target ConversationReferenceTarget
	if err := json.Unmarshal([]byte(`{"kind":"entity","data":{"type":"task"}}`), &target); err == nil {
		t.Fatal("expected error when entity id is missing")
	}
	if err := json.Unmarshal([]byte(`{"kind":"entity","data":{"id":"12"}}`), &target); err == nil {
		t.Fatal("expected error when entity type is missing")
	}
}
