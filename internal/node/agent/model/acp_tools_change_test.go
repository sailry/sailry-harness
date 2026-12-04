package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/program"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestACPUpdatesToolsInTheSameSession(t *testing.T) {
	t.Parallel()
	read := Tool{Name: "read_file", Description: "Read a file.", InputSchema: map[string]any{"type": "object"}}
	search := Tool{Name: "search_project", Description: "Search the project.", InputSchema: map[string]any{"type": "object"}}
	readRange := read
	readRange.InputSchema = map[string]any{"type": "object", "properties": map[string]any{"offset": map[string]any{"type": "integer"}}}

	steps := []struct {
		input   string
		tools   []Tool
		changed bool
		restart bool
	}{
		{input: "Find the project overview.", tools: []Tool{read}},
		{input: "Find related documents.", tools: []Tool{read, search}, changed: true},
		{input: "Inspect the next section.", tools: []Tool{readRange, search}, changed: true},
		{input: "Check the last paragraph.", tools: []Tool{readRange}, changed: true},
		{input: "Read its introduction.", tools: []Tool{readRange}, restart: true},
		{input: "Summarize from memory.", changed: true, restart: true},
		{input: "Give the summary a title."},
		{input: "Look for an appendix.", tools: []Tool{search}, changed: true},
	}
	for _, scenario := range []string{"meta,resume", "resume"} {
		t.Run(scenario, func(t *testing.T) {
			const system = "Answer in short sentences."
			fixture := acpFixtureModel(t, scenario, nil, nil)
			var history []canonical.Record
			for i, step := range steps {
				if step.restart {
					// Only the adapter's on-disk session record survives a Node restart.
					capture := fixture.model.capture
					capture.Pool.Close()
					capture.Pool = program.NewPool(2, time.Minute)
					t.Cleanup(capture.Pool.Close)
					model, err := NewACP(fixture.model.binding, capture)
					if err != nil {
						t.Fatal(err)
					}
					fixture.model = model.(*acpModel)
				}
				turn := protocol.NewTurnID()
				history = append(history, canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, step.input)), time.Time{}))
				fixture.streamReply(Request{System: system, Records: history, Tools: step.tools}, "ok")
				history = append(history, canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Text(0, "ok")), time.Time{}))

				prompt := fixture.prompt(i)
				if got := len(fixture.received("session/new")); got != 1 {
					t.Fatalf("step %d (%s) opened %d sessions: %q", i, step.input, got, prompt)
				}
				if !strings.HasSuffix(prompt, step.input) {
					t.Fatalf("step %d omitted the current input: %q", i, prompt)
				}
				if i == 0 {
					initial := prompt
					if scenario == "meta,resume" {
						created := fixture.received("session/new")[0]["params"].(map[string]any)
						initial = created["_meta"].(map[string]any)["vendor"].(map[string]any)["systemPrompt"].(map[string]any)["append"].(string)
					}
					if !strings.Contains(initial, system) || !strings.Contains(initial, acpDiscipline) {
						t.Fatalf("opening omitted the caller's system text or tool discipline: %q", initial)
					}
					checkACPDeclaredTools(t, initial, step.tools)
					continue
				}
				if strings.Contains(prompt, steps[0].input) || strings.Contains(prompt, system) || strings.Contains(prompt, "[ASSISTANT]") {
					t.Fatalf("step %d replayed earlier context: %q", i, prompt)
				}
				switch {
				case step.changed && len(step.tools) > 0:
					checkACPDeclaredTools(t, prompt, step.tools)
				case step.changed:
					if !strings.Contains(strings.ToLower(prompt), "no host tools") || strings.Contains(prompt, read.Name) || strings.Contains(prompt, search.Name) {
						t.Fatalf("step %d failed to withdraw the host tools: %q", i, prompt)
					}
				case len(step.tools) > 0:
					if strings.Contains(prompt, "</available_tools>") || !strings.Contains(prompt, read.Name) {
						t.Fatalf("step %d expected only a reminder for the unchanged tools: %q", i, prompt)
					}
				default:
					if prompt != step.input {
						t.Fatalf("step %d repeated the tool withdrawal: %q", i, prompt)
					}
				}
			}
			if got := len(fixture.received("session/resume")); got != 2 {
				t.Fatalf("two Node restarts resumed the session %d times", got)
			}
		})
	}
}

func checkACPDeclaredTools(t *testing.T, text string, want []Tool) {
	t.Helper()
	// The protocol itself also refers to <available_tools>. The last opening
	// tag introduces the JSON declarations that the agent actually receives.
	const open, close = "<available_tools>", "</available_tools>"
	index := strings.LastIndex(text, open)
	if index < 0 || strings.Count(text, close) != 1 || !strings.Contains(text, acpToolProtocol) {
		t.Fatalf("missing the tool protocol or its current declarations: %q", text)
	}
	raw, _, _ := strings.Cut(text[index+len(open):], close)
	var declared []struct {
		Name, Description string
		Parameters        map[string]any
	}
	if err := json.Unmarshal([]byte(raw), &declared); err != nil {
		t.Fatalf("invalid tool declarations: %v: %q", err, raw)
	}
	if len(declared) != len(want) {
		t.Fatalf("got %d tool declarations, want %d: %s", len(declared), len(want), raw)
	}
	for _, tool := range want {
		found := false
		for _, entry := range declared {
			if entry.Name == tool.Name && entry.Description == tool.Description && reflect.DeepEqual(entry.Parameters, tool.InputSchema) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing the current declaration of %q: %s", tool.Name, raw)
		}
	}
}

func TestACPToolChangesStillReplayChangedContext(t *testing.T) {
	t.Parallel()
	const original = "Explain the project."
	for _, tc := range []struct {
		name, system, opening string
	}{
		{"caller changed system", "Use a different policy.", "hi"},
		{"caller edited history", original, "edited opening"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := acpFixtureModel(t, "meta,resume", nil, nil)
			first := fixture.run(t.Context(), acpRequest(t, original, acpUser, "read_file"), nil)
			if first.failure != nil || first.text != "ok" {
				t.Fatalf("opening reply = %#v", first)
			}
			history := `[{"role":"user","parts":[{"kind":"text","text":"` + tc.opening + `"}]},
				{"role":"assistant","parts":[{"kind":"text","text":"ok"}]},
				{"role":"user","parts":[{"kind":"text","text":"next question"}]}]`
			secondRequest := acpRequest(t, tc.system, history, "search_project")
			next := fixture.run(t.Context(), secondRequest, nil)
			if next.failure != nil || next.text != "ok" {
				t.Fatalf("second reply = %#v", next)
			}
			sessions := fixture.received("session/new")
			wantPrompt := "[USER]\n" + tc.opening + "\n\n[ASSISTANT]\nok\n\n" + acpSystemPrefix + acpToolReminder(secondRequest.Tools) + acpSystemSuffix + "next question"
			if len(sessions) != 2 || fixture.prompt(1) != wantPrompt {
				t.Fatalf("changed context opened %d sessions, second prompt = %q", len(sessions), fixture.prompt(1))
			}
			created := sessions[1]["params"].(map[string]any)
			system := created["_meta"].(map[string]any)["vendor"].(map[string]any)["systemPrompt"].(map[string]any)["append"].(string)
			if !strings.Contains(system, tc.system) || strings.Contains(system, "read_file") || !strings.Contains(system, `"name":"search_project"`) {
				t.Fatalf("new session received the wrong system or tools: %q", system)
			}
		})
	}
}
