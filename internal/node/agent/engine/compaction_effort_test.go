package engine

import (
	"net/http"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Check the serialized provider requests, not just the bindings used to build them.
func TestCompactionWireEffort(t *testing.T) {
	t.Run("Anthropic refusal then invalid in-place handoff", func(t *testing.T) {
		f, x, binding, provider := nativeFixture(t, protocol.ConversationModelApiAnthropic, func(w http.ResponseWriter, request wireRequest) {
			switch {
			case compacting(request):
				writeSSE(w, anthropicCompaction("null", "refusal"))
			case strings.Contains(request.raw, "Conversation History"):
				writeSSE(w, anthropicText(inPlaceHandoff))
			default:
				writeSSE(w, anthropicText("Not a handoff"))
			}
		})
		binding.Config.Effort = protocol.Effort{Kind: "high"}
		entry := &binding.Provider.Models[0]
		entry.Reasoning = true
		entry.Efforts = []protocol.Effort{{Kind: "high"}, {Kind: "low"}, {Kind: "medium"}}
		entry.Capabilities = &protocol.ConversationDiscoveryCapabilities{Anthropic: &protocol.ConversationAnthropicCapabilities{
			ThinkingTypes: map[string]bool{"adaptive": true},
			EffortLevels:  map[string]bool{"high": true, "medium": true, "low": true},
		}}
		cachedHistory(t, f, binding, f.state(), 4096)
		sendMain(t, f, x, binding, provider)
		if err := compactNow(t, f, x, binding); err != nil {
			t.Fatal(err)
		}
		sendMain(t, f, x, binding, provider)
		sent := provider.all(func(wireRequest) bool { return true })
		if len(sent) != 5 || !compacting(sent[1]) || !strings.Contains(sent[2].raw, "replaces the conversation above") || !strings.Contains(sent[3].raw, "Conversation History") {
			t.Fatalf("expected main, native, in-place, transcript, main; received %d requests", len(sent))
		}
		for i, want := range []string{"high", "low", "low", "low", "high"} {
			thinking, _ := sent[i].body["thinking"].(map[string]any)
			output, _ := sent[i].body["output_config"].(map[string]any)
			if thinking["type"] != "adaptive" || output["effort"] != want {
				t.Errorf("request %d: thinking=%v output_config=%v, want adaptive %s", i, thinking, output, want)
			}
		}
	})

	for _, mode := range []string{"focused transcript", "native window", "missing endpoint"} {
		t.Run("Responses "+mode, func(t *testing.T) {
			f, x, binding, provider := nativeFixture(t, protocol.ConversationModelApiResponses, func(w http.ResponseWriter, request wireRequest) {
				switch {
				case !compacting(request):
					writeSSE(w, responsesText(inPlaceHandoff))
				case mode == "missing endpoint":
					writeJSON(w, http.StatusNotFound, `{"error":{"message":"Not found","type":"invalid_request_error"}}`)
				default:
					writeJSON(w, http.StatusOK, compactedWindow)
				}
			})
			binding.Config.Effort = protocol.Effort{Kind: "high"}
			entry := &binding.Provider.Models[0]
			entry.Reasoning = true
			entry.Efforts = []protocol.Effort{{Kind: "high"}, {Kind: "none"}, {Kind: "low"}}
			if mode == "missing endpoint" {
				advanceRetryWaits(t, f)
			}
			sendMain(t, f, x, binding, provider)
			if mode == "focused transcript" {
				x.inv.Message.Text = "Keep the original task"
			}
			if err := compactNow(t, f, x, binding); err != nil {
				t.Fatal(err)
			}
			sendMain(t, f, x, binding, provider)
			native := provider.all(compacting)
			wantNative := map[string]int{"focused transcript": 0, "native window": 1, "missing endpoint": 2}[mode]
			if len(native) != wantNative {
				t.Fatalf("native requests=%d, want %d", len(native), wantNative)
			}
			for _, request := range native {
				if request.path != "/v1/responses/compact" || request.body["model"] != binding.Config.Model || request.body["input"] == nil {
					t.Fatalf("invalid compact request: %s", request.path)
				}
				for key := range request.body {
					switch key {
					case "model", "input", "instructions", "prompt_cache_key":
					default:
						t.Errorf("unexpected compact field %q", key)
					}
				}
			}
			sent := provider.all(func(request wireRequest) bool { return !compacting(request) })
			want := []string{"high", "none", "high"}
			if mode == "native window" {
				want = []string{"high", "high"}
			}
			if len(sent) != len(want) {
				t.Fatalf("ordinary requests=%d, want %d", len(sent), len(want))
			}
			for i, effort := range want {
				reasoning, _ := sent[i].body["reasoning"].(map[string]any)
				if sent[i].path != "/v1/responses" || reasoning["effort"] != effort {
					t.Errorf("request %d: %s reasoning=%v, want /v1/responses %s", i, sent[i].path, reasoning, effort)
				}
				if effort == "none" && !strings.Contains(sent[i].raw, "Conversation History") {
					t.Error("expected a rendered transcript")
				}
			}
		})
	}
}
