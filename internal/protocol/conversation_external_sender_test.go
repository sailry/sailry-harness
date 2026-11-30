package protocol

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestConversationExternalSenderWire(t *testing.T) {
	var legacy ConversationInput
	if err := json.Unmarshal([]byte(`{"text":"hello","attachments":[]}`), &legacy); err != nil || legacy.ExternalSender != nil {
		t.Fatalf("legacy input: %+v, %v", legacy, err)
	}
	wire, err := json.Marshal(legacy)
	if err != nil || bytes.Contains(wire, []byte("external_sender")) {
		t.Fatalf("legacy round trip: %s, %v", wire, err)
	}
	sender := ConversationExternalSender{Name: "Joon", ExternalID: "user-23", Channel: "Chat", AvatarURL: "https://media.example/avatar/23"}
	legacy.ExternalSender = &sender
	wire, err = json.Marshal(legacy)
	var decoded ConversationInput
	if err != nil || json.Unmarshal(wire, &decoded) != nil || decoded.ExternalSender == nil || *decoded.ExternalSender != sender {
		t.Fatalf("sender round trip: %s, %+v", wire, decoded)
	}
	for _, invalid := range []ConversationExternalSender{{}, {Name: "line\nbreak"}, {Channel: strings.Repeat("a", 129)}, {AvatarURL: "http://cdn.example/a"}, {AvatarURL: "https://user@cdn.example/a"}, {AvatarURL: "https:///avatar"}} {
		legacy.ExternalSender = &invalid
		b, _ := json.Marshal(legacy)
		if err := json.Unmarshal(b, &decoded); err == nil {
			t.Errorf("accepted invalid sender %+v", invalid)
		}
	}
}
