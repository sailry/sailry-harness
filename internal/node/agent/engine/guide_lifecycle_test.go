package engine

import (
	"database/sql"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/feed"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestGuideLifecycleAtModelStream(t *testing.T) {
	t.Parallel()
	const original = "lifecycle-original-instruction"
	const edited = "lifecycle-edited-instruction"
	const nested = "lifecycle-unscanned-nested-instruction"
	answer := response(text("Done"), finish())
	m := &scriptedModel{scripts: []script{answer, answer,
		response(call("title", "set_session_title", `{"title":"Lifecycle"}`), finish()), answer,
		answer, answer}}
	f := newFixture(t, m)
	var root string
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var err error
		root, err = store.ReadWorkspaceRoot(f.ctx, db, f.session.Worktree, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	agents, claude := filepath.Join(root, "AGENTS.md"), filepath.Join(root, "CLAUDE.md")
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	complete := func(input string) protocol.TurnID {
		t.Helper()
		turn := f.submit(input)
		f.waitRun(turn, protocol.ConversationStatusCompleted)
		return turn
	}
	check := func(stage string, index int, path, marker string, withNested bool) {
		t.Helper()
		m.mu.Lock()
		defer m.mu.Unlock()
		if len(m.calls) <= index {
			t.Fatalf("%s: missing Stream request %d (got %d)", stage, index, len(m.calls))
		}
		system, all := requestText(m.calls[index], true), promptText(m.calls[index])
		for value, present := range map[string]bool{
			original: marker == original, edited: marker == edited, nested: withNested,
			"Guide: AGENTS.md\n": path == "AGENTS.md", "Guide: CLAUDE.md\n": path == "CLAUDE.md",
		} {
			want := 0
			if present {
				want = 1
			}
			if s, a := strings.Count(system, value), strings.Count(all, value); s != want || a != want {
				t.Errorf("%s: %q occurrences in system/whole Stream request = %d/%d, want %d/%d", stage, value, s, a, want, want)
			}
		}
	}
	configurations := func() map[string]string {
		t.Helper()
		result := map[string]string{}
		for _, rec := range f.state().Records {
			if rec.Kind == "configuration" {
				body, err := json.Marshal(rec)
				if err != nil {
					t.Fatal(err)
				}
				result[rec.ID] = string(body)
			}
		}
		return result
	}

	write(agents, original)
	f.start()
	first := complete("Start")
	check("initial capture", 0, "AGENTS.md", original, false)
	originalConfigs := configurations()
	if len(originalConfigs) != 1 {
		t.Fatalf("initial configuration records = %d, want 1", len(originalConfigs))
	}
	for _, body := range originalConfigs {
		if !strings.Contains(body, original) {
			t.Fatal("first configuration did not persist the original guide")
		}
	}

	// Turn admission scans only the root. Seed an older scoped capture in
	// canonical history; a root-only scan cannot revoke it, even if absent now.
	historical := &canonical.Configuration{Context: canonical.Context{Captured: true, Guides: map[string]canonical.Guide{
		"sailry.context.guide:nested-fixture": {Path: "sub/AGENTS.md", Revision: "earlier", Content: nested},
	}}}
	record := canonical.NewRecord(first, "configuration", historical, f.r.clock.Now())
	record.Provenance.Author = "assistant"
	if err := f.r.save(f.ctx, f.session.ID, record); err != nil {
		t.Fatal(err)
	}
	write(agents, edited)
	complete("Continue")
	check("same-path edit", 1, "AGENTS.md", edited, true)
	beforeRename := configurations()

	if err := os.Rename(agents, claude); err != nil {
		t.Fatal(err)
	}
	complete("Set a short title, then finish")
	check("renamed", 2, "CLAUDE.md", edited, true)
	check("after title tool", 3, "CLAUDE.md", edited, true)
	beforeFailure := f.state().Context.Guides
	write(claude, "invalid\xfftext")
	run := f.waitRun(f.submit("Try again"), protocol.ConversationStatusFailed)
	if run.Error == nil || !strings.Contains(run.Error.Message, "CLAUDE.md") || m.count() != 4 {
		t.Fatalf("invalid guide: error=%+v, Stream requests=%d, want capture failure before inference", run.Error, m.count())
	}
	if !maps.Equal(f.state().Context.Guides, beforeFailure) {
		t.Error("failed capture changed the last successfully captured guides")
	}
	if err := os.Remove(claude); err != nil {
		t.Fatal(err)
	}
	complete("Continue without a root guide")
	check("deleted", 4, "", "", true)

	prior := f.r
	prior.Stop()
	f.r = New(f.db.Node, f.node, prior.profile, feed.New(f.node), prior.publish, Options{Clock: prior.clock, Model: prior.model})
	if err := f.r.Recover(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.start()
	complete("Continue after restart")
	check("new runtime", 5, "", "", true)
	if m.count() != 6 {
		t.Fatalf("Stream requests = %d, want 6 without replay", m.count())
	}
	final := configurations()
	for _, snapshot := range []map[string]string{originalConfigs, beforeRename} {
		for id, body := range snapshot {
			if final[id] != body {
				t.Errorf("restart or subsequent capture changed old configuration %q", id)
			}
		}
	}
}
