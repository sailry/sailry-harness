package filesnode

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/files"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLineHashParityAndParseAnchor(t *testing.T) {
	if lineHash("func main() {\n") != lineHash("func main() {\r\n") || lineHash("func main() {\n") != lineHash("func main() {") {
		t.Fatal("lineHash should be invariant across LF/CRLF/no-newline")
	}
	anchor := formatAnchor(42, "func main() {\n")
	line, hash, err := parseAnchor(anchor)
	if err != nil || line != 42 || len(hash) != 6 {
		t.Fatalf("parseAnchor(%q) = %d, %q, %v", anchor, line, hash, err)
	}
	if lineHash("d2") == lineHash("np") {
		t.Fatalf("24-bit lineHash collided for d2 and np: %s", lineHash("d2"))
	}
	for _, bad := range []string{"", "0:abcdef", "abc:123456", "1:AB1234", "1:123", "1:1234567", "-1:abcdef"} {
		if _, _, err := parseAnchor(bad); err == nil {
			t.Errorf("parseAnchor(%q) unexpectedly succeeded", bad)
		}
	}
}

func TestAttachReadFileAnchors(t *testing.T) {
	page := protocol.FileLines{
		Path:      "main.go",
		Size:      24,
		Revision:  strings.Repeat("b", 64),
		Offset:    0,
		Truncated: true,
		Lines: []protocol.FileLine{
			{Number: 1, Text: "package main\n"},
			{Number: 2, Text: "func main() {"},
		},
	}
	res := attachReadFileAnchors(context.Background(), nil, engine.ToolResult{
		Value: protocol.Output{Kind: "file_lines", Data: page},
	})
	raw, err := json.Marshal(res.Value)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Kind string `json:"kind"`
		Data struct {
			Lines []map[string]any `json:"lines"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Kind != "file_lines" || len(out.Data.Lines) != 2 {
		t.Fatalf("unexpected output: %s", raw)
	}
	if out.Data.Lines[0]["anchor"] != formatAnchor(1, "package main\n") {
		t.Fatalf("line 1 anchor = %v, want %s", out.Data.Lines[0]["anchor"], formatAnchor(1, "package main\n"))
	}
	if _, hasTruncatedAnchor := out.Data.Lines[1]["anchor"]; hasTruncatedAnchor {
		t.Fatal("mid-line truncated final line should not receive an anchor")
	}
	// Verify backward compatibility with protocol.FileLines unmarshaling.
	var decoded struct {
		Data protocol.FileLines `json:"data"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil || len(decoded.Data.Lines) != 2 {
		t.Fatalf("protocol.FileLines failed to decode anchored output: %v", err)
	}
}

func TestAnchoredEditsResolveRepeatedLinesAndRejectStale(t *testing.T) {
	dir := t.TempDir()
	content := strings.Join([]string{
		"package demo",
		"",
		"func a() {",
		"\treturn",
		"}",
		"",
		"func b() {",
		"\treturn",
		"}",
		"",
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, "demo.go"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	inv := &store.AgentInvocation{Worktree: protocol.Worktree{Path: dir}}
	lines := splitRawLines(content)

	// Edit the second "\treturn" (line 8) even though line 4 is identical.
	args, _ := json.Marshal(map[string]any{
		"path":         "demo.go",
		"start_anchor": formatAnchor(8, lines[7]),
		"new_text":     "\tprintln(\"b\")",
	})
	prepared, err := prepareEditWithInvocation(context.Background(), inv, args)
	if err != nil {
		t.Fatalf("anchored edit failed: %v", err)
	}
	var out struct {
		OldText          string `json:"old_text"`
		NewText          string `json:"new_text"`
		ExpectedRevision string `json:"expected_revision"`
	}
	if err := json.Unmarshal(prepared, &out); err != nil {
		t.Fatal(err)
	}
	if out.ExpectedRevision != "" {
		t.Fatalf("expected_revision should stay omitted for Node read-revision verification, got %q", out.ExpectedRevision)
	}
	// Explicit expected_revision is verified against current content and preserved.
	_, actualRev, err := openTargetFileText(context.Background(), inv, "demo.go")
	if err != nil {
		t.Fatal(err)
	}
	withRevArgs, _ := json.Marshal(map[string]any{
		"path":              "demo.go",
		"start_anchor":      formatAnchor(8, lines[7]),
		"new_text":          "\tprintln(\"b\")",
		"expected_revision": actualRev,
	})
	withRevPrepared, err := prepareEditWithInvocation(context.Background(), inv, withRevArgs)
	if err != nil {
		t.Fatalf("anchored edit with matching expected_revision failed: %v", err)
	}
	var withRevOut struct {
		ExpectedRevision string `json:"expected_revision"`
	}
	_ = json.Unmarshal(withRevPrepared, &withRevOut)
	if withRevOut.ExpectedRevision != actualRev {
		t.Fatalf("explicit expected_revision = %q, want %q", withRevOut.ExpectedRevision, actualRev)
	}
	staleRevArgs, _ := json.Marshal(map[string]any{
		"path":              "demo.go",
		"start_anchor":      formatAnchor(8, lines[7]),
		"new_text":          "\tprintln(\"b\")",
		"expected_revision": strings.Repeat("0", 64),
	})
	if _, err := prepareEditWithInvocation(context.Background(), inv, staleRevArgs); err == nil {
		t.Fatal("mismatched expected_revision should be rejected")
	}
	after, err := files.PrepareEdits(content, []protocol.FileEdit{{OldText: out.OldText, NewText: out.NewText}})
	if err != nil {
		t.Fatalf("PrepareEdits failed: %v", err)
	}
	if !strings.Contains(after, "func a() {\n\treturn\n}") || !strings.Contains(after, "func b() {\n\tprintln(\"b\")\n}") {
		t.Fatalf("unexpected edited content:\n%s", after)
	}

	// Delete lines 6..9 with new_text="".
	delArgs, _ := json.Marshal(map[string]any{
		"path":         "demo.go",
		"start_anchor": formatAnchor(7, lines[6]),
		"end_anchor":   formatAnchor(9, lines[8]),
		"new_text":     "",
	})
	delPrepared, err := prepareEditWithInvocation(context.Background(), inv, delArgs)
	if err != nil {
		t.Fatalf("anchored delete failed: %v", err)
	}
	var delOut struct {
		OldText string `json:"old_text"`
		NewText string `json:"new_text"`
	}
	_ = json.Unmarshal(delPrepared, &delOut)
	afterDel, err := files.PrepareEdits(content, []protocol.FileEdit{{OldText: delOut.OldText, NewText: delOut.NewText}})
	if err != nil || strings.Contains(afterDel, "func b()") {
		t.Fatalf("delete failed: err=%v\n%s", err, afterDel)
	}

	// Stale anchor must be rejected with current anchor hint.
	badHash := "000000"
	if lineHash(lines[7]) == badHash {
		badHash = "ffffff"
	}
	staleArgs, _ := json.Marshal(map[string]any{
		"path":         "demo.go",
		"start_anchor": "8:" + badHash,
		"new_text":     "\treturn",
	})
	if _, err := prepareEditWithInvocation(context.Background(), inv, staleArgs); err == nil || !strings.Contains(err.Error(), "stale anchor") || !strings.Contains(err.Error(), formatAnchor(8, lines[7])) {
		t.Fatalf("stale anchor error = %v, want stale anchor hint", err)
	}

	// Overlapping anchored edits must be rejected.
	overlapArgs, _ := json.Marshal(map[string]any{
		"path": "demo.go",
		"edits": []map[string]any{
			{"start_anchor": formatAnchor(3, lines[2]), "end_anchor": formatAnchor(5, lines[4]), "new_text": "func a() {}"},
			{"start_anchor": formatAnchor(5, lines[4]), "new_text": "}"},
		},
	})
	if _, err := prepareEditWithInvocation(context.Background(), inv, overlapArgs); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("overlapping anchors error = %v, want overlap error", err)
	}
}

func TestConcurrentHashlineAndDiagnosticsRace(t *testing.T) {
	dir := t.TempDir()
	const workers = 8
	for i := range workers {
		content := fmt.Sprintf("package demo\n\nfunc f%d() int {\n\treturn %d\n}\n", i, i)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.go", i)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("b%d.json", i)), []byte("{\"bad\": }"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	inv := &store.AgentInvocation{Worktree: protocol.Worktree{Path: dir}}
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			name := fmt.Sprintf("f%d.go", id)
			line4 := fmt.Sprintf("\treturn %d\n", id)
			anchor := formatAnchor(4, line4)
			for range 10 {
				_ = attachReadFileAnchors(context.Background(), nil, engine.ToolResult{
					Value: protocol.Output{
						Kind: "file_lines",
						Data: protocol.FileLines{
							Path: name,
							Lines: []protocol.FileLine{
								{Number: 1, Text: "package demo\n"},
								{Number: 4, Text: line4},
							},
						},
					},
				})
				args, _ := json.Marshal(map[string]any{
					"path":         name,
					"start_anchor": anchor,
					"new_text":     fmt.Sprintf("\treturn %d + 1", id),
				})
				if _, err := prepareEditWithInvocation(context.Background(), inv, args); err != nil {
					errs <- err
					return
				}
				if diags := collectPostEditDiagnostics(context.Background(), dir, []string{name}); len(diags) != 0 {
					errs <- fmt.Errorf("unexpected diagnostics for %s: %+v", name, diags)
					return
				}
				if diags := collectPostEditDiagnostics(context.Background(), dir, []string{fmt.Sprintf("b%d.json", id)}); len(diags) == 0 {
					errs <- fmt.Errorf("missing json diagnostic for b%d.json", id)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
