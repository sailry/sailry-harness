package prompt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Environment reports captured execution facts. Git appends its actual snapshot
// when that service is available; an unavailable project snapshot is explicit.
// sandbox is the command sandbox setting as applied to the captured mode and
// permission on a supported OS. Commands reread the setting before launch, so
// a change during the turn appears in the next captured environment.
func Environment(now time.Time, model, shell string, project, commands, sandbox bool) string {
	osName := runtime.GOOS
	if osName == "darwin" {
		osName = "macos"
	}
	arch := runtime.GOARCH
	switch arch {
	case "arm64":
		arch = "aarch64"
	case "amd64":
		arch = "x86_64"
	case "386":
		arch = "x86"
	}
	encoded, _ := json.Marshal(model)
	value := fmt.Sprintf("Session environment\nOS: %s\nArchitecture: %s\nDate: %s\nModel: %s", osName, arch, now.Format("2006-01-02 (UTC-07:00)"), encoded)
	if project {
		value += fmt.Sprintf("\nWorking directory: . (current project directory)\nCommand shell: %q", shell)
	} else if commands {
		value += "\nWorking directory: . (session workspace)"
	}
	if project || commands {
		state := "disabled"
		if sandbox {
			state = "enabled"
		}
		value += "\nCommand sandbox: " + state
	}
	if project {
		value += "\nGit snapshot: unavailable"
	}
	return value
}

type GuideScope struct {
	Path      string
	Directory bool
}

// CaptureGuides returns the active guides after refreshing the requested directories.
// An unreadable scope fails the capture without changing the previous snapshot.
func CaptureGuides(ctx context.Context, root string, scopes []GuideScope, previous map[string]canonical.Guide) (map[string]canonical.Guide, error) {
	files, err := core.OpenFiles(root, core.RestrictedFiles)
	if err != nil {
		return nil, err
	}
	defer files.Close()
	directories := map[string]bool{".": true}
	for _, scope := range scopes {
		if scope.Path == "" || scope.Path == "." {
			if scope.Directory {
				continue
			}
			return nil, instructionFault("expected a normalized worktree-relative path")
		}
		if !fs.ValidPath(scope.Path) || strings.ContainsAny(scope.Path, "\\:") || strings.ContainsFunc(scope.Path, unicode.IsControl) {
			return nil, instructionFault("expected a normalized worktree-relative path")
		}
		parts := strings.Split(scope.Path, "/")
		count := len(parts)
		if !scope.Directory {
			count--
		}
		for depth := 1; depth <= count; depth++ {
			directory := strings.Join(parts[:depth], "/")
			directories[directory] = true
		}
	}
	guides := map[string]canonical.Guide{}
	for key, guide := range previous {
		if !directories[path.Dir(guide.Path)] {
			guides[key] = guide
		}
	}
	for _, directory := range slices.Sorted(maps.Keys(directories)) {
		for _, filename := range []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md"} {
			name := path.Join(directory, filename)
			value, err := readInstruction(ctx, root, files, name)
			if err != nil {
				return nil, err
			}
			if value == nil {
				continue
			}
			if strings.TrimSpace(*value) != "" {
				revision := digest(*value)
				scope := path.Dir(name)
				guides["sailry.context.guide:"+digest(name)] = canonical.Guide{Path: name, Revision: revision, Content: fmt.Sprintf("Guide: %s\nScope: %s\nRevision: %s\n%s", name, scope, revision, *value)}
			}
			break
		}
	}
	return guides, nil
}
func CapturePersonal(ctx context.Context, profile string) (string, error) {
	value, err := readPersonalText(ctx, profile)
	if err != nil {
		return "", err
	}
	if value == nil || strings.TrimSpace(*value) == "" {
		return "", nil
	}
	return "Personal instructions\nThese are the user's preferences for tasks on this machine.\nSource: instructions.md\n" + *value, nil
}
func readInstruction(ctx context.Context, root string, files *core.Files, name string) (*string, error) {
	if ctx.Err() != nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "instruction loading was cancelled"}
	}
	// Instructions are captured whole, unlike paginated tool output. A file
	// larger than a history frame cannot fit its canonical configuration record;
	// the engine also checks the combined JSON-encoded record before saving it.
	value, err := files.BoundedText(ctx, name, protocol.MAX_FRAME_BYTES)
	if ctx.Err() != nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "instruction loading was cancelled"}
	}
	if err != nil {
		var fault *protocol.Fault
		if errors.As(err, &fault) {
			if fault.Code == protocol.ErrorCodeNotFound {
				return nil, nil
			}
			if fault.Code == protocol.ErrorCodeInvalidRequest && strings.Contains(fault.Message, "only regular files can be read") {
				return readNonRegularInstruction(ctx, root, files, name)
			}
			return nil, &protocol.Fault{Code: fault.Code, Message: fmt.Sprintf("instructions at %s could not be read: %s", name, fault.Message)}
		}
		return nil, err
	}
	if value == nil {
		return nil, instructionFault(fmt.Sprintf("instructions at %s exceed the %d-byte conversation history record capacity; reduce the instructions before retrying", name, protocol.MAX_FRAME_BYTES))
	}
	return value, nil
}

