package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/buildprofile"
	"github.com/sailry/sailry-harness/sdk/kernel"
)

func TestEventFilters(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SAILRY_EVENT_DIR", dir)
	k, err := kernel.Start(t.Context(), kernel.Module{ID: "a"}, kernel.Module{ID: "b", Requires: []string{"a"}, Register: func(s *kernel.Scope) error {
		return kernel.On(s, "step", func(context.Context, string) error { return nil }, kernel.Priority(8))
	}}, kernel.Module{ID: "c"})
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	var out, stderr bytes.Buffer
	if run(t.Context(), []string{"event", "--module", "b", "--kind", "event", "--name", "step", "--json", dir}, &out, &stderr) != 0 {
		t.Fatal(stderr.String())
	}
	var reports []eventReport
	if json.Unmarshal(out.Bytes(), &reports) != nil || len(reports) != 1 || len(reports[0].Modules) != 2 || len(reports[0].Routes) != 1 || reports[0].Routes[0].Priority != 8 {
		t.Fatal(out.String())
	}
	out.Reset()
	if run(t.Context(), []string{"event", "--name", "step"}, &out, &stderr) != 0 || !strings.Contains(out.String(), "b requires a") {
		t.Fatalf("%s %s", out.String(), stderr.String())
	}
	if run(t.Context(), []string{"event", "--name", "missing"}, &out, &stderr) != 1 {
		t.Fatal("missing route accepted")
	}
}

func TestEventProviderRegistry(t *testing.T) {
	file := filepath.Join(t.TempDir(), "events-node.json")
	registry := kernel.Registry{Scope: "node", Modules: []kernel.ModuleInfo{{ID: "first"}, {ID: "second"}}, Routes: []kernel.Route{
		{Kind: "provider", Name: "OCRPageProvider", Owner: "first"},
		{Kind: "provider", Name: "OCRPageProvider", Owner: "second"},
	}}
	check := func(wantIssues int) {
		t.Helper()
		data, err := json.Marshal(registry)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		var d diagnostics
		if err := d.registry(file, buildprofile.Plan{}, nil, []string{"provider:OCRPageProvider"}); err != nil || len(d.Issues) != wantIssues {
			t.Fatal(err, d.Issues)
		}
	}
	check(0)
	var out, stderr bytes.Buffer
	if code := run(t.Context(), []string{"event", "--scope", "node", "--kind", "provider", "--module", "first", "--name", "OCRPageProvider", file}, &out, &stderr); code != 0 || !strings.Contains(out.String(), "provider OCRPageProvider -> first") || strings.Contains(out.String(), "second") {
		t.Fatal(code, out.String(), stderr.String())
	}
	registry.Routes[1].Owner = "first"
	check(1)
}
