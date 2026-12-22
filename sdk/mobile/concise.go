package mobile

import (
	"strings"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Activity is a single counter in a compact group of adjacent calls.
type Activity struct {
	Kind, Skill      string
	Label            Object
	Count            int
	Running, Warning bool
}

type sourceKey struct {
	entry string
	index int64
}

func sourceOf(ref Object) sourceKey {
	index, ok := Integer(ref["index"])
	if !ok || index < 0 {
		return sourceKey{}
	}
	return sourceKey{String(ref, "entry"), index}
}

type workSummary struct {
	sources          map[sourceKey]int
	entries          map[string]Object
	remaining, group []Object
	key, author      string
}

func groupWork(calls []Object, entries map[string]Object) *workSummary {
	w := &workSummary{remaining: calls, entries: entries, sources: make(map[sourceKey]int, len(calls))}
	for i, call := range calls {
		if call["terminal_interaction"] == true {
			w.remaining[i] = nil
			continue
		}
		for _, key := range []string{"source", "response"} {
			if ref := sourceOf(ObjectAt(call, key)); ref.entry != "" {
				w.sources[ref] = i
			}
		}
	}
	return w
}

func (w *workSummary) take(src Object) Object {
	i, ok := w.sources[sourceOf(src)]
	if !ok {
		return nil
	}
	c := w.remaining[i]
	w.remaining[i] = nil
	return c
}

func (w *workSummary) flush(messages []Message, turn string) []Message {
	if len(w.group) == 0 {
		return messages
	}
	result := Message{ID: w.key, Turn: turn, Author: w.author}
	seen := map[[2]string]bool{}
	for _, c := range w.group {
		row := ObjectAt(c, "row")
		kind, skill, name := "other", "", String(c, "name")
		var label Object
		switch name {
		case "load_skill":
			kind = name
			summary := w.summary(c)
			skill = skillName(String(summary, "resource"))
			if skill == "" {
				skill = skillName(String(ObjectAt(row, "detail"), "text"))
			}
		case "set_session_title", "tool_search", "present_files", "read_session", "list_sessions", "search_session", "read_tool_output", "read_skill_resource", "compact_context", "plan_review":
			kind = name
		case "read_file", "read_file_lines":
			kind = "read"
		case "search_files", "find_files":
			kind = "search"
		case "list_directory":
			kind = "list"
		case "run_command", "exec_command":
			kind = "command"
		case "apply_patch", "write_file", "edit_file":
			kind = "edit"
		default:
			if row["icon"] == "terminal" {
				kind = "command"
			} else if label = displayLabel(ObjectAt(row, "label")); label != nil {
				kind = "named"
			}
		}
		var tally *Activity
		for i := range result.Activity {
			a := &result.Activity[i]
			if a.Kind == kind && a.Skill == skill && String(a.Label, "label") == String(label, "label") {
				tally = a
				break
			}
		}
		if tally == nil {
			result.Activity = append(result.Activity, Activity{Kind: kind, Skill: skill, Label: label})
			tally = &result.Activity[len(result.Activity)-1]
		}
		tally.Running = tally.Running || c["state"] == "running" || row["running"] == true || row["awaiting_model"] == true
		tally.Warning = tally.Warning || c["state"] == "failed" || row["failed"] == true || row["warning"] == true
		if kind == "read" || kind == "list" {
			if detail := String(ObjectAt(row, "detail"), "text"); detail != "" {
				k := [2]string{kind, detail}
				if seen[k] {
					continue
				}
				seen[k] = true
			}
		}
		tally.Count++
	}
	// Count distinct package keys before shortening generated names for display.
	for i := range result.Activity {
		a := &result.Activity[i]
		if a.Skill != "" {
			a.Skill = protocol.SkillDisplayName(a.Skill)
		}
	}
	w.group = w.group[:0]
	return append(messages, result)
}

// Older hosts can supply calls without inline row references.
func (w *workSummary) finish(messages []Message, turn string) []Message {
	w.key, w.author = turn+"/work", ""
	for _, call := range w.remaining {
		if call != nil {
			w.group = append(w.group, call)
		}
	}
	return w.flush(messages, turn)
}

// Read just the captured resource identifier, never the tool's input JSON.
func (w *workSummary) summary(call Object) Object {
	ref := sourceOf(ObjectAt(call, "response"))
	entry := w.entries[ref.entry]
	parts := Objects(entry, "parts")
	if ref.index >= int64(len(parts)) || entry["turn"] != call["turn"] {
		return nil
	}
	part := parts[ref.index]
	if part["kind"] != "tool_result" {
		return nil
	}
	return ObjectAt(ObjectAt(part, "data"), "summary")
}

func skillName(value string) string {
	if len(value) > 64+1+64*utf8.UTFMax {
		return ""
	}
	pkg, name, qualified := strings.Cut(value, ":")
	if !qualified {
		if protocol.ValidSkillName(value) {
			return value
		}
		return ""
	}
	if !legacySkillPart(pkg) {
		return ""
	}
	if len(pkg) <= 64 && protocol.ValidSkillName(name) || len(value) <= 128 && legacySkillPart(name) {
		return value
	}
	return ""
}

// Older qualified keys allowed ASCII capitals, underscores and periods.
func legacySkillPart(value string) bool {
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.') {
			return false
		}
	}
	return value != ""
}

// Retain the display declaration, not arbitrary fields from the observation.
// Locale selection is always the responsibility of the viewing device.
func displayLabel(value Object) Object {
	valid := func(s string) bool {
		return s != "" && len(s) <= 256 && utf8.ValidString(s) && !strings.ContainsAny(s, "\r\n\x00")
	}
	base := String(value, "label")
	if !valid(base) {
		return nil
	}
	locales := Object{}
	for tag, raw := range ObjectAt(value, "locales") {
		if s, ok := raw.(string); ok && len(tag) <= 32 && valid(s) && len(locales) < 32 {
			locales[tag] = s
		}
	}
	return Object{"label": base, "locales": locales}
}
