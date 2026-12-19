package main

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/sdk/desktop/shell"
	"github.com/sailry/sailry-harness/sdk/kernel"
)

func TestOfflineChat(t *testing.T) {
	w, err := shell.Mount(t.Context(), shell.Options{Root: "chat", Modules: modules()})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	app := uitest.Fast(w.View, 520, 400, "en")
	if closer, ok := any(app).(interface{ Close() }); ok {
		defer closer.Close()
	}
	for _, value := range []string{"first", "second"} {
		if err := app.Click("Message"); err != nil {
			t.Fatal(err, app.Texts())
		}
		app.Type(value)
		if err := app.Click("Send"); err != nil {
			t.Fatal(err)
		}
		if !app.HasText(value) {
			t.Fatal(app.Texts())
		}
	}
}

func TestMissingRootReleasesModules(t *testing.T) {
	closed := 0
	m := kernel.Module{ID: "resource", Boot: func(s *kernel.Scope) error {
		s.Defer(func() error { closed++; return nil })
		return nil
	}}
	if _, err := shell.Mount(t.Context(), shell.Options{Root: "missing", Modules: []kernel.Module{m}}); err == nil || closed != 1 {
		t.Fatalf("missing root: %v, closed %d", err, closed)
	}
}
