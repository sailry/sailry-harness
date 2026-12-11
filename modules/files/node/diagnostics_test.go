package filesnode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPostEditDiagnosticsGoAndJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ok.go"), []byte("package demo\n\nfunc ok() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.go"), []byte("package demo\n\nfunc broken( {\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ok.json"), []byte(`{"a":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{\n  \"a\": \n}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("not code"), 0o600); err != nil {
		t.Fatal(err)
	}

	if diags := collectPostEditDiagnostics(context.Background(), dir, []string{"ok.go", "ok.json", "notes.txt", "../escape.go"}); len(diags) != 0 {
		t.Fatalf("clean/ignored files produced diagnostics: %+v", diags)
	}

	goDiags := collectPostEditDiagnostics(context.Background(), dir, []string{"bad.go"})
	if len(goDiags) == 0 || goDiags[0].Source != "go/parser" || goDiags[0].Line != 3 {
		t.Fatalf("bad.go diagnostics = %+v, want go/parser error on line 3", goDiags)
	}

	jsonDiags := collectPostEditDiagnostics(context.Background(), dir, []string{"bad.json"})
	if len(jsonDiags) == 0 || jsonDiags[0].Source != "json" || jsonDiags[0].Line != 3 {
		t.Fatalf("bad.json diagnostics = %+v, want json error on line 3", jsonDiags)
	}

	// attachEditDiagnostics attaches diagnostics only when errors exist.
	inv := &store.AgentInvocation{Worktree: protocol.Worktree{Path: dir}}
	format := attachEditDiagnostics(inv)
	cleanRes := format(context.Background(), json.RawMessage(`{"path":"ok.go"}`), engine.ToolResult{
		Value: protocol.Output{Kind: "file_changes", Data: protocol.FileChanges{
			Status: protocol.ChangesStatusApplied,
			Files:  []protocol.ChangedFile{{Path: "ok.go", Kind: protocol.ChangeKindModified, Status: protocol.ChangeStatusApplied}},
		}},
	})
	cleanRaw, _ := json.Marshal(cleanRes.Value)
	if string(cleanRaw) == "" || json.Valid(cleanRaw) && (len(cleanRaw) > 0 && (func() bool {
		var m map[string]any
		_ = json.Unmarshal(cleanRaw, &m)
		_, has := m["diagnostics"]
		return has
	})()) {
		t.Fatalf("clean edit should not include diagnostics: %s", cleanRaw)
	}

	badRes := format(context.Background(), json.RawMessage(`{"path":"bad.go"}`), engine.ToolResult{
		Value: protocol.Output{Kind: "file_changes", Data: protocol.FileChanges{
			Status: protocol.ChangesStatusApplied,
			Files:  []protocol.ChangedFile{{Path: "bad.go", Kind: protocol.ChangeKindModified, Status: protocol.ChangeStatusApplied}},
		}},
	})
	badRaw, _ := json.Marshal(badRes.Value)
	var badMap map[string]any
	if err := json.Unmarshal(badRaw, &badMap); err != nil {
		t.Fatal(err)
	}
	if _, ok := badMap["diagnostics"]; !ok {
		t.Fatalf("broken edit missing diagnostics: %s", badRaw)
	}
}
