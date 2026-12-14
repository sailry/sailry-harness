package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/buildprofile"
	"github.com/sailry/sailry-harness/sdk/kernel"
)

func TestRuntimeDiagnostics(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SAILRY_TRACE_DIR", dir)
	t.Setenv("SAILRY_EVENT_DIR", dir)
	failure := errors.New("secret failure detail")
	k, err := kernel.Start(t.Context(), kernel.Module{ID: "client", Register: func(s *kernel.Scope) error {
		return kernel.On(s, "test.event", func(context.Context, string) error { return failure })
	}})
	if err != nil {
		t.Fatal(err)
	}
	if k.Events().Emit(t.Context(), "test.event", "secret payload") != failure {
		t.Fatal("delivery changed")
	}
	if err = k.Close(); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := run(t.Context(), []string{"event", "history", "--module", "client", "--json"}, &out, &stderr); code != 0 {
		t.Fatalf("%d: %s", code, &stderr)
	}
	var record kernel.Delivery
	if json.Unmarshal(out.Bytes(), &record) != nil || !record.Failed || record.Order != 1 || strings.Contains(out.String(), "secret") {
		t.Fatal(out.String())
	}
	files, err := registryFiles(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	plan, _ := buildprofile.Resolve("", false)
	var d diagnostics
	if err = d.registry(files[0], plan, nil, []string{"module:client", "event:test.event"}); err != nil || len(d.Issues) != 0 {
		t.Fatal(err, d)
	}
	if err = d.registry(files[0], plan, nil, []string{"request:absent"}); err != nil || len(d.Issues) != 1 {
		t.Fatal(err, d)
	}
}

func TestDirectoryTrace(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "turn-example.jsonl"), []byte(`{"turn":"id","phase":"model","owner":"a","elapsedNs":3}
{"turn":"id","phase":"publish","owner":"b","elapsedNs":4}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range [][]string{{"--list"}, {"--turn", "id"}} {
		var out, err bytes.Buffer
		if trace(append(mode, dir), &out, &err) != 0 {
			t.Fatal(&err)
		}
		if mode[0] == "--list" && out.String() != "id\n" || mode[0] == "--turn" && !strings.Contains(out.String(), "publish b") {
			t.Fatal(out.String())
		}
	}
}

func TestOmittedAIRegistrations(t *testing.T) {
	plan, err := buildprofile.Resolve("media,decision,knowledge,speech", true)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "registry.json")
	const registry = `{"scope":"node","modules":[{"id":"ai-media"},{"id":"ai-decision"},{"id":"ai-knowledge"},{"id":"ai-speech"}]}`
	if err := os.WriteFile(path, []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	var d diagnostics
	if err := d.registry(path, plan, nil, nil); err != nil || len(d.Issues) != 4 {
		t.Fatalf("omitted registrations: %v, %v", d.Issues, err)
	}
}
