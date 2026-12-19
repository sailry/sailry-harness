//go:build !mygo1

package panel

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

func TestModuleTabLifecycle(t *testing.T) {
	s := New(&preview.Workspace{})
	tab := Tab{Kind: Kind("module:assistant-task"), ID: "local/42"}

	closed := 0
	s.OpenModuleTab(tab, ModuleTab{
		Title: "#42 Fix auth",
		Icon:  icons.Tasks,
		Busy:  true,
		Render: func(c *ui.Context) {
			ui.Text(c, "Task detail")
		},
		OnClose: func() { closed++ },
	})

	if !s.IsModuleTab(tab) {
		t.Fatal("expected IsModuleTab to be true")
	}
	if !s.ValidTab(tab) {
		t.Fatal("expected ValidTab to accept registered module tab")
	}
	if s.Active != tab || len(s.Tabs) != 1 {
		t.Fatalf("expected active tab %v, got active=%v tabs=%v", tab, s.Active, s.Tabs)
	}
	if !s.busy(tab) {
		t.Fatal("expected module tab busy=true")
	}

	if !s.UpdateModuleTab(tab, ModuleTab{
		Title:   "#42 Updated",
		Icon:    icons.Tasks,
		Busy:    false,
		OnClose: func() { closed++ },
	}) {
		t.Fatal("expected UpdateModuleTab to succeed")
	}
	if s.busy(tab) {
		t.Fatal("expected updated module tab busy=false")
	}

	if !s.CloseModuleTab(tab) {
		t.Fatal("expected CloseModuleTab to succeed")
	}
	if closed != 1 {
		t.Fatalf("expected OnClose called once, got %d", closed)
	}
	if s.IsModuleTab(tab) || len(s.Tabs) != 0 {
		t.Fatalf("expected tab removed, isModule=%v tabs=%v", s.IsModuleTab(tab), s.Tabs)
	}

	cleared := 0
	s.OpenModuleTab(tab, ModuleTab{
		Title:   "#42 Reopened",
		Icon:    icons.Tasks,
		OnClose: func() { cleared++ },
	})
	s.Clear()
	if cleared != 1 {
		t.Fatalf("expected State.Clear to invoke OnClose once, got %d", cleared)
	}
	if s.IsModuleTab(tab) || len(s.Tabs) != 0 {
		t.Fatalf("expected State.Clear to release module tab, isModule=%v tabs=%v", s.IsModuleTab(tab), s.Tabs)
	}
}