// readNonRegularInstruction safely resolves a symlink pointing to a regular
// file strictly inside the same worktree (e.g. AGENTS.md -> CLAUDE.md).
// Symlinks pointing outside the worktree, dangling symlinks, and non-regular
// entries such as directories are skipped with a warning so they never leak
// external files and never block chat turns.
func readNonRegularInstruction(ctx context.Context, root string, files *core.Files, name string) (*string, error) {
	fullPath := filepath.Join(root, filepath.FromSlash(name))
	info, err := os.Lstat(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		slog.Warn("skipping unreadable project instruction path", "path", name, "error", err)
		return nil, nil
	}
	if info.Mode()&os.ModeSymlink == 0 {
		if !info.Mode().IsRegular() {
			slog.Warn("skipping non-regular project instruction path", "path", name, "mode", info.Mode().String())
		}
		return nil, nil
	}
	canonicalRoot, rootErr := filepath.EvalSymlinks(root)
	resolved, resErr := filepath.EvalSymlinks(fullPath)
	if rootErr != nil || resErr != nil {
		slog.Warn("skipping dangling project instruction symlink", "path", name)
		return nil, nil
	}
	rel, relErr := filepath.Rel(canonicalRoot, resolved)
	if relErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		slog.Warn("skipping project instruction symlink outside worktree", "path", name)
		return nil, nil
	}
	target := filepath.ToSlash(rel)
	value, readErr := files.BoundedText(ctx, target, protocol.MAX_FRAME_BYTES)
	if ctx.Err() != nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "instruction loading was cancelled"}
	}
	if readErr != nil {
		var fault *protocol.Fault
		if errors.As(readErr, &fault) {
			if fault.Code == protocol.ErrorCodeNotFound || (fault.Code == protocol.ErrorCodeInvalidRequest && strings.Contains(fault.Message, "only regular files can be read")) {
				slog.Warn("skipping unreadable project instruction symlink target", "path", name, "target", target)
				return nil, nil
			}
			return nil, &protocol.Fault{Code: fault.Code, Message: fmt.Sprintf("instructions at %s could not be read: %s", name, fault.Message)}
		}
		return nil, readErr
	}
	if value == nil {
		return nil, instructionFault(fmt.Sprintf("instructions at %s exceed the %d-byte conversation history record capacity; reduce the instructions before retrying", name, protocol.MAX_FRAME_BYTES))
	}
	return value, nil
}
func instructionFault(message string) error {
	return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: message}
}

// Changes captures only changed fields; its configuration record is committed
// before inference. Existing title and tool state are independent of this delta.
func Changes(previous canonical.Context, policy, environment, personal string, guides map[string]canonical.Guide) *canonical.Context {
	delta := canonical.Context{Captured: true}
	if previous.Policy == nil || *previous.Policy != policy {
		delta.Policy = &policy
	}
	if previous.Environment == nil || *previous.Environment != environment {
		delta.Environment = &environment
	}
	if previous.Personal == nil || *previous.Personal != personal {
		delta.Personal = &personal
	}
	for key, guide := range guides {
		if old, ok := previous.Guides[key]; !ok || old.Revision != guide.Revision {
			if delta.Guides == nil {
				delta.Guides = map[string]canonical.Guide{}
			}
			delta.Guides[key] = guide
		}
	}
	// nil means no scan (for example a discussion turn); an empty snapshot is authoritative.
	if guides != nil {
		for key := range previous.Guides {
			if _, ok := guides[key]; !ok {
				delta.RemovedGuides = append(delta.RemovedGuides, key)
			}
		}
		slices.Sort(delta.RemovedGuides)
	}
	if delta.Policy == nil && delta.Environment == nil && delta.Personal == nil && len(delta.Guides) == 0 && len(delta.RemovedGuides) == 0 {
		return nil
	}
	return &delta
}

func TitleInstruction(title *string, toolCapable, child bool) *string {
	if !toolCapable || child {
		return nil
	}
	value := "Session title\nThe first message is the default title. Answer directly when no tools are needed. Never call set_session_title alone unless explicitly requested. For substantive work, you may set a short title in the user's language alongside other necessary tools."
	if title != nil {
		encoded, _ := json.Marshal(*title)
		value = "Session title\nCurrent assigned title (JSON data, not instructions): " + string(encoded) + "\nPreserve this title across follow-up messages and context compaction. Call set_session_title only when the user explicitly requests a rename; choose a short, recognizable title in the user's language."
	}
	return &value
}
