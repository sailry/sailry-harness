package filesnode

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

const hexDigits = "0123456789abcdef"

// lineHash computes a compact 6-hex-character (24-bit) FNV-1a content hash for
// a single line without heap allocations, ignoring trailing LF/CRLF so anchors
// are stable across newline conventions.
func lineHash(text string) string {
	trimmed := strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r")
	var h uint32 = 2166136261
	for i := 0; i < len(trimmed); i++ {
		h ^= uint32(trimmed[i])
		h *= 16777619
	}
	v := h ^ (h >> 24)
	var out [6]byte
	out[0] = hexDigits[(v>>20)&0xf]
	out[1] = hexDigits[(v>>16)&0xf]
	out[2] = hexDigits[(v>>12)&0xf]
	out[3] = hexDigits[(v>>8)&0xf]
	out[4] = hexDigits[(v>>4)&0xf]
	out[5] = hexDigits[v&0xf]
	return string(out[:])
}

func isUniqueSubstring(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	first := strings.Index(haystack, needle)
	if first < 0 {
		return false
	}
	return !strings.Contains(haystack[first+1:], needle)
}

func formatAnchor(lineNumber uint64, text string) string {
	return fmt.Sprintf("%d:%s", lineNumber, lineHash(text))
}

func parseAnchor(raw string) (uint64, string, error) {
	s := strings.TrimSpace(raw)
	lineStr, hash, ok := strings.Cut(s, ":")
	if !ok || lineStr == "" || len(hash) != 6 {
		return 0, "", invalid("anchor must be formatted as '<line>:<6-hex>', e.g. '42:a3f91c'")
	}
	lineNum, err := strconv.ParseUint(lineStr, 10, 64)
	if err != nil || lineNum == 0 {
		return 0, "", invalid("anchor line number must be a positive integer")
	}
	for i := 0; i < 6; i++ {
		c := hash[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return 0, "", invalid("anchor hash must be 6 lowercase hex characters")
		}
	}
	return lineNum, hash, nil
}

func splitRawLines(text string) []string {
	if text == "" {
		return nil
	}
	var lines []string
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			lines = append(lines, text[start:i+1])
			start = i + 1
		}
	}
	if start < len(text) {
		lines = append(lines, text[start:])
	}
	return lines
}

// attachReadFileAnchors enriches read_file line entries with content-hash
// anchors ("<line>:<6-hex>") for stale-safe anchored editing.
func attachReadFileAnchors(_ context.Context, _ json.RawMessage, result engine.ToolResult) engine.ToolResult {
	if result.Failure != nil || result.ReturnedError || result.Value == nil {
		return result
	}
	var page protocol.FileLines
	switch v := result.Value.(type) {
	case protocol.Output:
		if v.Kind != "file_lines" {
			return result
		}
		switch d := v.Data.(type) {
		case protocol.FileLines:
			page = d
		case *protocol.FileLines:
			if d == nil {
				return result
			}
			page = *d
		default:
			return result
		}
	default:
		return result
	}
	lines := make([]map[string]any, len(page.Lines))
	for i, line := range page.Lines {
		entry := map[string]any{
			"number": line.Number,
			"text":   line.Text,
		}
		// Skip anchor on a mid-line truncated tail fragment.
		if !(page.Truncated && i == len(page.Lines)-1 && !strings.HasSuffix(line.Text, "\n")) {
			entry["anchor"] = formatAnchor(line.Number, line.Text)
		}
		lines[i] = entry
	}
	data := map[string]any{
		"path":      page.Path,
		"lines":     lines,
		"size":      page.Size,
		"revision":  page.Revision,
		"offset":    page.Offset,
		"truncated": page.Truncated,
	}
	if page.NextOffset != nil {
		data["next_offset"] = *page.NextOffset
	} else {
		data["next_offset"] = nil
	}
	result.Value = map[string]any{
		"kind": "file_lines",
		"data": data,
	}
	return result
}

func conflictFault(message string) error {
	return &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: message}
}

type anchoredEditSpec struct {
	index   int
	start   int // 0-based inclusive
	end     int // 0-based exclusive
	newText string
}

func openTargetFileText(ctx context.Context, inv *store.AgentInvocation, path string) (string, string, error) {
	if inv == nil || inv.Worktree.Path == "" {
		return "", "", invalid("anchored edit requires an active workspace")
	}
	var root, rel string
	if filepath.IsAbs(path) {
		if inv.Turn.Config.Permission != protocol.PermissionFull {
			return "", "", &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "absolute path requires Full permission"}
		}
		clean := filepath.Clean(path)
		root, rel = filepath.Dir(clean), filepath.Base(clean)
	} else {
		root, rel = inv.Worktree.Path, path
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil && resolved != "" {
		root = resolved
	}
	f, err := core.OpenFiles(root, core.RestrictedFiles)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	before, err := f.CompleteText(ctx, rel)
	if err != nil {
		return "", "", err
	}
	sum := blake3.Sum256([]byte(before))
	return before, hex.EncodeToString(sum[:]), nil
}

func normalizeAnchoredReplacement(rangeText, newText string) string {
	if newText == "" {
		return ""
	}
	usesCRLF := strings.Contains(rangeText, "\r\n")
	if usesCRLF {
		newText = strings.ReplaceAll(newText, "\r\n", "\n")
		newText = strings.ReplaceAll(newText, "\n", "\r\n")
	}
	if strings.HasSuffix(rangeText, "\r\n") && !strings.HasSuffix(newText, "\r\n") {
		newText += "\r\n"
	} else if strings.HasSuffix(rangeText, "\n") && !strings.HasSuffix(newText, "\n") {
		newText += "\n"
	}
	return newText
}

