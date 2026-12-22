package mobile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConciseMessageOrder(t *testing.T) {
	view := Object{"timeline": []any{"t"}, "snapshot": Object{"page": Object{"runs": []Object{{"turn": "t", "status": "running"}}}}}
	var calls, rows []Object
	text := func(s string) { rows = append(rows, Object{"part": Object{"kind": "text", "data": s}}) }
	add := func(name string, hidden bool) {
		ref := Object{"entry": "assistant", "index": len(rows)}
		calls = append(calls, Object{"turn": "t", "name": name, "source": ref, "hidden": hidden, "state": "running", "row": Object{"detail": Object{"text": "sensitive"}}})
		rows = append(rows, Object{"source": ref, "part": Object{"kind": "tool_call"}})
	}
	text("before")
	add("search_files", false)
	add("read_file", false)
	add("read_file", false)
	add("run_command", true)
	text("after")
	add("run_command", false)
	view["calls"] = calls
	view["segments"] = Object{"t": []Object{{"rows": rows}}}
	got := ConciseMessages(view)
	if len(got) != 4 || got[0].Text != "before" || got[2].Text != "after" || len(got[1].Activity) != 2 || got[1].Activity[0].Kind != "search" || got[1].Activity[1].Count != 1 || len(got[3].Activity) != 1 || got[3].Activity[0].Kind != "command" || !got[3].Running {
		t.Fatalf("summary order: %+v", got)
	}
	raw, err := json.Marshal(got)
	if err != nil || strings.Contains(string(raw), "sensitive") {
		t.Fatal("tool details escaped into concise messages")
	}
	if len(Messages(view)[1].Calls) != 4 {
		t.Fatal("compact projection mutated the full conversation")
	}
}

func TestConciseSkillNames(t *testing.T) {
	const skill = "godot-animation"
	const digest = "0123456789abcdef0123456789abcdef"
	resource := Object{"resource": skill, "output": "private result"}
	entry := Object{"id": "e", "turn": "t", "parts": []Object{{"kind": "tool_result", "data": Object{"summary": resource}}}}
	row := func(name string) Object {
		return Object{"turn": "t", "name": "load_skill", "row": Object{"detail": Object{"text": name}}}
	}
	first := row("old:label")
	first["response"] = Object{"entry": "e", "index": 0}
	qualified := "skill-" + digest + ":" + skill
	calls := []Object{
		first, row(skill), row("中文-技能"), row("studio:" + skill),
		row(qualified), row(qualified), row("skill-import-" + digest[:24] + ":" + skill),
		row("skillhub-" + digest[:24] + ":" + skill), row("skill-face:inspect"), row("private/path"),
	}
	view := Object{"timeline": []any{"t"}, "snapshot": Object{"page": Object{"runs": []Object{{"turn": "t"}}, "entries": []Object{entry}}}, "calls": calls}
	got := ConciseMessages(view)
	want := []string{skill, "中文-技能", "studio:" + skill, skill, skill, skill, "skill-face:inspect", ""}
	if len(got) != 1 || len(got[0].Activity) != len(want) {
		t.Fatalf("distinct sources lost in concise activity: %+v", got)
	}
	for i, a := range got[0].Activity {
		count := 1
		if i == 0 || i == 3 {
			count = 2
		}
		if a.Kind != "load_skill" || a.Skill != want[i] || a.Count != count {
			t.Fatalf("activity %d = %+v, want %q ×%d", i, a, want[i], count)
		}
	}
	if raw, err := json.Marshal(got); err != nil || strings.Contains(string(raw), "private") || strings.Contains(string(raw), digest[:24]) {
		t.Fatal("concise skill display exposed private details or generated package IDs")
	}
	if resource["resource"] != skill || String(ObjectAt(ObjectAt(calls[4], "row"), "detail"), "text") != qualified {
		t.Fatal("concise skill display changed the original call")
	}
}

func TestConciseSkillIdentifier(t *testing.T) {
	for _, name := range []string{"inspect", "brief:brief", "legacy_pkg:Old.Name", "studio:调查", strings.Repeat("文", 64), strings.Repeat("a", 64) + ":" + strings.Repeat("b", 64)} {
		if skillName(name) != name {
			t.Errorf("rejected skill %q", name)
		}
	}
	for _, name := range []string{"", "-inspect", "a--b", "a-", "Read", "file.txt", "a_b", "a/b", "a b", "a\nb", "a\x00b", ":a", "a:", "a:b:c", "a:../path", strings.Repeat("文", 65)} {
		if skillName(name) != "" {
			t.Errorf("accepted invalid skill summary %q", name)
		}
	}
}
