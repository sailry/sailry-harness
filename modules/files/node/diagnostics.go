package filesnode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/scanner"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	postEditDiagTimeout    = 1500 * time.Millisecond
	postEditMaxFiles       = 4
	postEditMaxFileBytes   = 1 << 20
	postEditMaxDiagnostics = 15
	postEditMaxBytes       = 2048
	postEditMaxStderrBytes = 4096
)

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if rem := l.max - l.buf.Len(); rem > 0 {
		if len(p) > rem {
			_, _ = l.buf.Write(p[:rem])
		} else {
			_, _ = l.buf.Write(p)
		}
	}
	return len(p), nil
}

type fileDiagnostic struct {
	Path     string `json:"path"`
	Line     int    `json:"line,omitempty"`
	Column   int    `json:"column,omitempty"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Source   string `json:"source"`
}

func attachEditDiagnostics(inv *store.AgentInvocation) func(context.Context, json.RawMessage, engine.ToolResult) engine.ToolResult {
	return func(ctx context.Context, args json.RawMessage, result engine.ToolResult) engine.ToolResult {
		if result.Failure != nil || result.ReturnedError || inv == nil || inv.Worktree.Path == "" {
			return result
		}
		paths := extractEditedPaths(args, result.Value)
		if len(paths) == 0 {
			return result
		}
		diags := collectPostEditDiagnostics(ctx, inv.Worktree.Path, paths)
		if len(diags) == 0 {
			return result
		}
		raw, err := json.Marshal(result.Value)
		if err != nil {
			return result
		}
		var out map[string]any
		if json.Unmarshal(raw, &out) != nil || out == nil {
			return result
		}
		out["diagnostics"] = diags
		result.Value = out
		return result
	}
}

func extractEditedPaths(args json.RawMessage, value any) []string {
	seen := map[string]bool{}
	var paths []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		paths = append(paths, p)
	}
	if out, ok := value.(protocol.Output); ok {
		if changes, ok := out.Data.(protocol.FileChanges); ok {
			for _, f := range changes.Files {
				if f.Status == protocol.ChangeStatusApplied && f.Kind != protocol.ChangeKindDeleted {
					add(f.Path)
				}
			}
		} else if changes, ok := out.Data.(*protocol.FileChanges); ok && changes != nil {
			for _, f := range changes.Files {
				if f.Status == protocol.ChangeStatusApplied && f.Kind != protocol.ChangeKindDeleted {
					add(f.Path)
				}
			}
		}
	}
	if len(paths) == 0 && len(args) > 0 {
		var obj struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(args, &obj) == nil && obj.Path != "" {
			add(obj.Path)
		}
	}
	return paths
}

func resolveWorktreeFile(worktree, rel string) (string, string, bool) {
	if worktree == "" || rel == "" || filepath.IsAbs(rel) {
		return "", "", false
	}
	cleanRoot := filepath.Clean(worktree)
	abs := filepath.Clean(filepath.Join(cleanRoot, filepath.FromSlash(rel)))
	r, err := filepath.Rel(cleanRoot, abs)
	if err != nil || r == "." || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", "", false
	}
	return abs, filepath.ToSlash(r), true
}

func collectPostEditDiagnostics(ctx context.Context, worktree string, paths []string) []fileDiagnostic {
	if worktree == "" || len(paths) == 0 {
		return nil
	}
	diagCtx, cancel := context.WithTimeout(ctx, postEditDiagTimeout)
	defer cancel()

	var all []fileDiagnostic
	totalBytes := 0
	checked := 0
	for _, rawPath := range paths {
		if checked >= postEditMaxFiles || len(all) >= postEditMaxDiagnostics || totalBytes >= postEditMaxBytes || diagCtx.Err() != nil {
			break
		}
		abs, rel, ok := resolveWorktreeFile(worktree, rawPath)
		if !ok {
			continue
		}
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() || info.Size() > postEditMaxFileBytes {
			continue
		}
		ext := strings.ToLower(filepath.Ext(rel))
		var diags []fileDiagnostic
		switch ext {
		case ".go":
			checked++
			diags = checkGoSyntax(abs, rel)
		case ".json":
			checked++
			diags = checkJSONSyntax(abs, rel)
		case ".py":
			checked++
			diags = checkPythonSyntax(diagCtx, worktree, rel)
		case ".js", ".mjs", ".cjs":
			checked++
			diags = checkNodeSyntax(diagCtx, worktree, rel)
		case ".sh", ".bash":
			checked++
			diags = checkBashSyntax(diagCtx, worktree, rel)
		default:
			continue
		}
		for _, d := range diags {
			if len(all) >= postEditMaxDiagnostics || totalBytes+len(d.Message) > postEditMaxBytes {
				break
			}
			all = append(all, d)
			totalBytes += len(d.Message)
		}
	}
	return all
}

func checkGoSyntax(abs, rel string) []fileDiagnostic {
	fset := token.NewFileSet()
	_, err := parser.ParseFile(fset, abs, nil, parser.AllErrors)
	if err == nil {
		return nil
	}
	var list scanner.ErrorList
	if errors.As(err, &list) {
		diags := make([]fileDiagnostic, 0, min(len(list), postEditMaxDiagnostics))
		for _, item := range list {
			if len(diags) >= postEditMaxDiagnostics {
				break
			}
			diags = append(diags, fileDiagnostic{
				Path:     rel,
				Line:     item.Pos.Line,
				Column:   item.Pos.Column,
				Severity: "error",
				Message:  item.Msg,
				Source:   "go/parser",
			})
		}
		return diags
	}
	return []fileDiagnostic{{
		Path:     rel,
		Severity: "error",
		Message:  err.Error(),
		Source:   "go/parser",
	}}
}

func checkJSONSyntax(abs, rel string) []fileDiagnostic {
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil
	}
	var v any
	err = json.Unmarshal(data, &v)
	if err == nil {
		return nil
	}
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		line, col := byteOffsetToLineCol(data, syntaxErr.Offset)
		return []fileDiagnostic{{
			Path:     rel,
			Line:     line,
			Column:   col,
			Severity: "error",
			Message:  syntaxErr.Error(),
			Source:   "json",
		}}
	}
	return []fileDiagnostic{{
		Path:     rel,
		Severity: "error",
		Message:  err.Error(),
		Source:   "json",
	}}
}

func byteOffsetToLineCol(data []byte, offset int64) (int, int) {
	if offset < 0 {
		offset = 0
	}
	if int(offset) > len(data) {
		offset = int64(len(data))
	}
	line, col := 1, 1
	for i := int64(0); i < offset; i++ {
		if data[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

var (
	pyLineRE   = regexp.MustCompile(`line (\d+)`)
	bashLineRE = regexp.MustCompile(`line (\d+):`)
)

func runSubprocessDiag(ctx context.Context, worktree, bin string, args []string, extraEnv []string) (string, bool) {
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", false
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = worktree
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	cmd.Stdout = io.Discard
	stderr := &limitedBuffer{max: postEditMaxStderrBytes}
	cmd.Stderr = stderr
	err = cmd.Run()
	if err == nil || ctx.Err() != nil {
		return "", false
	}
	msg := strings.TrimSpace(stderr.buf.String())
	if msg == "" {
		return "", false
	}
	if len(msg) > 512 {
		cut := 512
		for cut > 0 && !utf8.RuneStart(msg[cut]) {
			cut--
		}
		msg = msg[:cut]
	}
	return msg, true
}

func checkPythonSyntax(ctx context.Context, worktree, rel string) []fileDiagnostic {
	cacheDir := filepath.Join(os.TempDir(), "sailry-pycache")
	msg, failed := runSubprocessDiag(ctx, worktree, "python3", []string{"-m", "py_compile", "./" + filepath.FromSlash(rel)}, []string{"PYTHONPYCACHEPREFIX=" + cacheDir})
	if !failed {
		return nil
	}
	line := 0
	if m := pyLineRE.FindStringSubmatch(msg); len(m) == 2 {
		line, _ = strconv.Atoi(m[1])
	}
	return []fileDiagnostic{{
		Path:     rel,
		Line:     line,
		Severity: "error",
		Message:  msg,
		Source:   "python3",
	}}
}

func checkNodeSyntax(ctx context.Context, worktree, rel string) []fileDiagnostic {
	msg, failed := runSubprocessDiag(ctx, worktree, "node", []string{"--check", "./" + filepath.FromSlash(rel)}, nil)
	if !failed {
		return nil
	}
	line := 0
	firstLine, _, _ := strings.Cut(msg, "\n")
	if idx := strings.LastIndexByte(firstLine, ':'); idx >= 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(firstLine[idx+1:])); err == nil && n > 0 {
			line = n
		}
	}
	return []fileDiagnostic{{
		Path:     rel,
		Line:     line,
		Severity: "error",
		Message:  msg,
		Source:   "node",
	}}
}

func checkBashSyntax(ctx context.Context, worktree, rel string) []fileDiagnostic {
	msg, failed := runSubprocessDiag(ctx, worktree, "bash", []string{"-n", "./" + filepath.FromSlash(rel)}, nil)
	if !failed {
		return nil
	}
	line := 0
	if m := bashLineRE.FindStringSubmatch(msg); len(m) == 2 {
		line, _ = strconv.Atoi(m[1])
	}
	return []fileDiagnostic{{
		Path:     rel,
		Line:     line,
		Severity: "error",
		Message:  msg,
		Source:   "bash",
	}}
}
