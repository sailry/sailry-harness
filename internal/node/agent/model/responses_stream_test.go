package model

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"charm.land/fantasy"
)

func responsesEventFixture(wire string, inspect func(*http.Request)) *sdkModel {
	return &sdkModel{
		config: transportConfig{Kind: "responses", Model: "fixture-model", Endpoint: "https://api.example.test/v1", Key: "fixture-key"},
		client: &http.Client{Transport: sdkFixtureRoundTripper(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			if inspect != nil {
				inspect(req)
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(wire)), Request: req}, nil
		})},
	}
}

func TestResponsesStreamOverridesAndPreciseUsage(t *testing.T) {
	const wire = "data: " + `{"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":9007199254740993,"output_tokens":7}}}` + "\n\n"
	for _, mode := range []string{"default", "disabled", "removed"} {
		t.Run(mode, func(t *testing.T) {
			model := responsesEventFixture(wire, func(req *http.Request) {
				if req.URL.Path != "/v1/responses" || req.Header.Get("Authorization") != "Bearer fixture-key" || req.Header.Get("Content-Type") != "application/json" {
					t.Error("unexpected SDK route or headers")
				}
				var body map[string]any
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body["stream"] != true {
					t.Errorf("stream = %v, err = %v", body["stream"], err)
				}
			})
			switch mode {
			case "disabled":
				model.config.JSON = map[string]any{"stream": false}
			case "removed":
				model.config.Remove = []string{"stream"}
			}
			stream, err := model.Stream(t.Context(), fantasy.Call{})
			if err != nil {
				t.Fatal(err)
			}
			finishes := 0
			for part := range stream {
				if part.Type != fantasy.StreamPartTypeFinish || part.Usage.InputTokens != 9007199254740993 || part.Usage.OutputTokens != 7 {
					t.Fatalf("unexpected %s part, usage=%+v error=%v", part.Type, part.Usage, part.Error)
				}
				finishes++
			}
			if finishes != 1 {
				t.Fatalf("got %d finishes", finishes)
			}
		})
	}
}

// Reuse the prepared stream so the benchmark isolates SDK dispatch and SSE
// handling from history encoding, tracing and network latency.
func BenchmarkResponsesStream(b *testing.B) {
	for _, tc := range []struct{ history, deltas int }{{128, 512}, {1 << 20, 8}} {
		b.Run(fmt.Sprintf("history=%d/deltas=%d", tc.history, tc.deltas), func(b *testing.B) {
			var wire strings.Builder
			for i := range tc.deltas {
				fmt.Fprintf(&wire, `data: {"type":"response.output_text.delta","sequence_number":%d,"item_id":"msg_fixture","output_index":0,"content_index":0,"delta":"word ","logprobs":[]}`+"\n\n", i)
			}
			fmt.Fprintf(&wire, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","id":"msg_fixture","content":[{"type":"output_text","text":%q}]}],"usage":{"output_tokens":%d}}}`+"\n\n", strings.Repeat("word ", tc.deltas), tc.deltas)
			model := responsesEventFixture(wire.String(), nil)
			call := fantasy.Call{Prompt: fantasy.Prompt{{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{fantasy.TextPart{Text: strings.Repeat("x", tc.history)}}}}}
			stream, err := model.Stream(b.Context(), call)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				deltas, finishes := 0, 0
				for part := range stream {
					switch part.Type {
					case fantasy.StreamPartTypeTextDelta:
						deltas++
					case fantasy.StreamPartTypeFinish:
						finishes++
					case fantasy.StreamPartTypeError:
						b.Fatal(part.Error)
					}
				}
				if deltas != tc.deltas || finishes != 1 {
					b.Fatalf("got %d deltas and %d finishes", deltas, finishes)
				}
			}
		})
	}
}
