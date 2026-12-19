package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestShortestPath(t *testing.T) {
	g := graph{root: "main", packages: map[string]listed{
		"main": {Imports: []string{"a", "b"}},
		"a":    {Imports: []string{"deep", "shared"}},
		"b":    {Imports: []string{"shared", "target"}},
		"deep": {Imports: []string{"target"}},
	}}
	prev := g.parents()
	for target, want := range map[string][]string{
		"main": {"main"}, "missing": {}, "target": {"main", "b", "target"}, "shared": {"main", "a", "shared"},
	} {
		if got := chain(prev, target); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", target, got, want)
		}
	}
}

func TestMinimalProfile(t *testing.T) {
	for _, dep := range []string{
		base + "internal/node/new-service", base + "internal/link", base + "internal/desktop/application",
		base + "modules/new-feature/node", base + "sdk/runtime/acp", "github.com/egoist/mygo-fork/ui", "example.com/new-provider",
	} {
		if allowed(dep, false) {
			t.Errorf("unexpected minimal dependency: %s", dep)
		}
	}
	for _, dep := range []string{"github.com/egoist/mygo/ui", base + "internal/desktop/theme", base + "internal/desktop/style", base + "sdk/desktop/shell"} {
		if !allowed(dep, false) || allowed(dep, true) {
			t.Errorf("unexpected desktop/loop split: %s", dep)
		}
	}
}

func inspect(t *testing.T, want int, args ...string) report {
	t.Helper()
	var out, stderr bytes.Buffer
	if code := run(t.Context(), append(args, "--json"), &out, &stderr); code != want {
		t.Fatalf("%v: got exit %d, want %d: %.300s %.300s", args, code, want, stderr.String(), out.String())
	}
	var r report
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCommands(t *testing.T) {
	t.Chdir("../..")
	const loop = "./sdk/runtime/loop"
	if r := inspect(t, 0, "check", "--profile=minimal", "./examples/minimal"); r.Passed == nil || !*r.Passed || len(r.Modules) != 0 {
		t.Fatalf("desktop failed minimal profile: %v", r.Paths)
	}
	if r := inspect(t, 0, "check", "--profile", "minimal", loop); r.Passed == nil || !*r.Passed {
		t.Fatalf("loop failed minimal profile: %v", r.Paths)
	}
	r := inspect(t, 0, "graph", loop)
	if len(r.Imports) != r.Packages || len(r.Imports[r.Root]) == 0 {
		t.Fatal("empty dependency graph")
	}
	if r := inspect(t, 1, "why", "--deny", loop, "context"); len(r.Paths["context"]) == 0 {
		t.Fatal("missing path to context")
	}
	file := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(file, []byte("package main\nfunc main(){panic(\"never execute\")}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := inspect(t, 0, "size", file); r.Kind != "executable" || r.Bytes <= 0 {
		t.Fatalf("invalid build size: %+v", r)
	}
	if r := inspect(t, 1, "check", "./sdk/native/bot"); len(r.Paths[base+"modules/bot/node"]) == 0 {
		t.Fatal("missing forbidden dependency path")
	}
	var stderr bytes.Buffer
	if code := run(t.Context(), []string{"check", "--profile=typo", loop}, &bytes.Buffer{}, &stderr); code != 2 || stderr.Len() == 0 {
		t.Fatal("unknown profile accepted")
	}
}

func TestSelectiveNodeImports(t *testing.T) {
	t.Chdir("../..")
	for entry, want := range map[string][]string{
		"./sdk/native/node/api":     {},
		"./sdk/native/node/runtime": {},
		"./sdk/native/bot":          {base + "modules/bot/node", base + "modules/bot/service"},
		"./sdk/desktop/bot":         {base + "modules/bot/desktop", base + "modules/bot/service"},
	} {
		targets := []string{"why", "--deny", entry, "host-preset", base + "sdk/native/node", base + "internal/assembly/desktop"}
		if entry == "./sdk/native/node/api" {
			targets = append(targets, base+"internal/node")
		}
		r := inspect(t, 0, targets...)
		if !slices.Equal(r.Modules, want) {
			t.Errorf("%s: got %q, want %q", entry, r.Modules, want)
		}
	}
	r := inspect(t, 1, "why", "./sdk/native/node", "host-preset", "--deny")
	if len(r.Paths["host-preset"]) == 0 {
		t.Fatal("legacy entry point lost its preset")
	}
}
