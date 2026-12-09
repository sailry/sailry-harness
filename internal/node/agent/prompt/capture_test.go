package prompt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func instructionDirectory(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func writeInstruction(t *testing.T, root, name string, content []byte) {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureInstructionsBeyondToolPage(t *testing.T) {
	root := instructionDirectory(t)
	content := strings.Repeat("Keep the declared task scope.\n", 5000) + "Full instruction tail: 规则。\n"
	if len(content) <= protocol.MAX_FILE_BYTES {
		t.Fatal("fixture does not exceed the tool page limit")
	}
	writeInstruction(t, root, "AGENTS.md", []byte(content))
	writeInstruction(t, root, "instructions.md", []byte(content))
	guides, err := CaptureGuides(t.Context(), root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	guide := guides["sailry.context.guide:"+digest("AGENTS.md")]
	if len(guides) != 1 || guide.Path != "AGENTS.md" || guide.Revision != digest(content) || !strings.HasSuffix(guide.Content, content) {
		t.Fatal("large project instructions were omitted, shortened or assigned a partial revision")
	}
	personal, err := CapturePersonal(t.Context(), root)
	if err != nil || !strings.HasSuffix(personal, content) {
		t.Fatalf("large personal instructions were not captured whole: %v", err)
	}
}

func TestCaptureGuidePrecedenceAndScopes(t *testing.T) {
	root := instructionDirectory(t)
	for name, content := range map[string]string{
		"AGENTS.md":          "Root guide",
		"CLAUDE.md":          "Unused root fallback",
		"src/CLAUDE.md":      "Source guide",
		"src/GEMINI.md":      "Unused source fallback",
		"src/deep/AGENTS.md": "Deep guide",
		"other/AGENTS.md":    "Unrelated guide",
	} {
		writeInstruction(t, root, name, []byte(content))
	}
	guides, err := CaptureGuides(t.Context(), root, []GuideScope{{Path: "src/deep/file.go"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(guides) != 3 {
		t.Fatalf("captured %d guides, want three applicable scopes", len(guides))
	}
	for _, name := range []string{"AGENTS.md", "src/CLAUDE.md", "src/deep/AGENTS.md"} {
		if guide := guides["sailry.context.guide:"+digest(name)]; guide.Path != name {
			t.Fatalf("missing applicable guide %s", name)
		}
	}
	writeInstruction(t, root, "AGENTS.md", []byte(" \n\t"))
	previous := guides
	guides, err = CaptureGuides(t.Context(), root, nil, previous)
	if err != nil || len(guides) != 2 {
		t.Fatalf("root refresh should retain only the two unscanned guides: %v, %v", guides, err)
	}
	unchanged := ""
	state := canonical.Context{Policy: &unchanged, Environment: &unchanged, Personal: &unchanged, Guides: previous}
	rootKey := "sailry.context.guide:" + digest("AGENTS.md")
	delta := Changes(state, "", "", "", guides)
	if delta == nil || len(delta.Guides) != 0 || len(delta.RemovedGuides) != 1 || delta.RemovedGuides[0] != rootKey {
		t.Fatalf("blank root guide must retire only the root, without selecting a fallback: %+v", delta)
	}
	if delta := Changes(state, "", "", "", nil); delta != nil {
		t.Fatalf("skipping capture changed the previous snapshot: %+v", delta)
	}
	writeInstruction(t, root, "src/deep/AGENTS.md", []byte("bad\xff"))
	if partial, err := CaptureGuides(t.Context(), root, []GuideScope{{Path: "src/deep", Directory: true}}, previous); err == nil || partial != nil || len(previous) != 3 {
		t.Fatalf("failed scan returned a partial snapshot or changed the previous one: %v, %v", partial, err)
	}
}

func TestCaptureInstructionReadBoundaries(t *testing.T) {
	for _, row := range []struct {
		name, content, want string
	}{
		{"invalid UTF-8", "bad\xfftext", "not UTF-8 text"},
		{"binary", "bad\x00text", "binary file"},
	} {
		t.Run(row.name, func(t *testing.T) {
			root := instructionDirectory(t)
			writeInstruction(t, root, "AGENTS.md", []byte(row.content))
			writeInstruction(t, root, "CLAUDE.md", []byte("Must not replace unreadable instructions"))
			_, err := CaptureGuides(t.Context(), root, nil, nil)
			var fault *protocol.Fault
			if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeInvalidRequest || !strings.Contains(fault.Message, row.want) || !strings.Contains(fault.Message, "AGENTS.md") {
				t.Fatalf("instruction read error = %v", err)
			}
		})
	}
	t.Run("history capacity", func(t *testing.T) {
		root := instructionDirectory(t)
		writeInstruction(t, root, "AGENTS.md", nil)
		if err := os.Truncate(filepath.Join(root, "AGENTS.md"), protocol.MAX_FRAME_BYTES+1); err != nil {
			t.Fatal(err)
		}
		writeInstruction(t, root, "CLAUDE.md", []byte("Must not replace oversized instructions"))
		_, err := CaptureGuides(t.Context(), root, nil, nil)
		var fault *protocol.Fault
		if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeInvalidRequest || !strings.Contains(fault.Message, "AGENTS.md") || !strings.Contains(fault.Message, "conversation history record capacity") {
			t.Fatalf("oversized instruction error = %v", err)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		root := instructionDirectory(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := CaptureGuides(ctx, root, nil, nil)
		var fault *protocol.Fault
		if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeCancelled {
			t.Fatalf("cancelled instruction read = %v", err)
		}
	})
	t.Run("confined", func(t *testing.T) {
		root, outside := instructionDirectory(t), instructionDirectory(t)
		writeInstruction(t, outside, "guide.md", []byte("Outside the worktree"))
		if err := os.Symlink(filepath.Join(outside, "guide.md"), filepath.Join(root, "AGENTS.md")); err != nil {
			t.Skipf("symbolic link fixture unavailable: %v", err)
		}
		guides, err := CaptureGuides(t.Context(), root, nil, nil)
		if err != nil {
			t.Fatalf("outside symlink blocked chat: %v", err)
		}
		if len(guides) != 0 {
			t.Fatalf("instructions escaped the captured worktree: %+v", guides)
		}
	})
	t.Run("in-worktree symlink", func(t *testing.T) {
		root := instructionDirectory(t)
		writeInstruction(t, root, "docs/guide.md", []byte("Shared worktree guide"))
		if err := os.Symlink("docs/guide.md", filepath.Join(root, "AGENTS.md")); err != nil {
			t.Skipf("symbolic link fixture unavailable: %v", err)
		}
		guides, err := CaptureGuides(t.Context(), root, nil, nil)
		if err != nil {
			t.Fatalf("in-worktree symlink failed: %v", err)
		}
		guide := guides["sailry.context.guide:"+digest("AGENTS.md")]
		if len(guides) != 1 || guide.Path != "AGENTS.md" || !strings.HasSuffix(guide.Content, "Shared worktree guide") {
			t.Fatalf("in-worktree symlink guides = %+v", guides)
		}
	})
	t.Run("dangling symlink falls through", func(t *testing.T) {
		root := instructionDirectory(t)
		writeInstruction(t, root, "CLAUDE.md", []byte("Fallback claude guide"))
		if err := os.Symlink(filepath.Join(root, "missing-target.md"), filepath.Join(root, "AGENTS.md")); err != nil {
			t.Skipf("symbolic link fixture unavailable: %v", err)
		}
		guides, err := CaptureGuides(t.Context(), root, nil, nil)
		if err != nil {
			t.Fatalf("dangling symlink failed: %v", err)
		}
		guide := guides["sailry.context.guide:"+digest("CLAUDE.md")]
		if len(guides) != 1 || guide.Path != "CLAUDE.md" || !strings.HasSuffix(guide.Content, "Fallback claude guide") {
			t.Fatalf("dangling symlink fallback guides = %+v", guides)
		}
	})
	t.Run("directory instruction skipped", func(t *testing.T) {
		root := instructionDirectory(t)
		if err := os.MkdirAll(filepath.Join(root, "AGENTS.md"), 0o755); err != nil {
			t.Fatal(err)
		}
		guides, err := CaptureGuides(t.Context(), root, nil, nil)
		if err != nil || len(guides) != 0 {
			t.Fatalf("directory instruction = %+v, %v", guides, err)
		}
	})
	t.Run("invalid scope", func(t *testing.T) {
		if _, err := CaptureGuides(t.Context(), instructionDirectory(t), []GuideScope{{Path: "../outside"}}, nil); err == nil {
			t.Fatal("parent scope was admitted")
		}
	})
	t.Run("absent", func(t *testing.T) {
		root := instructionDirectory(t)
		guides, err := CaptureGuides(t.Context(), root, nil, nil)
		if err != nil || len(guides) != 0 {
			t.Fatalf("absent guides = %v, %v", guides, err)
		}
		personal, err := CapturePersonal(t.Context(), root)
		if err != nil || personal != "" {
			t.Fatalf("absent personal instructions = %q, %v", personal, err)
		}
	})
}

func TestEnvironmentReportsCommandSandbox(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)
	for _, sandbox := range []bool{false, true} {
		want := "\nCommand sandbox: disabled"
		if sandbox {
			want = "\nCommand sandbox: enabled"
		}
		if value := Environment(now, "model", "/bin/sh", true, false, sandbox); !strings.Contains(value, want+"\nGit snapshot: unavailable") {
			t.Fatalf("project sandbox=%t: %q", sandbox, value)
		}
		if value := Environment(now, "model", "/bin/sh", false, true, sandbox); !strings.Contains(value, "\nWorking directory: . (session workspace)"+want) || strings.Contains(value, "Git snapshot:") {
			t.Fatalf("session sandbox=%t: %q", sandbox, value)
		}
	}
	if value := Environment(now, "model", "/bin/sh", false, false, true); strings.Contains(value, "Command sandbox:") || strings.Contains(value, "Working directory:") {
		t.Fatalf("an environment without workspace commands reported command context: %q", value)
	}
}
