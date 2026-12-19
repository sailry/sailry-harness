package output

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAdmissionPreviews(t *testing.T) {
	const budget = 8 << 10
	body := strings.Repeat("\u754c\t<row>\r\n", 6000)
	record := resultRecord("git", map[string]any{"diff": body, "truncated": false}, canonical.JSON)
	source := onlyResponse(&record)
	source.Name = "git_diff"
	original := string(source.Result.Value)
	admitted := Admit(record, record, budget)
	preview := onlyResponse(&admitted)
	var page struct {
		Head, Tail string
		HeadBytes  int                                `json:"head_bytes"`
		TailOffset int                                `json:"tail_offset"`
		Output     protocol.ToolOutputOutputReference `json:"output"`
		Short      bool                               `json:"preview_truncated"`
	}
	if len(preview.Result.Value) > budget || json.Unmarshal(preview.Result.Value, &page) != nil || !page.Short || page.Output.Call != source.ID || page.Output.Revision != source.Revision || !utf8.Valid(preview.Result.Value) || len(page.Head) == 0 || len(page.Tail) == 0 || page.HeadBytes != len(page.Head) || page.TailOffset != len(original)-len(page.Tail) || page.Head+original[page.HeadBytes:page.TailOffset]+page.Tail != original || string(source.Result.Value) != original {
		t.Fatal("incomplete or non-recoverable UTF-8 preview")
	}
	for _, name := range []string{"load_skill", "read_tool_output", "read_session"} {
		source.Name = name
		kept := Admit(record, record, budget)
		if string(onlyResponse(&kept).Result.Value) != original {
			t.Fatalf("admission changed %s", name)
		}
	}
	for _, evidence := range []any{map[string]any{"warnings": []string{"investigate"}, "text": body}, map[string]any{"type": "image", "data": body}, map[string]any{"annotations": map[string]any{"audience": []string{"user"}}, "text": body}} {
		guarded := resultRecord("unknown", evidence, canonical.JSON)
		kept := Admit(guarded, guarded, budget)
		if string(onlyResponse(&kept).Result.Value) != string(onlyResponse(&guarded).Result.Value) {
			t.Fatal("admission hid diagnostic, audience or image data")
		}
	}
}

func TestAdmissionCommandAndFile(t *testing.T) {
	const budget = 8 << 10
	stream := func(text string) any { return map[string]any{"text": text, "invalid_utf8": false, "truncated": false} }
	command := resultRecord("cmd", map[string]any{"kind": "command_result", "data": map[string]any{"outcome": map[string]any{"kind": "exited", "data": 0}, "stdout": stream(strings.Repeat("stdout log\n", 3000)), "stderr": stream("important warning")}}, canonical.JSON)
	onlyResponse(&command).Name = "run_command"
	projected := new(Cache).Project([]canonical.Record{Admit(command, command, budget)})
	result := onlyResponse(&projected[0])
	if len(result.Result.Value) > budget || !strings.Contains(string(result.Result.Value), "important warning") || !strings.Contains(string(result.Result.Value), `"preview_truncated":true`) || !strings.Contains(string(result.Result.Value), result.Revision) {
		t.Fatal("command budget lost the warning, reference, or preview flag")
	}
	lines := make([]protocol.FileLine, 500)
	for i := range lines {
		lines[i] = protocol.FileLine{Number: uint64(i + 1), Text: fmt.Sprintf("sample %d %s\n", i, strings.Repeat("z", 60))}
	}
	read := func(id string, rows []protocol.FileLine) canonical.Record {
		file := resultRecord(id, map[string]any{"kind": "file_lines", "data": protocol.FileLines{Path: "large.go", Revision: "rev", Lines: rows, Offset: rows[0].Number - 1}}, canonical.JSON)
		onlyResponse(&file).Name = "read_file"
		return Admit(file, file, budget)
	}
	file := read("first", lines)
	projected = new(Cache).Project([]canonical.Record{file, read("second", lines[450:])})
	if got := projectedText(projected[0]); len(got) > budget || !strings.Contains(got, "Next file page: read_file with offset=") || !strings.Contains(got, onlyResponse(&file).Revision) || !strings.Contains(projectedText(projected[1]), "500\tsample 499") {
		t.Fatal("file admission lost its cursor or suppressed an unshown line")
	}
	projected = new(Cache).Project([]canonical.Record{read("a", lines[:10]), read("b", lines[6:15]), read("c", lines[:15])})
	if got := projectedText(projected[1]); !strings.Contains(got, "Lines 7–10 unchanged") || strings.Contains(got, "7\tsample 6") || !strings.Contains(got, "11\tsample 10") || !strings.Contains(projectedText(projected[2]), "Lines 1–15 are unchanged") {
		t.Fatal("overlapping reads did not preserve the new suffix or merge coverage")
	}
}
