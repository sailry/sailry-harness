package node

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSpeechBindingPin(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("ID3audio"))
	}))
	defer srv.Close()
	n := serviceTestNode(t, aiTestAssembly())
	_, id := aiFixture(t, n, protocol.ConversationModelApiChatCompletions, srv.URL+"/v1")
	get := func() protocol.ConversationProvider {
		for _, p := range commandFixture(t, n, protocol.Command{Kind: "list_providers"}).Data.([]protocol.ConversationProvider) {
			if p.ID == id {
				return p
			}
		}
		t.Fatal("missing provider")
		return protocol.ConversationProvider{}
	}
	p := get()
	p.Models[0].Generates = []protocol.MediaGeneration{protocol.MediaGenerationSpeech}
	commandFixture(t, n, protocol.Command{Kind: "save_provider", Data: protocol.CommandSaveProviderPayload{Provider: p, ExpectedRevision: p.Revision}})
	p = get()
	media := protocol.MediaSettings{Bindings: map[protocol.MediaKind]*protocol.MediaBinding{protocol.MediaKindSpeech: {Provider: id, Model: p.Models[0].ID}}}
	saved := commandFixture(t, n, protocol.Command{Kind: "save_media_settings", Data: media}).Data.(protocol.MediaSettings)
	pin := protocol.SpeechBindingPin{Provider: id, ProviderRevision: p.Revision, Model: p.Models[0].ID, MediaRevision: saved.Revision}
	check := func(pin protocol.SpeechBindingPin, ok bool) {
		t.Helper()
		command := protocol.Command{Kind: "synthesize_speech", Data: protocol.CommandSynthesizeSpeechPayload{Text: "Speak.", Expected: &pin}}
		data, err := json.Marshal(command)
		if err != nil {
			t.Fatal(err)
		}
		var decoded protocol.Command
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatal(err)
		}
		result := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), decoded))
		if ok {
			if result.Fault != nil || result.Output.Kind != "speech" {
				t.Fatalf("speech failed: %v", result.Fault)
			}
		} else if result.Fault == nil || result.Fault.Code != protocol.ErrorCodeRevisionConflict {
			t.Fatalf("expected revision conflict: %v", result.Fault)
		}
		if count := calls.Load(); count != 1 {
			t.Fatalf("synthesis count: %d", count)
		}
	}
	check(pin, true)
	for _, change := range []func(*protocol.SpeechBindingPin){
		func(pin *protocol.SpeechBindingPin) { pin.AIRevision++ },
		func(pin *protocol.SpeechBindingPin) { pin.MediaRevision++ },
		func(pin *protocol.SpeechBindingPin) { pin.ProviderRevision++ },
		func(pin *protocol.SpeechBindingPin) { pin.Provider = protocol.NewProviderID() },
		func(pin *protocol.SpeechBindingPin) { pin.Model = "other" },
	} {
		changed := pin
		change(&changed)
		check(changed, false)
	}
	ai := protocol.DefaultAISettings()
	ai.Bindings[protocol.AISpeech] = protocol.AIBinding{Provider: id, Model: "other"}
	commandFixture(t, n, protocol.Command{Kind: "save_ai_settings", Data: &ai})
	check(pin, false)
	pin.AIRevision = commandFixture(t, n, protocol.Command{Kind: "read_ai_settings"}).Data.(protocol.AISettings).Revision
	check(pin, false)
}
