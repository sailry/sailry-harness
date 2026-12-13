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
