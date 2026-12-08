package model

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func BenchmarkBuildCall(b *testing.B) {
	provider := protocol.DefaultConversationProvider()
	provider.Api = protocol.ConversationModelApiChatCompletions
	binding := Binding{Provider: provider, Config: protocol.DefaultSessionConfig()}

	turn := protocol.NewTurnID()
	records := make([]canonical.Record, 0, 200)
	revision := strings.Repeat("a", 64)
	for i := range 50 {
		callID := fmt.Sprintf("call_%03d", i)
		records = append(records,
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User,
				canonical.Text(0, fmt.Sprintf("Inspect module %d and summarize its behavior.", i)),
			), time.Time{}),
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant,
				canonical.Block{Kind: "thinking", Data: &canonical.Thinking{Text: "Let me read the relevant file first."}},
				canonical.Block{Kind: "tool_request", Data: &canonical.ToolRequest{ID: callID, Name: "read_file", Arguments: json.RawMessage(fmt.Sprintf(`{"path":"pkg/mod_%d.go"}`, i))}},
			), time.Time{}),
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User,
				canonical.Block{Kind: "tool_response", Data: &canonical.ToolResponse{
					ID: callID, Name: "read_file", Revision: revision, Status: canonical.ToolSuccess, Format: canonical.JSON,
					Result: canonical.Payload{Value: json.RawMessage(fmt.Sprintf(`{"kind":"file_lines","data":{"path":"pkg/mod_%d.go","lines":[{"number":1,"text":"package mod%d\n"}],"size":14,"revision":"rev-%d","offset":0,"truncated":false}}`, i, i, i))},
				}},
			), time.Time{}),
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant,
				canonical.Text(0, fmt.Sprintf("Module %d declares package mod%d and exports its handler.", i, i)),
			), time.Time{}),
		)
	}
	req := Request{
		System:  "You are a concise software engineering assistant.",
		Records: records,
		Tools: []Tool{{
			Name:        "read_file",
			Description: "Read lines from a file",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}},
		}},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := BuildCall(binding, req); err != nil {
			b.Fatal(err)
		}
	}
}
