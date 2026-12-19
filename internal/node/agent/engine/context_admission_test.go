package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
	"github.com/sailry/sailry-harness/internal/node/agent/tokens"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestContextPressureAdmission(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		t.Run(fmt.Sprintf("repeated=%t", repeat), func(t *testing.T) {
			var history, previous []canonical.Record
			var cache output.Cache
			rewrites, admittedBytes, originalBytes := 0, 0, 0
			for i := range 24 {
				if repeat {
					history = append(history, pressureExchange(i, 1200, "same.go")...)
				} else {
					exchange := pressureExchange(i, 1200, "single.go")
					call := exchange[0].Message().Content[0].Data.(*canonical.ToolRequest)
					call.Name = "git_diff"
					exchange[1].Message().Content[0] = responseBlock(0, *call, ToolResult{Value: map[string]any{"diff": fmt.Sprintf("start-%d\n%send-%d", i, strings.Repeat("+sample with content\n", 2600), i)}})
					history = append(history, exchange...)
				}
				projected := pressureProjection(history, &cache, true)
				if i > 0 && !reflect.DeepEqual(previous, projected[:len(previous)]) {
					rewrites++
				}
				// Without pressure the newest batch uses only the standard renderer.
				normal := pressureProjection(history[len(history)-2:], new(output.Cache), false)
				originalBytes += len(normal[1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value)
				latest := projected[len(projected)-1].Message().Content[0].Data.(*canonical.ToolResponse)
				admittedBytes += len(latest.Result.Value)
				if repeat {
					if i > 0 && !bytes.Contains(latest.Result.Value, []byte("are unchanged")) {
						t.Fatal("a repeated read reintroduced the full file")
					}
				} else {
					source := history[len(history)-1].Message().Content[0].Data.(*canonical.ToolResponse)
					var page struct {
						Output     protocol.ToolOutputOutputReference `json:"output"`
						Head, Tail string
					}
					if len(latest.Result.Value) > admissionBytes(64000, 1) || json.Unmarshal(latest.Result.Value, &page) != nil || page.Output.Call != source.ID || page.Output.Revision != source.Revision || !strings.Contains(page.Head, fmt.Sprintf("start-%d", i)) || !strings.Contains(page.Tail, fmt.Sprintf("end-%d", i)) {
						t.Fatal("newest result lost its excerpt, tail, reference, or admission budget")
					}
				}
				previous = projected
			}
			if rewrites > 5 || repeat && rewrites != 0 || !reflect.DeepEqual(previous, pressureProjection(history, new(output.Cache), true)) {
				t.Fatalf("unstable prefix: %d changes", rewrites)
			}
			var size int
			for i := 1; i < len(previous); i += 2 {
				value := previous[i].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value
				if !json.Valid(value) {
					t.Fatal("invalid projected result")
				}
				size += len(value)
			}
			if !repeat && admittedBytes*2 >= originalBytes {
				t.Fatal("large tool admission saved less than half of incoming bytes")
			}
			t.Logf("24 batches: %d prefix changes, %d independent tool bytes, %d cumulative new tool bytes, %d final projected tool bytes, %d local chat tokens", rewrites, originalBytes, admittedBytes, size, tokens.Chat("", previous))
		})
	}
}

func TestContextPressureExplicitFoldDoesNotReopenSegment(t *testing.T) {
	var history []canonical.Record
	for i := range 7 {
		history = append(history, pressureExchange(i, 2200, fmt.Sprintf("long/path/to/file/that/exceeds/the/per/call/budget/distinct-part-%d.go", i))...)
	}
	before := pressureProjection(history, new(output.Cache), true)
	original := history[1].Message().Content[0].Data.(*canonical.ToolResponse)
	if !bytes.Contains(before[1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value, []byte(`"processed":"file_lines"`)) {
		t.Fatalf("fixture did not trigger pressure: %.160s", before[1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value)
	}
	exchange := pressureExchange(7, 1000, "single.go")
	call := exchange[0].Message().Content[0].Data.(*canonical.ToolRequest)
	call.Name = manageContextToolName
	exchange[1].Message().Content[0] = responseBlock(0, *call, ToolResult{Value: map[string]any{"action": "fold_outputs", "folded": []string{original.ID}}})
	history = append(history, exchange...)
	after := pressureProjection(history, new(output.Cache), true)
	if !reflect.DeepEqual(before, after[:len(before)]) {
		t.Fatal("folding an old receipt changed an already projected prefix")
	}
	later := pressureExchange(8, 1200, "single.go")
	later[0].Message().Content[0].Data.(*canonical.ToolRequest).ID = original.ID
	later[1].Message().Content[0].Data.(*canonical.ToolResponse).ID = original.ID
	after = pressureProjection(append(history, later...), new(output.Cache), true)
	if bytes.Contains(after[len(after)-1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value, []byte(`"processed"`)) {
		t.Fatal("future call inherited an unrelated explicit fold")
	}
}
