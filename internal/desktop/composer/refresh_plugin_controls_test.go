package composer

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestComposerToolbarKeepsHostAndPluginControls(t *testing.T) {
	uitest.Parallel(t)
	s := New("")
	permission := ui.NewSignal("Ask")
	worktree := "main"
	mounts, clicks := 0, 0
	ctx := &Context{
		CheckoutKey: func() any { return worktree },
		CheckoutControl: func(*ui.Context, bool) {
			mounts++
			ui.Button(worktree).OnClick(func() { clicks++ })
		},
		ToolbarSlot:        func(c *ui.Context) { mounts++; ui.Button(permission.Get).OnClick(func() { clicks++ }) },
		ToolbarCompactSlot: func(c *ui.Context) { ui.Button("Compact") },
	}
	attach := func(prefix string) {
		BindPluginControls(s, prefix, func(c *ui.Context, slot string, place ControlPlace) {
			mounts++
			ui.Button(fmt.Sprintf("%s%s%d", prefix, slot, place)).OnClick(func() { clicks++ })
		})
	}
	attach("")
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill)).Children(func() {
			s.toolbar(c, ctx, nil, func() bool { return false })
			s.contextBar(c, ctx, nil)
		})
	}, 1220, 720, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for i, label := range []string{"Ask", "composer0", "composer1", "model0", "context0", "main"} {
		button, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q: %v", label, tt.Texts())
		}
		before := mounts
		tt.Press(button.Center(), 0)
		attach("")
		s.Refresh()
		tt.Frame()
		tt.Release(button.Center())
		tt.Frame()
		if mounts != before || clicks != i+1 {
			t.Fatalf("%s: extra mounts=%d, clicks=%d", label, mounts-before, clicks)
		}
	}
	worktree = "topic"
	s.Refresh(LocationPart)
	tt.Frame()
	if !tt.HasExactText("topic") || tt.HasExactText("main") {
		t.Fatal("checkout kept its previous worktree")
	}
	permission.Set("Always ask")
	tt.Frame()
	if !tt.HasExactText("Always ask") {
		t.Fatal("missed host update")
	}
	s.width = 456
	s.Refresh(ToolbarPart)
	tt.Frame()
	if !tt.HasExactText("Compact") || tt.HasExactText("Always ask") {
		t.Fatal("wrong toolbar after resize")
	}
	attach("new-")
	s.Refresh()
	tt.Frame()
	if !tt.HasExactText("new-context0") || !tt.HasExactText("new-composer1") || tt.HasExactText("composer1") {
		t.Fatalf("stale registry: %v", tt.Texts())
	}
	ctx.HideDevelopment = true
	s.Refresh(ToolbarPart)
	tt.Frame()
	if tt.HasExactText("new-composer1") || tt.HasExactText("new-model0") || !tt.HasExactText("new-context0") {
		t.Fatal("wrong visibility")
	}
	s.SetPluginControls(nil)
	s.Refresh()
	tt.Frame()
	if tt.HasExactText("new-context0") {
		t.Fatal("stale detached controls")
	}
}
