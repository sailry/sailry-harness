package host

import (
	"reflect"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
)

func TestPresetLookupParity(t *testing.T) {
	a := Harness()
	compiled, err := moduleapi.Compile(a)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"unknown"}
	for _, m := range a.Modules {
		if h, ok := m.(moduleapi.CommandHandler); ok {
			for name, p := range h.RegisteredCommands() {
				owner, handler := compiled.CommandModuleFor(name)
				if handler == nil || owner.ID() != m.ID() || compiled.CommandWritesConfiguration(name) != p.ConfigurationWrite {
					t.Fatal(name)
				}
			}
			dup := moduleapi.Assembly{Modules: []moduleapi.Module{m, m}}
			if _, err := moduleapi.Compile(dup); err == nil {
				t.Fatal("duplicate command")
			}
		}
		for _, meta := range m.Catalog() {
			names = append(names, meta.Name)
			if meta.LegacyPackage != "" {
				names = append(names, meta.LegacyAlias())
			}
			if meta.LegacyServer != "" {
				name := meta.LegacyName
				if name == "" {
					name = meta.Name
				}
				names = append(names, engine.MCPToolName(meta.LegacyServer, name))
			}
		}
	}
	for _, name := range names {
		meta, ok := compiled.LookupTool(name)
		orig, found := a.LookupTool(name)
		if ok != found || !reflect.DeepEqual(meta, orig) {
			t.Fatalf("changed resolution for %q", name)
		}
	}
}
func BenchmarkPresetToolLookup(b *testing.B) {
	a := Harness()
	compiled, err := moduleapi.Compile(a)
	if err != nil {
		b.Fatal(err)
	}
	var names []string
	for _, m := range a.Modules {
		for _, meta := range m.Catalog() {
			names = append(names, meta.Name)
		}
	}
	if len(names) == 0 {
		b.Skip("preset has no tools")
	}
	for _, tc := range []struct {
		name     string
		assembly moduleapi.Assembly
	}{{"scan", a}, {"compiled", compiled}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				if _, ok := tc.assembly.LookupTool(names[i%len(names)]); !ok {
					b.Fatal(i)
				}
				i++
			}
		})
	}
}
