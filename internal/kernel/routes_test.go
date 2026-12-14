package kernel

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRegistryDispatchOrder(t *testing.T) {
	bus := NewEventBus()
	bus.OnRaw("changed", func(context.Context, *RawEvent) error { return nil }, ListenerName("reader"), ListenerOwner("external"), Priority(7))
	first := Module{ID: "source", Register: func(s *Scope) error {
		if err := Provide(s, "secret", "do-not-export-this-value"); err != nil {
			return err
		}
		return On(s, "changed", func(context.Context, int) error { return nil }, Priority(7), Isolate())
	}}
	second := Module{ID: "ui", Requires: []string{"source"}, Register: func(s *Scope) error {
		if err := Handle(s, "read", func(context.Context, int) (string, error) { return "", nil }); err != nil {
			return err
		}
		return On(s, "changed", func(context.Context, int) error { return nil }, Priority(10))
	}}
	k, err := StartWithEvents(t.Context(), bus, second, first)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("SAILRY_EVENT_DIR", dir)
	k.Capture("sample", func() []Route { return []Route{{Kind: "topic", Name: "ready", Owner: "ui"}} })
	paths, err := filepath.Glob(filepath.Join(dir, "events-*.json"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("%v %v", paths, err)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil || strings.Contains(string(data), "do-not-export-this-value") {
		t.Fatal("missing or unsafe registry", err)
	}
	var r Registry
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Routes) != 6 || r.Routes[0].Owner != "ui" || r.Routes[1].Contract != "raw JSON" || r.Routes[1].Owner != "external" || !r.Routes[2].Isolated || r.Routes[2].Order != 3 || r.Routes[3].Contract != "int -> string" || r.Routes[5].Name != "ready" {
		t.Fatalf("routes %+v", r.Routes)
	}
	if err := k.Close(); err != nil {
		t.Fatal(err)
	}
	if list := bus.Listeners(); len(list) != 1 || list[0].Listener != "reader" || list[0].Order != 1 {
		t.Fatalf("after close %+v", list)
	}
	bus.Off("changed", "reader")
	if len(bus.Listeners()) != 0 {
		t.Fatal("stale listener")
	}
}
