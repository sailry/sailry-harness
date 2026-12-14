package live

import (
	"errors"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/kernel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWindowModuleIsolationAndRollback(t *testing.T) {
	snap := protocol.DefaultSnapshot()
	snap.Node = protocol.NodeID{7}
	controller, _ := optionalDesktopController(t, snap)
	var log []string
	var kits []*kernel.Kit
	failure := errors.New("start failed")
	fail := false
	m := kernel.Module{ID: "registry", Register: func(s *kernel.Scope) error {
		if _, ok := view.WindowServices(s.Context()); !ok {
			t.Fatal("missing window services")
		}
		log = append(log, "register")
		s.Defer(func() error { log = append(log, "close service"); return nil })
		return kernel.Provide(s, "owner", s)
	}, Boot: func(s *kernel.Scope) error {
		if fail {
			return failure
		}
		return nil
	}}
	a := shell.Assembly{WindowModules: []kernel.Module{m}, WorkspacePages: []shell.NativePage{{Page: servicesTestPage, Feature: shell.Feature{ID: string(servicesTestPage)}, BindWindow: func(w shell.WindowContext) shell.WindowBinding {
		log = append(log, "bind")
		kits = append(kits, w.Kit)
		if w.Kit == nil {
			t.Fatal("no window kit")
		}
		scope, ok := kernel.Lookup[*kernel.Scope](w.Kit, "owner")
		if !ok || scope.Kit() != w.Kit {
			t.Fatal("wrong window")
		}
		return shell.WindowBinding{Close: func() {
			if scope.Context().Err() != nil {
				t.Error("released before binding")
			}
			log = append(log, "close page")
		}}
	}}}}
	open := func() *Runtime {
		r, err := NewWithProfile(t.Context(), controller, t.TempDir(), a)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = r.Close() })
		return r
	}
	first, second := open(), open()
	if len(kits) != 2 || kits[0] == kits[1] {
		t.Fatal("shared window lifecycle")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	fail = true
	if _, err := NewWithProfile(t.Context(), controller, t.TempDir(), a); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if !slices.Equal(log, []string{"register", "bind", "register", "bind", "close page", "close service", "close page", "close service", "register", "close service"}) {
		t.Fatal(log)
	}
}
