package mobile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConciseMessagesKeepFailureAndRetryInOrder(t *testing.T) {
	run := Object{"turn": "t", "status": "failed", "started_ms": int64(23), "finished_ms": json.Number("4098"),
		"error": Object{"code": "unavailable", "message": "The model is unavailable", "details": Object{"kind": "request", "reason": "busy", "private": "secret"}}}
	rows := []Object{
		{"part": Object{"kind": "text", "data": "Partial reply"}},
		{"part": Object{"kind": "resource", "data": Object{"type": "model_retry", "attempt": 1, "limit": 2, "raw": "secret"}}},
		{"part": Object{"kind": "resource", "data": Object{"type": "model_retry", "attempt": 3, "limit": 2}}},
		{"part": Object{"kind": "resource", "data": Object{"type": "private", "data": "secret"}}},
	}
	view := Object{"timeline": []any{"t"}, "snapshot": Object{"page": Object{"runs": []Object{run}}}, "segments": Object{"t": []Object{{"rows": rows}}}}
	got := ConciseMessages(view)
	if len(got) != 3 || got[0].Text != "Partial reply" || got[1].Retry == nil || *got[1].Retry != (Retry{Attempt: 1, Limit: 2}) || got[2].Text != "The model is unavailable" || got[2].Result == nil || *got[2].Result != (TurnResult{Status: "failed", Code: "unavailable", Kind: "request", Reason: "busy", ElapsedMS: 4075}) {
		t.Fatalf("lost terminal details: %#v", got)
	}
	encoded, err := json.Marshal(got)
	if err != nil || strings.Contains(string(encoded), "secret") {
		t.Fatal("private error or retry data escaped")
	}
	delete(run, "error")
	for _, status := range []string{"interrupted", "cancelled", "failed"} {
		run["status"] = status
		got = ConciseMessages(view)
		if len(got) != 3 || got[2].Result == nil || got[2].Result.Status != status {
			t.Errorf("missing status %q without error message", status)
		}
	}
	run["status"] = "completed"
	if got = ConciseMessages(view); len(got) != 2 {
		t.Errorf("unexpected completed footer: %#v", got)
	}
}

func TestDeliveryScopeAndRevision(t *testing.T) {
	summary := func(session, turn string, rev any) Object {
		return Object{"id": "a", "session": session, "turn": turn, "revision": rev, "title": "Preview"}
	}
	item := summary("s", "t", 2)
	block := Object{"kind": "file", "path": "docs/readme.md", "revision": "v2", "size": 17}
	share := Object{"published": true, "publications": []Object{
		{"block": block}, {"block": block}, {"block": Object{"kind": "artifact", "artifact": item}},
		{"block": Object{"kind": "artifact", "artifact": summary("s", "other", 3)}},
	}}
	part := Object{"kind": "tool_result", "data": Object{"id": "call", "summary": share}}
	page := Object{"session": "s", "runs": []Object{{"session": "s", "turn": "t", "worktree": "w", "status": "completed"}},
		"entries": []Object{{"id": "entry", "turn": "t", "parts": []Object{part}}}}
	artifacts := Object{"items": []Object{item, summary("another", "t", 3), summary("s", "t", 0), summary("s", "t", 2.5), summary("s", "t", int64(1)<<33)}}
	view := Object{"snapshot": Object{"page": page, "artifacts": artifacts}, "timeline": []any{"t"},
		"segments": Object{"t": []Object{{"rows": []Object{{"part": Object{"kind": "text", "data": "Done"}}}}}}}
	got := ConciseMessages(view)
	if len(got) != 1 || len(got[0].Deliveries) != 2 {
		t.Fatalf("duplicated or lost a delivery: %#v", got)
	}
	file, html := got[0].Deliveries[0], got[0].Deliveries[1]
	if file.Worktree != "w" || file.Name != "readme.md" || file.FileRevision != "v2" || file.Size != 17 || html.Revision != 2 || html.ArtifactID != "a" {
		t.Fatalf("wrong version or scope: %#v", got)
	}
	delete(artifacts, "items")
	share["failure"] = "failed"
	if got = ConciseMessages(view); len(got) != 1 || len(got[0].Deliveries) != 0 {
		t.Fatalf("published a failed result: %#v", got)
	}
	delete(share, "failure")
	share["published"] = false
	if got = ConciseMessages(view); len(got[0].Deliveries) != 0 {
		t.Fatal("published a private result")
	}
}

func TestConciseToolNamesAndImageReferences(t *testing.T) {
	entry := Object{"turn": "t", "parts": []Object{{"kind": "tool_result", "data": Object{"id": "c", "summary": Object{"resource": "brief:brief", "output": "secret"}}}}}
	rows := []Object{
		{"turn": "t", "name": "load_skill", "response": Object{"entry": "e", "index": 0}},
		{"turn": "t", "name": "tool_search"}, {"turn": "t", "name": "set_session_title"},
		{"turn": "t", "name": "custom", "row": Object{"label": Object{"label": "Render", "locales": Object{"fr": "Dessiner", "bad": "secret\ntext"}, "debug": "secret"}, "detail": Object{"text": "secret"}}},
	}
	view := Object{"snapshot": Object{"page": Object{"runs": []Object{{"turn": "t"}}, "entries": []Object{entry}}}, "calls": rows, "timeline": []any{"t"}}
	entry["id"] = "e"
	got := ConciseMessages(view)
	if len(got) != 1 || len(got[0].Activity) != 4 {
		t.Fatalf("missing activity: %#v", got)
	}
	a := got[0].Activity
	if a[0].Skill != "brief:brief" || a[1].Kind != "tool_search" || a[2].Kind != "set_session_title" || String(ObjectAt(a[3].Label, "locales"), "fr") != "Dessiner" || skillName("brief:../../key") != "" {
		t.Fatalf("incorrect labels: %#v", a)
	}
	if encoded, err := json.Marshal(got); err != nil || strings.Contains(string(encoded), "secret") {
		t.Fatal("private tool data escaped")
	}
	img := Object{"entry": "e", "part": 0, "index": 2}
	if ref := imageReference(img, map[string]Object{"e": entry}); ref != "c/2" {
		t.Fatalf("image reference %q", ref)
	}
	img["part"] = -1
	if ref := imageReference(img, map[string]Object{"e": entry}); ref != "" {
		t.Fatalf("invalid reference %q", ref)
	}
}
