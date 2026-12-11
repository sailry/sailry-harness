package filesnode

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var benchSinkString string

func BenchmarkLineHash(b *testing.B) {
	line := "\treturn fmt.Errorf(\"invalid anchor %s\", anchor)\r\n"
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchSinkString = lineHash(line)
	}
}

func BenchmarkAttachReadFileAnchors(b *testing.B) {
	lines := make([]protocol.FileLine, 500)
	for i := range lines {
		lines[i] = protocol.FileLine{
			Number: uint64(i + 1),
			Text:   fmt.Sprintf("\tv%d := computeValue(%d)\n", i, i),
		}
	}
	res := engine.ToolResult{
		Value: protocol.Output{
			Kind: "file_lines",
			Data: protocol.FileLines{
				Path:     "big.go",
				Size:     14000,
				Revision: strings.Repeat("a", 64),
				Lines:    lines,
			},
		},
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = attachReadFileAnchors(ctx, nil, res)
	}
}

func BenchmarkResolveAnchoredEditRepeatedLine(b *testing.B) {
	dir := b.TempDir()
	var sb strings.Builder
	sb.WriteString("package bench\n\n")
	for i := range 125 {
		fmt.Fprintf(&sb, "func fn%d() int {\n\tx := %d\n\treturn x\n}\n", i, i)
	}
	content := sb.String()
	if err := os.WriteFile(filepath.Join(dir, "bench.go"), []byte(content), 0o600); err != nil {
		b.Fatal(err)
	}
	lines := splitRawLines(content)
	// Target a repeated "\treturn x\n" near the end of the 500-line file.
	targetIdx := len(lines) - 2
	args, _ := json.Marshal(map[string]any{
		"path":         "bench.go",
		"start_anchor": formatAnchor(uint64(targetIdx+1), lines[targetIdx]),
		"new_text":     "\treturn x + 1",
	})
	inv := &store.AgentInvocation{Worktree: protocol.Worktree{Path: dir}}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := prepareEditWithInvocation(ctx, inv, args); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPostEditDiagnosticsGoClean(b *testing.B) {
	dir := b.TempDir()
	var sb strings.Builder
	sb.WriteString("package bench\n\n")
	for i := range 100 {
		fmt.Fprintf(&sb, "func fn%d(a int) int { return a + %d }\n", i, i)
	}
	if err := os.WriteFile(filepath.Join(dir, "clean.go"), []byte(sb.String()), 0o600); err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	paths := []string{"clean.go"}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if diags := collectPostEditDiagnostics(ctx, dir, paths); len(diags) != 0 {
			b.Fatalf("unexpected diagnostics: %+v", diags)
		}
	}
}

func BenchmarkPostEditDiagnosticsGoBroken(b *testing.B) {
	dir := b.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.go"), []byte("package bench\n\nfunc bad( {\n\treturn 1\n}\n"), 0o600); err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	paths := []string{"broken.go"}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if diags := collectPostEditDiagnostics(ctx, dir, paths); len(diags) == 0 {
			b.Fatal("expected syntax diagnostic")
		}
	}
}

func BenchmarkPostEditDiagnosticsJSON(b *testing.B) {
	dir := b.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{\n  \"items\": [1, 2, ]\n}\n"), 0o600); err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	paths := []string{"bad.json"}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if diags := collectPostEditDiagnostics(ctx, dir, paths); len(diags) == 0 {
			b.Fatal("expected json diagnostic")
		}
	}
}
