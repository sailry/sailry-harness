package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFloatingEditorSurvivesRefreshAndReopenBeforeCloseDelivery(t *testing.T) {
	s := NewLive()
	var open bool
	var mounts, disposed, closed int
	var draft string
	editor := &FloatingEditor{Section: Teams, PageTarget: PageTarget{Model: &Model{}, Current: func() bool { return true }}, PageBinding: PageBinding{Close: func() { closed++ }}}
	s.SetNativePages([]NativePage{{
		Section:    Teams,
		OpenEditor: func(_ *Model, _, id string) bool { open, draft = true, id; return true },
		EditorOpen: func(*Model) bool { return open },
		Dialogs: func(c *ui.Context, _ *Model) bool {
			mounts++
			ui.OnCleanup(func() { disposed++ })
			textInput(&draft).Label("Bot name")
			return open
		},
	}})
	tt := ui.NewTester(func() { s.FloatingDialogs(ui.Current()) }, 400, 180)
	defer tt.Close()
	s.OpenFloatingEditor(editor, "bot", "")
	tt.Frame()
	field, ok := tt.AccessNamed("Bot name")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(field.Bounds.Center())
	tt.Type("first")
	for range 8 {
		s.Refresh()
		tt.Frame()
	}
	tt.Type(" draft")
	tt.Frame()
	if mounts != 1 || disposed != 0 || draft != "first draft" {
		t.Fatalf("mounts=%d disposed=%d draft=%q", mounts, disposed, draft)
	}
	open = false
	s.Refresh()
	if disposed != 1 {
		t.Fatal("expected retirement before queued close")
	}
	if !s.OpenFloatingEditor(editor, "bot", "second") {
		t.Fatal("reopen rejected")
	}
	tt.Frame()
	field, ok = tt.AccessByRole(ui.RoleTextField, "Bot name")
	if s.Floating != editor || closed != 0 || !ok || field.Value != "second" || field.Bounds.W <= 0 {
		t.Fatalf("stale close retired new draft: %d %+v", closed, field)
	}
	open = false
	s.Refresh()
	tt.Frame()
	if closed != 1 || disposed != 2 || s.Floating != nil {
		t.Fatalf("closed=%d disposed=%d", closed, disposed)
	}
}

func TestFloatingEditorDrawsOverAnotherPageUntilItCloses(t *testing.T) {
	s := NewLive()
	model := &Model{Live: true}
	var editing bool
	var closed int
	editor := &FloatingEditor{
		Section:     Teams,
		PageTarget:  PageTarget{Model: model, Current: func() bool { return true }},
		PageBinding: PageBinding{Close: func() { closed++ }},
	}
	s.SetNativePages([]NativePage{{
		Section: Teams,
		OpenEditor: func(m *Model, kind, _ string) bool {
			if m != model || kind != "bot" {
				return false
			}
			editing = true
			return true
		},
		Dialogs: func(c *ui.Context, m *Model) bool {
			if m != model {
				t.Fatal("the floating dialog was given the underlying settings model")
			}
			if editing {
				ui.Text("Edited Bot").Key("editor")
			}
			return editing
		},
	}})
	window := ui.NewTester(func() { s.FloatingDialogs(ui.Current()) }, 200, 100)
	frame := func(want int) {
		t.Helper()
		window.Frame()
		var visible int
		for _, line := range window.Texts() {
			if line == "Edited Bot" {
				visible++
			}
		}
		if visible != want {
			t.Fatalf("visible editors = %d, want %d", visible, want)
		}
	}
	if s.OpenFloatingEditor(editor, "squad", "") || s.Floating != nil {
		t.Fatal("a rejected editor became visible")
	}
	if !s.OpenFloatingEditor(editor, "bot", "") || s.Floating != editor {
		t.Fatal("the Bot editor did not open")
	}
	frame(1)
	if closed != 0 || s.Section != General {
		t.Fatalf("closed=%d underlying section=%s", closed, s.Section)
	}
	s.Open(Teams)
	frame(1)
	editing = false
	s.Refresh()
	frame(0)
	if s.Floating != nil || closed != 1 {
		t.Fatalf("closing over the Teams page left editor=%v, closed=%d", s.Floating != nil, closed)
	}
	if !s.OpenFloatingEditor(editor, "bot", "") {
		t.Fatal("the editor did not reopen")
	}
	s.SetNativePages(nil)
	frame(0)
	if s.Floating != nil || closed != 2 {
		t.Fatalf("removing the contribution left editor=%v, closed=%d", s.Floating != nil, closed)
	}
}
