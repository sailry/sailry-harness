package protocol

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestBotMemoryOwnershipRequiresACapablePeer(t *testing.T) {
	bot, entry := NewRoleID().String(), "existing"
	older := map[string]func() any{"save_memory_entry": commandVariants["save_memory_entry"]}
	for _, tc := range []struct {
		name        string
		draft       CommandSaveMemoryEntryPayload
		requiresBot bool
	}{
		{"ordinary creation", CommandSaveMemoryEntryPayload{Kind: "user"}, false},
		{"preexisting shared editor", CommandSaveMemoryEntryPayload{ID: &entry, ExpectedRevision: 3}, false},
		{"private creation", CommandSaveMemoryEntryPayload{Kind: "reference", Bot: &bot}, true},
		{"transfer ownership", CommandSaveMemoryEntryPayload{ID: &entry, ExpectedRevision: 3, Bot: &bot}, true},
		{"clear ownership", CommandSaveMemoryEntryPayload{ID: &entry, ExpectedRevision: 3, ClearBot: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, input := range []any{tc.draft, &tc.draft} {
				body, err := json.Marshal(Command{Kind: "save_memory_entry", Data: input})
				if err != nil {
					t.Fatal(err)
				}
				decoder := newDecoder(body)
				decoder.tolerance = PeerCommand
				_, _, oldErr := decoder.Union("kind", "data", older, false)
				decoder.release()
				if tc.requiresBot {
					if oldErr == nil || !strings.Contains(oldErr.Error(), "unknown variant") || !strings.Contains(oldErr.Error(), saveBotScopedMemoryKind) {
						t.Fatalf("legacy peer allowed an ownership write: %s, %v", body, oldErr)
					}
				} else if oldErr != nil {
					t.Fatalf("legacy peer rejected a shared write: %s, %v", body, oldErr)
				}
				var decoded Command
				if err := DecodeAs(PeerCommand, body, &decoded); err != nil || decoded.Kind != "save_memory_entry" || !reflect.DeepEqual(decoded.Data, &tc.draft) {
					t.Fatalf("canonical command round trip: %+v, %v", decoded, err)
				}
			}
		})
	}
	for _, payload := range []string{`{}`, `{"bot":"owner","clear_bot":true}`} {
		body := []byte(`{"kind":"` + saveBotScopedMemoryKind + `","data":` + payload + `}`)
		if err := DecodeAs(PeerCommand, body, new(Command)); err == nil {
			t.Fatalf("accepted ambiguous ownership %s", body)
		}
	}
}
