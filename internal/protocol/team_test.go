package protocol

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestTeamProfileJSONCompatibilityAndRoundTrip(t *testing.T) {
	legacy := []byte(`{
		"id": "0102030405060708090a0b0c0d0e0f10",
		"revision": 2,
		"key": "core",
		"name": "Core",
		"appearance": null,
		"description": "Core team",
		"model": null,
		"instructions": "Work together",
		"members": ["1112131415161718191a1b1c1d1e1f20"]
	}`)
	var decoded TeamProfile
	if err := json.Unmarshal(legacy, &decoded); err != nil {
		t.Fatalf("legacy decode failed: %v", err)
	}
	if decoded.Lead != nil || len(decoded.MemberModels) != 0 {
		t.Fatalf("unexpected lead/member_models on legacy team: %+v", decoded)
	}
	encoded, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("marshal legacy team failed: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(encoded, &raw); err != nil {
		t.Fatal(err)
	}
	if _, hasLead := raw["lead"]; hasLead {
		t.Fatalf("nil lead should be omitted: %s", encoded)
	}
	if _, hasModels := raw["member_models"]; hasModels {
		t.Fatalf("empty member_models should be omitted: %s", encoded)
	}

	lead := RoleID{0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f, 0x20}
	effort := Effort{Kind: "high"}
	decoded.Lead = &lead
	decoded.MemberModels = map[RoleID]RoleModel{
		lead: {Provider: ProviderID{1}, Model: "gpt-5", Effort: &effort},
	}
	encoded, err = json.Marshal(decoded)
	if err != nil {
		t.Fatalf("marshal group team failed: %v", err)
	}
	var roundTripped TeamProfile
	if err := json.Unmarshal(encoded, &roundTripped); err != nil {
		t.Fatalf("round-trip decode failed: %v", err)
	}
	if roundTripped.Lead == nil || *roundTripped.Lead != lead || !reflect.DeepEqual(roundTripped.MemberModels, decoded.MemberModels) {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", roundTripped, decoded)
	}
}
