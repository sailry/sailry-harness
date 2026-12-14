package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// ProjectWorktree contains only durable resource identity, not filesystem observations.
type ProjectWorktree struct {
	Worktree protocol.Worktree
	Project  protocol.Project
}

// ProjectRemoval lists what the Node closes before a removal is recorded.
type ProjectRemoval struct {
	Terminals []protocol.TerminalInfo
	Sessions  []protocol.SessionID
}

func WorkspaceDirectory(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", invalid("worktree path must be absolute")
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", invalid("project directory is not accessible on this Node")
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", invalid("project directory is not accessible on this Node")
	}
	if !info.IsDir() {
		return "", invalid("project path is not a directory")
	}
	if !utf8.ValidString(canonical) {
		return "", invalid("project path is not UTF-8")
	}
	return canonical, nil
}

// NormalizeProjectTaskArguments strips optional "role:" / "team:" prefixes
// from role.id and team.id so callers forwarding board owner tokens (such as
// "role:<uuid>") decode cleanly as bare UUIDs while preserving unknown keys so
// strict tool argument validation still rejects unexpected fields.
func NormalizeProjectTaskArguments(raw json.RawMessage) json.RawMessage {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return raw
	}
	changed := false
	for _, spec := range [2]struct{ key, prefix string }{{"role", "role:"}, {"team", "team:"}} {
		field, ok := obj[spec.key]
		if !ok {
			continue
		}
		var ref map[string]json.RawMessage
		if json.Unmarshal(field, &ref) != nil || ref == nil {
			continue
		}
		var id string
		if rawID, hasID := ref["id"]; !hasID || json.Unmarshal(rawID, &id) != nil {
			continue
		}
		if trimmed, stripped := strings.CutPrefix(strings.TrimSpace(id), spec.prefix); stripped && trimmed != "" {
			if enc, err := json.Marshal(trimmed); err == nil {
				ref["id"] = enc
				if refEnc, err := json.Marshal(ref); err == nil {
					obj[spec.key] = refEnc
					changed = true
				}
			}
		}
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}
