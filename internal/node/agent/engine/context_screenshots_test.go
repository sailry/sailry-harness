package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestContextPressureScreenshots(t *testing.T) {
	var history []canonical.Record
	var warm output.Cache
	project := func(cache *output.Cache, canRead bool) []canonical.Record {
		t.Helper()
		projected := model.VisibleAnsweredRecords(history)
		if err := new(Runtime).hydrateModelToolResults(t.Context(), projected); err != nil {
			t.Fatal(err)
		}
		if canRead {
			projectContextPressure(projected, history, []fantasy.FunctionTool{{Name: "read_tool_output"}})
		}
		return cache.Project(projected)
	}
	var previous []canonical.Record
	changes := 0
	for i := range 18 {
		exchange := pressureExchange(i, 1000, "unused")
		call := exchange[0].Message().Content[0].Data.(*canonical.ToolRequest)
		call.Name = "browser_screenshot"
		kind := "browser"
		if i == 0 {
			kind = "office_content"
		}
		if i == 1 {
			kind = "file_image"
		}
		block := responseBlock(0, *call, ToolResult{Value: map[string]any{"kind": kind, "data": map[string]any{"text": fmt.Sprintf("page-%d", i), "inline_data": []any{map[string]any{"mime_type": "image/png", "data": nil}}}}})
		tool := block.Data.(*canonical.ToolResponse)
		tool.Result.Assets = []canonical.BinarySlot{{Pointer: "/data/inline_data/0/data", Encoding: canonical.Base64, Asset: canonical.AssetRef{Digest: fmt.Sprintf("digest-%d", i), Mime: "image/png", Size: 1 << 20}}}
		exchange[1].Message().Content[0] = block
		history = append(history, exchange...)
		before, _ := json.Marshal(history)
		got := project(&warm, true)
		if i > 0 && !reflect.DeepEqual(previous, got[:len(previous)]) {
			changes++
		}
		if !reflect.DeepEqual(got, project(new(output.Cache), true)) {
			t.Fatal("cold and warm image histories differ")
		}
		previous = got
		after, _ := json.Marshal(history)
		if !bytes.Equal(before, after) {
			t.Fatal("canonical image slots changed")
		}
	}
	baseline := project(new(output.Cache), false)
	count := 0
	for i := range 18 {
		j := 2*i + 1
		stored := history[j].Message().Content[0].Data.(*canonical.ToolResponse)
		projected := previous[j].Message().Content[0].Data.(*canonical.ToolResponse)
		if len(baseline[j].Message().Content[0].Data.(*canonical.ToolResponse).Attachments) != 1 {
			t.Fatal("unrecoverable screenshot was dropped")
		}
		if i < 2 || i >= 16 {
			if !reflect.DeepEqual(baseline[j], previous[j]) {
				t.Fatal("recent, file or office media changed")
			}
			if i >= 16 {
				count++
			}
			continue
		}
		var receipt struct {
			Output     protocol.ToolOutputOutputReference `json:"output"`
			Screenshot struct {
				Digest string `json:"digest"`
			} `json:"screenshot_omitted"`
		}
		if len(projected.Attachments) != 0 || json.Unmarshal(projected.Result.Value, &receipt) != nil || receipt.Output.Call != stored.ID || receipt.Output.Revision != stored.Revision || receipt.Screenshot.Digest != stored.Result.Assets[0].Asset.Digest || !bytes.Contains(projected.Result.Value, []byte(fmt.Sprintf(`"text":"page-%d"`, i))) {
			t.Fatalf("lost screenshot receipt or browser text at %d", i)
		}
	}
	if changes != 2 {
		t.Fatalf("expected two grouped screenshot history updates, got %d", changes)
	}
	t.Logf("16 x 1 MiB screenshots: %d sent, %d prefix changes; file and office images intact", count, changes)
}
