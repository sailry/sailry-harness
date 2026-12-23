package desktop

import (
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestBoardClearUndo(t *testing.T) {
	p, tab := fixture(t)
	before := tab.canvas.Clone()
	if p.canDelete(tab) || !tab.canClear() {
		t.Fatal("last canvas must allow clear but not deletion")
	}
	tab.editor.selectOnly("hero")
	tab.editor.focusNode = "cover"
	p.dialog = &form{action: "clear", tab: tab, revision: before.Revision}
	p.apply(nil, p.dialog)
	if tab.canvas.ID != before.ID || tab.canvas.Name != before.Name || tab.canvas.Revision != before.Revision || len(tab.canvas.Nodes) != 0 || len(tab.canvas.Edges) != 0 || tab.selected != "" || tab.editor.focusNode != "" || len(tab.editor.selected) != 0 || tab.canClear() || !tab.dirty() || !sameContents(tab.committed, before) {
		t.Fatal("clear left graph state or changed saved board")
	}
	req := model.PatchRequest(model.Request{Action: "save", Canvas: &tab.canvas, CanvasID: tab.canvas.ID, Expected: before.Revision}, before)
	if req.Patch != nil {
		next, err := req.Patch.Apply(before)
		if err != nil || !sameContents(next, tab.canvas) {
			t.Fatal("clear patch cannot round trip", err)
		}
	}
	tab.undoLast()
	if !sameContents(tab.canvas, before) || tab.dirty() || len(tab.undo) != 0 {
		t.Fatal("undo lost members or edges")
	}
	if !tab.redoChange() || len(tab.canvas.Nodes) != 0 {
		t.Fatal("redo failed")
	}
	tab.undoLast()
	p.dialog = &form{action: "clear", tab: tab, revision: before.Revision - 1}
	p.apply(nil, p.dialog)
	if !sameContents(before, tab.canvas) {
		t.Fatal("stale confirmation cleared a newer board")
	}
	p.summaries = append(p.summaries, model.Summary{ID: "other", Revision: 2})
	if !p.canDelete(tab) {
		t.Fatal("deletion not available on multi-canvas projects")
	}
}

func TestBoardClearMenu(t *testing.T) {
	uitest.Parallel(t)
	p, tab := fixture(t)
	catalog := i18n.New(shell.Assemble(Register).Locales...)
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() {
			ui.Row().Style(st.Width(st.Fill), st.Height(44)).Children(func() { p.slots().Header(c) })
			p.render(c)
		})
	}, 840, 580, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	click := func(key string) {
		t.Helper()
		label := catalog.In("en", key)
		if err := tt.Click(label); err != nil {
			t.Fatal(key, err, tt.Texts())
		}
		tt.Frame()
		tt.Frame()
	}
	click("more")
	if tt.HasText(catalog.In("en", "creative_delete")) {
		t.Fatal("delete offered on last canvas")
	}
	click("creative_clear")
	if p.dialog == nil || !tt.HasText(catalog.In("en", "creative_clear_confirm")) || len(tab.canvas.Nodes) == 0 {
		t.Fatal("missing confirmation", tt.Texts())
	}
	click("settings_cancel")
	if p.dialog != nil || tab.dirty() {
		t.Fatal("cancel mutated graph")
	}
	click("more")
	click("creative_clear")
	confirm, ok := tt.AccessByRole(ui.RoleButton, catalog.In("en", "creative_clear"))
	if !ok || confirm.Disabled {
		t.Fatal("missing confirm action")
	}
	tt.ClickAt(ui.Point{X: confirm.Bounds.X + confirm.Bounds.W/2, Y: confirm.Bounds.Y + confirm.Bounds.H/2})
	tt.Frame()
	tt.Frame()
	if len(tab.canvas.Nodes) != 0 || !tt.HasText(catalog.In("en", "creative_empty_hint")) {
		t.Fatal("board not emptied", tt.Texts())
	}
	click("menu_undo")
	if !sameContents(tab.canvas, tab.committed) {
		t.Fatal("undo failed")
	}
}

func TestBlankBoardAndCopyDialogBindings(t *testing.T) {
	p, tab := fixture(t)
	p.tabs, p.active = nil, nil
	catalog := i18n.New(shell.Assemble(Register).Locales...)
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		p.render(c)
	}, 840, 580, 1, "en", uitest.Quiet)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	if !tt.HasText(catalog.In("en", "creative_open")) {
		t.Fatalf("missing empty state: %v", tt.Texts())
	}
	p.tabs, p.active = []*canvasTab{tab}, tab
	p.dialog = &form{action: "copy", tab: tab}
	p.publish()
	tt.Frame()
	name := catalog.In("en", "form_name_hint")
	if _, ok := tt.AccessByRole(ui.RoleTextField, name); !ok {
		t.Fatalf("missing copy input: %q", tt.Texts())
	}
	tt.Type("Launch")
	tt.Frame()
	p.publish()
	tt.Frame()
	tt.Type(" copy")
	tt.Frame()
	if p.dialog.name != "Launch copy" {
		t.Fatalf("copy draft lost focus: %q", p.dialog.name)
	}
}