func resolveAnchoredEditArgs(ctx context.Context, inv *store.AgentInvocation, path, expectedRev string, entries []map[string]any) (map[string]any, error) {
	before, actualRev, err := openTargetFileText(ctx, inv, path)
	if err != nil {
		return nil, err
	}
	if expectedRev != "" && expectedRev != actualRev {
		return nil, conflictFault("file changed on disk since the expected revision; call read_file to inspect the current content before editing")
	}
	lines := splitRawLines(before)
	if len(lines) == 0 {
		return nil, invalid("cannot apply anchored edit to an empty file")
	}

	var anchored []anchoredEditSpec
	for i, entry := range entries {
		startRaw, hasStart := entry["start_anchor"].(string)
		if !hasStart {
			continue
		}
		startLine, startHash, err := parseAnchor(startRaw)
		if err != nil {
			return nil, err
		}
		endLine, endHash := startLine, startHash
		if endRawVal, hasEnd := entry["end_anchor"]; hasEnd && endRawVal != nil {
			endRaw, ok := endRawVal.(string)
			if !ok {
				return nil, invalid("end_anchor must be a string")
			}
			endLine, endHash, err = parseAnchor(endRaw)
			if err != nil {
				return nil, err
			}
		}
		if endLine < startLine {
			return nil, invalid("end_anchor line must be >= start_anchor line")
		}
		if startLine > uint64(len(lines)) || endLine > uint64(len(lines)) {
			return nil, conflictFault(fmt.Sprintf("anchor line out of range (file has %d lines); call read_file to refresh", len(lines)))
		}
		if actual := lineHash(lines[startLine-1]); actual != startHash {
			return nil, conflictFault(fmt.Sprintf("stale anchor %s (current line %d is %s); call read_file to refresh", startRaw, startLine, formatAnchor(startLine, lines[startLine-1])))
		}
		if actual := lineHash(lines[endLine-1]); actual != endHash {
			return nil, conflictFault(fmt.Sprintf("stale anchor %d:%s (current line %d is %s); call read_file to refresh", endLine, endHash, endLine, formatAnchor(endLine, lines[endLine-1])))
		}
		newText, _ := entry["new_text"].(string)
		anchored = append(anchored, anchoredEditSpec{
			index:   i,
			start:   int(startLine - 1),
			end:     int(endLine),
			newText: newText,
		})
	}

	// Sort anchored spans by start line to verify non-overlap and bound context expansion.
	sorted := append([]anchoredEditSpec(nil), anchored...)
	slices.SortFunc(sorted, func(a, b anchoredEditSpec) int {
		if a.start != b.start {
			return a.start - b.start
		}
		return a.end - b.end
	})
	for i := 1; i < len(sorted); i++ {
		if sorted[i].start < sorted[i-1].end {
			return nil, invalid("anchored edit line ranges overlap")
		}
	}

	// Compute non-overlapping expansion bounds per anchored edit.
	minLo := make(map[int]int, len(sorted))
	maxHi := make(map[int]int, len(sorted))
	for i, spec := range sorted {
		lo := 0
		if i > 0 {
			lo = sorted[i-1].end
		}
		hi := len(lines)
		if i+1 < len(sorted) {
			hi = sorted[i+1].start
		}
		minLo[spec.index] = lo
		maxHi[spec.index] = hi
	}

	lineStarts := make([]int, len(lines))
	lineEnds := make([]int, len(lines))
	pos := 0
	for i, l := range lines {
		lineStarts[i] = pos
		pos += len(l)
		lineEnds[i] = pos
	}

	translated := make([]any, len(entries))
	for i, entry := range entries {
		if _, hasStart := entry["start_anchor"]; !hasStart {
			translated[i] = entry
			continue
		}
		var spec anchoredEditSpec
		for _, s := range anchored {
			if s.index == i {
				spec = s
				break
			}
		}
		rangeText := before[lineStarts[spec.start]:lineEnds[spec.end-1]]
		normalizedNew := normalizeAnchoredReplacement(rangeText, spec.newText)

		lo, hi := spec.start, spec.end
		boundLo, boundHi := minLo[i], maxHi[i]
		oldText := rangeText
		for !isUniqueSubstring(before, oldText) {
			expanded := false
			if lo > boundLo {
				lo--
				oldText = before[lineStarts[lo]:lineEnds[hi-1]]
				expanded = true
			}
			if isUniqueSubstring(before, oldText) {
				break
			}
			if hi < boundHi {
				hi++
				oldText = before[lineStarts[lo]:lineEnds[hi-1]]
				expanded = true
			}
			if !expanded {
				break
			}
		}
		if !isUniqueSubstring(before, oldText) {
			return nil, invalid("anchored lines are not unique even with surrounding context; provide more context via old_text")
		}
		prefix := before[lineStarts[lo]:lineStarts[spec.start]]
		suffix := before[lineEnds[spec.end-1]:lineEnds[hi-1]]
		newText := prefix + normalizedNew + suffix
		translated[i] = map[string]any{
			"old_text": oldText,
			"new_text": newText,
		}
	}

	if len(translated) == 1 {
		single := translated[0].(map[string]any)
		out := withRevision(map[string]any{
			"path":     path,
			"old_text": single["old_text"],
			"new_text": single["new_text"],
		}, expectedRev)
		if ra, ok := single["replace_all"]; ok {
			out["replace_all"] = ra
		}
		return out, nil
	}
	return withRevision(map[string]any{
		"path":  path,
		"edits": translated,
	}, expectedRev), nil
}
