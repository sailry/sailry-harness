package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEventSource(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("GOWORK", "off")
	write := func(file, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", fmt.Sprintf("module example.org/events\n\ngo 1.27.3\n\nrequire github.com/sailry/sailry-harness v0.0.0\nreplace github.com/sailry/sailry-harness => %q\n", filepath.ToSlash(root)))
	write("names/event.go", `package names
const Delivery = "work." + "delivery.queued"
`)
	write("module.go", `package events
import (
 "context"
 k "github.com/sailry/sailry-harness/sdk/kernel"
 "example.org/events/names"
)
const ModuleID = "tasks"
type widget struct{}
func (widget) On(string,any){}
func (widget) Emit(context.Context,string,any){}
func send(ctx context.Context, bus *k.EventBus, kit *k.Kit){
 widget{}.On(names.Delivery,nil)
 widget{}.Emit(ctx,names.Delivery,nil)
 bus.Emit(ctx,names.Delivery,nil)
 bus.On(names.Delivery,nil)
 bus.OnRaw("raw",nil)
 (*k.EventBus).EmitRaw(bus,ctx,"raw",nil)
 k.Request[int,string](ctx,kit,"rpc",1)
}
var mod=k.Module{ID:"listener", Register: func(s *k.Scope)error {
 k.On[int](s,names.Delivery,nil)
 return k.Handle[int,string](s,"rpc",nil)
}}
`)
	write("optional.go", `//go:build !sailry_no_skills

package events
import k "github.com/sailry/sailry-harness/sdk/kernel"
func optional(b *k.EventBus){b.On("optional",nil)}
`)
	write("excluded_test.go", `package events
import k "github.com/sailry/sailry-harness/sdk/kernel"
func ignored(b *k.EventBus){b.On("test-only",nil)}
`)
	runSource := func(want int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if got := eventSource(t.Context(), args, &out, &stderr); got != want {
			t.Fatalf("event source %v: status %d, want %d: %s", args, got, want, stderr.String())
		}
		return out.String()
	}
	var result struct {
		Static     bool        `json:"static"`
		Candidates []eventSite `json:"candidates"`
	}
	raw := runSource(0, ".", "--omit", "skills", "--json")
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Static || len(result.Candidates) != 8 {
		t.Fatalf("unexpected candidates: %s", raw)
	}
	want := map[string]string{"Delivery": "", "EventBus.On": "tasks", "EventBus.Emit": "tasks", "EventBus.OnRaw": "tasks", "EventBus.EmitRaw": "tasks", "kernel.Request": "tasks", "kernel.Handle": "listener", "kernel.On": "listener"}
	for _, site := range result.Candidates {
		if site.Name == "<dynamic>" {
			t.Fatalf("unresolved name: %+v", site)
		}
		owner, ok := want[site.Symbol]
		if !ok || owner != site.Module || site.Line <= 0 || site.Package == "" || site.File == "" {
			t.Fatalf("unexpected site: %+v", site)
		}
		if site.Kind == "definition" && (site.Name != "work.delivery.queued" || site.Package != "example.org/events/names" || site.Line != 2) {
			t.Fatalf("wrong definition: %+v", site)
		}
		delete(want, site.Symbol)
	}
	text := runSource(0, "--name", "work.delivery.queued", "--module", "tasks", ".")
	if !strings.Contains(text, "Static candidates") || !strings.Contains(text, "module.go:14") || !strings.Contains(text, "module.go:15") || strings.Contains(text, "kernel.On") || strings.Contains(text, "raw") {
		t.Fatalf("unexpected text: %s", text)
	}
	runSource(0, ".", "--name", "optional")
	runSource(1, ".", "--omit=skills", "--name", "optional")
	runSource(2, ".", "--omit=unknown")
	runSource(2, "./...")
}

func TestEventSourceProviders(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.org/providers\n\ngo 1.27.3\n")
	write("go.work", fmt.Sprintf("go 1.27.3\nuse (\n .\n %q\n)\n", filepath.ToSlash(root)))
	t.Setenv("GOWORK", filepath.Join(dir, "go.work"))
	write("providers.go", `package providers
import native "github.com/sailry/sailry-harness/sdk/native/node/api"

type module struct{
 native.Module
 native.OCRPageProvider
 native.TranscriptionProvider
 native.EmbeddingProvider
 native.DecisionProvider
}
func (*module) ID() string { return "custom." + "provider" }
type unrelated struct { native.OCRPageProvider }
func (unrelated) ID() string { return "not-a-module" }
type legacy struct { native.Module }
func (legacy) ID() string { return "legacy" }
func (legacy) ProvidesOCR() bool { return true }
func (legacy) Transcribe() {}
`)
	var out, stderr bytes.Buffer
	if status := run(t.Context(), []string{"event", "source", ".", "--kind", "provider", "--json"}, &out, &stderr); status != 0 {
		t.Fatalf("status %d: %s", status, &stderr)
	}
	var result struct {
		Static     bool        `json:"static"`
		Candidates []eventSite `json:"candidates"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	names := []string{"DecisionProvider", "EmbeddingProvider", "OCRPageProvider", "TranscriptionProvider"}
	if !result.Static || len(result.Candidates) != len(names) {
		t.Fatal(out.String())
	}
	for i, s := range result.Candidates {
		if s.Kind != "provider" || s.Name != names[i] || s.Module != "custom.provider" || s.Symbol != "module" || filepath.Base(s.File) != "providers.go" || s.Line != 4 {
			t.Fatalf("unexpected provider: %+v", s)
		}
	}
}
