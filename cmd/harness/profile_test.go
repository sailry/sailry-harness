package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestPresetIsolation(t *testing.T) {
	t.Chdir("../..")
	var tags, errout bytes.Buffer
	if run(t.Context(), []string{"modules", "--omit", "speech,remote", "--tags"}, &tags, &errout) != 0 || !strings.Contains(tags.String(), "sailry_no_remote") || !strings.Contains(tags.String(), "sailry_no_speech") {
		t.Fatalf("tags %q %s", tags.String(), errout.String())
	}
	if run(t.Context(), []string{"modules", "--omit", "typo"}, &tags, &errout) != 2 {
		t.Fatal("accepted unknown feature")
	}
	r := inspect(t, 0, "doctor", "--omit", "all", "./examples/minimal")
	if r.Bytes == 0 || r.Plan == nil || len(r.Plan.Enabled) != 0 || r.Passed == nil || !*r.Passed {
		t.Fatalf("bad doctor report %#v", r)
	}
	for _, entry := range []string{"./cmd/sailry-desktop", "./cmd/sailry-host",
		"./sdk/desktop/projects", "./sdk/native/projects", "./sdk/desktop/settings", "./sdk/native/memory"} {
		g, err := list(t.Context(), entry, r.Plan.Tags, &errout)
		if err != nil {
			t.Fatalf("%v: %s", err, errout.String())
		}
		if strings.HasPrefix(entry, "./cmd/") {
			for path := range g.packages {
				if strings.HasPrefix(path, base+"modules/") {
					t.Errorf("%s --omit all still imports %s", entry, path)
				}
			}
		}
		if paths := g.leaks(*r.Plan); len(paths) != 0 {
			t.Fatalf("leaked modules: %v", paths)
		}
	}
	// Account modules can use the core protocols without the settings UI.
	r = inspect(t, 1, "doctor", "--omit", "providers", "./modules/providers/desktop")
	if len(r.Paths[base+"modules/providers/desktop"]) == 0 || len(r.Paths[aliases["models"]]) != 0 {
		t.Fatalf("unexpected provider configuration paths: %v", r.Paths)
	}
	// Explicit imports are checked independently of preset participation.
	r = inspect(t, 1, "doctor", "--omit", "knowledge", "./internal/node/knowledge")
	if len(r.Paths[base+"internal/node/knowledge"]) == 0 {
		t.Fatal("missing route to forbidden root")
	}
}

func TestReadTrace(t *testing.T) {
	const records = `{"turn":"a","phase":"prompt","owner":"one","elapsedNs":1,"unrelated":"omitted"}
{"turn":"b","phase":"model","owner":"two","elapsedNs":5}`
	var out bytes.Buffer
	if err := readTrace(strings.NewReader(records), &out, "a", true); err != nil || !strings.Contains(out.String(), "prompt") || strings.Contains(out.String(), "omitted") || strings.Contains(out.String(), "model") {
		t.Fatalf("trace: %v %s", err, &out)
	}
	if err := readTrace(strings.NewReader(records), &out, "missing", false); err != errMissingTurn {
		t.Fatal(err)
	}
	if err := readTrace(strings.NewReader("bad"), &out, "a", false); err == nil {
		t.Fatal("accepted corrupt data")
	}
}
