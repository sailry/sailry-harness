package engine

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Only the fixture's HTTP destination changes after admission and model selection.
func persistentResponsesFixture(t *testing.T, handler http.HandlerFunc, tools ...Tool) (*engineFixture, protocol.TurnID) {
	t.Helper()
	f := newFixture(t, nil, tools...)
	const name = "gpt-6.3-astra"
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		if err := addAddressedFixtureModel(f, db, name); err != nil {
			return err
		}
		_, err := db.ExecContext(f.ctx, `UPDATE providers SET body=json_set(body,'$.provider.api','responses','$.provider.endpoint','https://api.openai.com/v1')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	config := f.session.Config
	config.Model = name
	f.session = f.command("set_session_config", &protocol.CommandSetSessionConfigPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Config: config}).Data.(protocol.Session)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	f.r.model = func(ctx context.Context, binding model.Binding) (fantasy.LanguageModel, error) {
		binding.Provider.Endpoint = server.URL + "/v1"
		return model.New(ctx, binding)
	}
	f.start()
	in := protocol.DefaultConversationInput()
	in.Text, in.LongTask = "Check the result", true
	out := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: in})
	return f, out.Data.(protocol.QueuedTurn).ID
}

func TestPersistentResponsesToolContinuation(t *testing.T) {
	t.Parallel()
	var effects, requests atomic.Int32
	probe := objectTool("probe", true, true, func(context.Context, canonical.ToolRequest) ToolResult {
		effects.Add(1)
		return ToolResult{Value: map[string]bool{"saved": true}}
	})

	deadline := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	first := fmt.Sprintf(`[{"type":"reasoning_deadline","id":"rd_1","deadline":"%s","reason":"activated"},{"type":"reasoning","id":"rs_1","encrypted_content":"opaque-state","summary":[]},{"type":"message","id":"m_1","phase":"commentary","role":"assistant","content":[{"type":"output_text","text":"Reading.","annotations":[]}]},{"type":"function_call","id":"fc_1","name":"probe","call_id":"once","arguments":"{}","status":"completed"}]`, deadline)
	const final = `[{"type":"message","id":"m_2","phase":"final_answer","role":"assistant","content":[{"type":"output_text","text":"Done","annotations":[]}]}]`
	captured := make(chan []byte, 3)
	f, turn := persistentResponsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		output := final
		n := requests.Add(1)
		if n == 1 {
			output = first
		}
		if n <= 3 {
			captured <- raw
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: "+`{"type":"response.completed","response":{"id":"resp_%d","object":"response","model":"gpt-6.3-astra","status":"completed","output":%s,"usage":{"input_tokens":12,"output_tokens":3}}}`+"\n\n", n, output)
	}, probe)
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	if requests.Load() != 2 || effects.Load() != 1 {
		t.Fatalf("requests=%d effects=%d", requests.Load(), effects.Load())
	}
	var inputs [2][]map[string]any
	for i := range inputs {
		raw := <-captured
		var body struct {
			Input []map[string]any `json:"input"`
		}
		if !bytes.Contains(raw, []byte(`"persistent":{"deadline":"24h"}`)) || !bytes.Contains(raw, []byte(`{"type":"clock"}`)) {
			t.Fatalf("request %d lost persistent reasoning", i+1)
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(clockTimeTool)) || bytes.Contains(raw, []byte(clockSleepTool)) || bytes.Contains(raw, []byte("runtime-meter")) {
			t.Fatal("hosted timing was duplicated")
		}
		var directives int
		for _, item := range body.Input {
			if item["role"] == "developer" {
				payload, _ := json.Marshal(item)
				if bytes.Contains(payload, []byte("Long task for this turn only")) {
					directives++
				}
			}
		}
		if directives != 1 {
			t.Fatalf("request %d has %d long task directives", i, directives)
		}
		inputs[i] = body.Input
	}
	var output []map[string]any
	if err := json.Unmarshal([]byte(first), &output); err != nil {
		t.Fatal(err)
	}
	prefix := append(inputs[0], output...)
	if len(inputs[1]) <= len(prefix) || !reflect.DeepEqual(inputs[1][:len(prefix)], prefix) ||
		inputs[1][len(prefix)]["type"] != "function_call_output" || inputs[1][len(prefix)]["call_id"] != "once" {
		t.Fatal("history or the completed tool result was not replayed in order")
	}
	f.waitRun(f.submit("Normal follow-up"), protocol.ConversationStatusCompleted)
	if requests.Load() != 3 || effects.Load() != 1 {
		t.Fatal("ordinary follow-up repeated a tool or an inference")
	}
	raw := <-captured
	for _, leaked := range []string{`"persistent":{"deadline"`, `{"type":"clock"}`, "opaque-state", "reasoning_deadline"} {
		if bytes.Contains(raw, []byte(leaked)) {
			t.Errorf("ordinary turn reused %s", leaked)
		}
	}
}

func TestPersistentResponsesRejected(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	f, turn := persistentResponsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		n := requests.Add(1)
		if bytes.Contains(raw, []byte(`"persistent":{"deadline":"24h"}`)) != (n <= 2) ||
			bytes.Contains(raw, []byte(`{"type":"clock"}`)) != (n <= 2) {
			t.Errorf("request %d used the wrong reasoning mode", n)
		}
		if n == 1 {
			http.Error(w, "gateway temporarily unavailable", http.StatusBadGateway)
			return
		}
		if n == 2 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":"unsupported_parameter","param":"reasoning.experimental.persistent","message":"Unsupported parameter"}}`)
			return
		}
		// A later empty reply must retain the fallback chosen after the
		// gateway recovered and the first explicit rejection arrived.
		output := "[]"
		if n > 3 {
			output = `[{"type":"message","id":"m","role":"assistant","content":[{"type":"output_text","text":"Done","annotations":[]}]}]`
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: "+`{"type":"response.completed","response":{"id":"resp_%d","object":"response","status":"completed","output":%s}}`+"\n\n", n, output)
	})
	f.advanceRetries(3)
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	if requests.Load() != 4 {
		t.Fatalf("unexpected request count %d", requests.Load())
	}
}
