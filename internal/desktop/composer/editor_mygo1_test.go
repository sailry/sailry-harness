//go:build mygo1

package composer

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestDraftRefreshKeepsEditorSelectionAndIME(t *testing.T) {
	s := New("demo")
	ctx := &Context{Docked: true, Models: []Model{{ID: "demo"}}}
	s.Focus()
	tt := uitest.Fast(func(c *ui.Context) { View(c, s, ctx, &discussionActions{}) }, 640, 340, "en")
	defer tt.Close()
	field := s.area
	tt.Frame()
	if !tt.Focused(i18n.In("en", "composer")) {
		t.Fatal("focus was not applied on mount")
	}
	if !s.FillPrompt("a😀wide") {
		t.Fatal("fill failed")
	}
	tt.Frame()
	if start, end := field.TextSelection(); start != 6 || end != 6 {
		t.Fatalf("replacement caret (%d,%d)", start, end)
	}
	field.SetTextSelection(2, 4)
	tt.Frame()
	if !s.ReplacePluginCommandPrefix(1, "longer") {
		t.Fatal("prefix replacement failed")
	}
	tt.Frame()
	if start, end := field.TextSelection(); start != 7 || end != 9 {
		t.Fatalf("shifted selection (%d,%d)", start, end)
	}
	tt.Type("试")
	if s.Draft != "longer😀试de" {
		t.Fatalf("selection replacement: %q", s.Draft)
	}
	tt.Compose("输入", 2)
	if !s.pluginEdit.composing || s.FillPrompt("overwrite") || s.ReplacePluginCommandPrefix(0, "prefix") || s.MoveInputTo(New("demo")) {
		t.Fatal("composition was not protected")
	}
	s.Running, s.Thinking = true, true
	s.Refresh(RunPart, AttachmentsPart, ActivityPart, ToolbarPart, QueuePart, NoticePart)
	tt.Frame()
	if s.area != field || !field.Composing() || !field.Focused() {
		t.Fatal("unrelated update replaced or disturbed editor")
	}
	tt.Type("输入")
	if s.pluginEdit.composing || s.Draft != "longer😀试输入de" {
		t.Fatalf("commit: %q, composing %v", s.Draft, s.pluginEdit.composing)
	}
}

func TestReferenceNavigationKeepsPickerMounted(t *testing.T) {
	state := New("demo")
	ctx := &Context{Docked: true, References: []Reference{
		{ID: "a", Source: "files", Kind: File, Label: "a.md"},
		{ID: "b", Source: "files", Kind: File, Label: "b.md"},
	}}
	state.Focus()
	tt := uitest.Fast(func(c *ui.Context) { View(c, state, ctx, &discussionActions{}) }, 600, 420, "en")
	defer tt.Close()
	tt.Frame()
	tt.Type("@")
	tt.Frame()
	mounted := state.ref.selection
	check := func(first bool) {
		t.Helper()
		a, foundA := tt.AccessByRole(ui.RoleListItem, "a.md")
		b, foundB := tt.AccessByRole(ui.RoleListItem, "b.md")
		if mounted == nil || state.ref.selection != mounted || !foundA || !foundB || a.Selected != first || b.Selected == first {
			t.Fatalf("picker remounted or selection incorrect: first=%v, a=%+v, b=%+v", first, a, b)
		}
	}
	check(true)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	check(false)
	row, ok := tt.Find("a.md")
	if !ok {
		t.Fatal("first row not found")
	}
	tt.MoveTo(row.Center())
	tt.Frame()
	check(true)
}

func TestMountedDropsRespectReadOnlyAndComposition(t *testing.T) {
	state := New("demo")
	var submit func(Reference)
	var over func(bool)
	var surface ui.Element
	var paths []string
	state.SetAttachmentCallbacks(&AttachmentCallbacks{Drop: func(dropped []string) { paths = dropped }})
	ctx := &Context{Docked: true, EntityDrop: func(el ui.Element, hover func(bool), drop func(Reference)) { surface, over, submit = el, hover, drop }}
	tt := uitest.Fast(func(c *ui.Context) { View(c, state, ctx, &discussionActions{}) }, 600, 240, "en")
	defer tt.Close()
	if !surface.Valid() || over == nil || submit == nil {
		t.Fatal("entity drop not bound")
	}
	row := Reference{ID: "row", Kind: Entity, Label: "Issue", Insert: "id:1"}
	ctx.Readonly = true
	state.Refresh(DraftPart, ToolbarPart)
	over(true)
	submit(row)
	over(false)
	tt.DropFiles(surface.Bounds().Center(), "a.png")
	if state.Draft != "" || len(paths) != 0 {
		t.Fatal("read-only editor accepted a drop")
	}
	ctx.Readonly = false
	state.Refresh(DraftPart, ToolbarPart)
	state.Focus()
	tt.Frame()
	tt.Compose("输入", 2)
	submit(row)
	if !state.area.Composing() || state.Draft != "" {
		t.Fatal("entity drop interrupted composition")
	}
	tt.Compose("", 0)
	over(true)
	submit(row)
	over(false)
	tt.Frame()
	if state.Draft != "@Issue " || len(state.References) != 1 || state.References[0].ID != "row" {
		t.Fatalf("entity drop: %q, %+v", state.Draft, state.References)
	}
	if !tt.DropFiles(surface.Bounds().Center(), "file.png") || len(paths) != 1 || paths[0] != "file.png" {
		t.Fatalf("file drop: %v", paths)
	}
}
