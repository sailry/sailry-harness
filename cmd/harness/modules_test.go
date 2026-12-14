package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModuleManifest(t *testing.T) {
	t.Chdir("../..")
	dir := t.TempDir()
	file := filepath.Join(dir, "modules.json")
	do := func(want int, op string, args ...string) {
		t.Helper()
		argv := append([]string{"modules", op, "--file", file}, args...)
		var out, stderr bytes.Buffer
		if got := run(t.Context(), argv, &out, &stderr); got != want {
			t.Fatalf("%s exit %d, expected %d: %s %s", op, got, want, &out, &stderr)
		}
	}
	do(0, "init")
	do(1, "init")
	do(2, "add", "missing")
	do(0, "add", "bot", "projects")
	do(0, "remove", "computer")
	do(0, "generate")
	do(0, "generate", "--check")
	read := func(entry string) string {
		data, err := os.ReadFile(filepath.Join(dir, "assembly", entry))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	host := read("host/modules.gen.go")
	if strings.Contains(host, "desktop") || !strings.Contains(host, "sdk/native/bot") || !strings.Contains(read("desktop/modules.gen.go"), "sdk/desktop/projects") || !strings.Contains(read("harness.lock.json"), "sailry_no_computer") {
		t.Fatal(host)
	}
	do(0, "remove", "bot", "projects")
	do(1, "generate", "--check")
	do(0, "generate")
	if _, err := os.Stat(filepath.Join(dir, "assembly", "host", "modules.gen.go")); !os.IsNotExist(err) {
		t.Fatal("stale host registrations")
	}
	p := filepath.Join(dir, "assembly", "desktop", "modules.gen.go")
	if err := os.WriteFile(p, []byte("hand-written"), 0600); err != nil {
		t.Fatal(err)
	}
	do(1, "generate")
	if read("desktop/modules.gen.go") != "hand-written" {
		t.Fatal("overwrote user file")
	}
}

func TestDeclarationOrderAndConflicts(t *testing.T) {
	m := manifest{Version: 1, Enabled: []string{"chat"}, Modules: []descriptor{
		{ID: "chat", Requires: []string{"model"}, Kernel: "example.org/chat.New()"},
		{ID: "model", Kernel: "example.org/model.New()"},
	}}
	selected, err := m.selected()
	if err != nil || len(selected) != 2 || selected[0].ID != "model" {
		t.Fatalf("%+v: %v", selected, err)
	}
	if err := m.edit("remove", []string{"model"}); err == nil {
		t.Fatal("missing dependency accepted")
	}
	m.Modules[1].Requires = []string{"chat"}
	if _, err = m.selected(); err == nil {
		t.Fatal("cycle accepted")
	}
	for _, spec := range []string{"example.org/x.private()", "example.org/x.New(1)", "example.org/x.New();panic()"} {
		if _, err = render(targets[2], []descriptor{{ID: "bad", Kernel: spec}}); err == nil {
			t.Fatalf("unsafe factory %s", spec)
		}
	}
}

func TestRestoreOneOptionFromMinimalManifest(t *testing.T) {
	m := initialManifest()
	m.Omit = []string{"all"}
	if err := m.edit("add", []string{"computer"}); err != nil {
		t.Fatal(err)
	}
	if len(m.Omit) == 0 || strings.Contains(strings.Join(m.Omit, ","), "computer") {
		t.Fatalf("unexpected omitted options %v", m.Omit)
	}
}

func TestManifestONNXDependencies(t *testing.T) {
	m := initialManifest()
	if err := m.edit("remove", []string{"speech", "onnx"}); err != nil {
		t.Fatal(err)
	}
	if err := m.edit("add", []string{"ocr"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(m.Omit, ",") != "speech,onnx" {
		t.Fatalf("restoring OCR changed independent selections: %v", m.Omit)
	}
	if err := m.edit("add", []string{"onnx"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(m.Omit, ",") != "speech" {
		t.Fatalf("changed explicit exclusion: %v", m.Omit)
	}
}
