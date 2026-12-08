package tokens

import (
	"encoding/json"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
)

func TestTextAndChatTokenCounting(t *testing.T) {
	t.Parallel()

	if got := Text(""); got != 0 {
		t.Fatalf("Text(\"\") = %d, want 0", got)
	}
	if ascii := Text("hello world"); ascii == 0 {
		t.Fatal("expected non-zero token count for ASCII text")
	}
	if cjk := Text("你好世界，测试中文分词计数"); cjk == 0 {
		t.Fatal("expected non-zero token count for CJK text")
	}

	// Empty chat still includes trailing reply primer (+3).
	if got := Chat("", nil); got != 3 {
		t.Fatalf("Chat(\"\", nil) = %d, want 3", got)
	}
	withSys := Chat("You are helpful.", nil)
	if withSys != Text("You are helpful.")+4+3 {
		t.Fatalf("Chat(sys, nil) = %d, want %d", withSys, Text("You are helpful.")+7)
	}

	// Hidden runtime records are excluded from Chat counts.
	hidden := canonical.Record{
		Metadata: canonical.Metadata{Runtime: &canonical.Runtime{AgentVisible: false}},
		Kind:     "message",
		Data:     &canonical.Message{Content: []canonical.Block{{Data: &canonical.TextContent{Text: "secret internal note"}}}},
	}
	if got := Chat("", []canonical.Record{hidden}); got != 3 {
		t.Fatalf("hidden record was counted: got %d, want 3", got)
	}

	// ToolRequest + ToolResponse (JSON & MCP text) + debug formatting branches.
	req := canonical.Record{
		Metadata: canonical.Metadata{Runtime: &canonical.Runtime{AgentVisible: true}},
		Kind:     "message",
		Data: &canonical.Message{Content: []canonical.Block{
			{Data: &canonical.TextContent{Text: "calling tool"}},
			{Data: &canonical.ToolRequest{
				ID:        "c1",
				Name:      "search",
				Arguments: json.RawMessage(`{"b":true,"a":null,"n":42,"arr":[1,"x"],"obj":{"k":"v"}}`),
			}},
			{Data: &canonical.ToolResponse{
				Format: canonical.JSON,
				Result: canonical.Payload{Value: json.RawMessage(`{"ok":true}`)},
			}},
			{Data: &canonical.ToolResponse{
				Format: canonical.MCP,
				Result: canonical.Payload{Value: json.RawMessage(`{"content":[{"type":"text","text":"hello"}]}`)},
			}},
			{Data: &canonical.ToolResponse{
				Format: canonical.MCPError,
				Result: canonical.Payload{Value: json.RawMessage(`{"error":"ignored"}`)},
			}},
		}},
	}
	got := Chat("sys", []canonical.Record{req})
	if got <= withSys {
		t.Fatalf("expected Chat with tool blocks (%d) > sys-only (%d)", got, withSys)
	}

	// Deterministic sorted keys in debugObject.
	wantDebug := `{"a": Null, "b": Bool(true), "c": Number(1), "d": String("s"), "e": Array [Null], "f": Object {"x": Bool(false)}}`
	gotDebug := debugObject(map[string]any{
		"f": map[string]any{"x": false},
		"e": []any{nil},
		"d": "s",
		"c": json.Number("1"),
		"b": true,
		"a": nil,
	})
	if gotDebug != wantDebug {
		t.Fatalf("debugObject = %s, want %s", gotDebug, wantDebug)
	}
}
