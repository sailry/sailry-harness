//go:build mygo1

package desktop

import (
	"os"
	"slices"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

type nodeMenuFixture struct {
	*ui.Tester
	*canvasTab
	label func(string) string
	chat  string
}

func newNodeMenuFixture(t *testing.T) *nodeMenuFixture {
	t.Helper()
	p, tab := fixture(t)
	tab.canvas.Nodes[1].X, tab.canvas.Nodes[1].Y = 24, 60
	tab.canvas.Nodes = append(tab.canvas.Nodes, model.Node{ID: "note", Kind: "text", Name: "Note", Text: "Draft", X: 290, Y: 60, W: 180, H: 72})
	tab.committed = tab.canvas.Clone()
	var a native.Assembly
	Register(&a)
	cat := i18n.New(a.Locales...)
	f := &nodeMenuFixture{canvasTab: tab, label: func(key string) string { return cat.In("en", key) }}
	f.Tester = uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ui.Column().Style(st.Size(st.Fill)).Children(func() {
			chat := ui.NewSignal(f.chat)
			ui.TextInputBase(chat).OnChange(func() { f.chat = chat.Peek() }).Key("chat").Label("Chat").Style(st.Width(st.Fill), st.Height(40))
			p.surface(c, p, p.active)
		})
	}, 800, 640, "en")
	t.Cleanup(f.Tester.Close)
	f.Frame()
	f.Frame()
	return f
}

func (f *nodeMenuFixture) point(id string) ui.Point {
	r := f.editor.rect(*f.node(id))
	return ui.Point{X: r.X + 16, Y: 40 + r.Y + 16}
}

func (f *nodeMenuFixture) open(id string) {
	f.RightClickAt(f.point(id))
	f.Frame()
}

func (f *nodeMenuFixture) choose(t *testing.T, key string) {
	t.Helper()
	if err := f.ChooseMenuItem(f.label(key)); err != nil {
		t.Fatalf("%v; menu: %v", err, f.Menu())
	}
	f.Frame()
}

func TestNodeContextMenuCard(t *testing.T) {
	f := newNodeMenuFixture(t)
	f.ClickAt(ui.Point{X: 20, Y: 20})
	f.Type("chat")
	f.open("hero")
	if f.selected != "hero" || f.editor.drag != nil || slices.Contains(f.Menu(), f.label("creative_ungroup")) {
		t.Fatalf("card did not win over its selected frame: %s %v", f.selected, f.Menu())
	}
	f.MoveTo(f.point("note"))
	f.choose(t, "creative_remove")
	if f.node("hero") != nil || f.node("cover") == nil || f.node("note") == nil || len(f.canvas.Edges) != 0 || len(f.undo) != 1 {
		t.Fatalf("wrong deletion: %+v", f.canvas)
	}
	f.Type("!")
	if f.chat != "chat!" {
		t.Fatal("card menu took focus from chat", f.chat)
	}
	f.undoLast()
	f.Frame()
	if f.dirty() || f.node("hero").Path != "art/hero.png" {
		t.Fatal("undo failed to restore the file reference and its edge")
	}
	f.open("note")
	f.choose(t, "creative_edit")
	d := f.inline
	if d == nil || d.node.ID != "note" || !d.body {
		t.Fatal("edit did not open the text body")
	}
	f.open("note")
	if len(f.Menu()) == 0 || slices.Contains(f.Menu(), f.label("creative_remove")) || f.inline != d {
		t.Fatal("card menu displaced the text menu", f.Menu())
	}
	f.CloseMenu()
	f.Key(0, ui.KeyEscape)
	f.Frame()
	if f.inline != nil || f.dirty() {
		t.Fatal("text editing lost focus or committed unexpectedly")
	}
}

func TestNodeContextMenuRemoveOnlyHitCard(t *testing.T) {
	t.Chdir(t.TempDir())
	f := newNodeMenuFixture(t)
	path := f.node("hero").Path
	if err := os.Mkdir("art", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	f.ClickAt(f.point("hero"))
	f.Frame()
	at := f.point("note")
	f.HoldModifiers(ui.Shift)
	f.ClickAt(at)
	f.HoldModifiers(0)
	f.Frame()
	f.open("hero")
	if !slices.Contains(f.Menu(), f.label("creative_group")) {
		t.Fatal("expected both cards to remain selected")
	}
	f.choose(t, "creative_remove")
	if f.node("hero") != nil || f.node("note") == nil || f.node("cover") == nil || len(f.undo) != 1 {
		t.Fatal("removal was not limited to the clicked card")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "source" {
		t.Fatal("removing the reference changed its source", err)
	}
}

func TestNodeContextMenuGroup(t *testing.T) {
	f := newNodeMenuFixture(t)
	f.open("cover")
	if slices.Contains(f.Menu(), f.label("creative_remove")) {
		t.Fatal("group offered card removal")
	}
	f.choose(t, "creative_ungroup")
	if f.node("cover") != nil || f.node("hero").Parent != "" || f.selected != "hero" || len(f.undo) != 1 {
		t.Fatal("ungroup did not keep and select the child")
	}
	at := f.point("note")
	f.HoldModifiers(ui.Shift)
	f.ClickAt(at)
	f.HoldModifiers(0)
	f.Frame()
	f.open("hero")
	f.choose(t, "creative_group")
	if f.node("hero").Parent != f.selected || f.node("note").Parent != f.selected || len(f.undo) != 2 {
		t.Fatal("right-click lost the multi-selection")
	}
	f.undoLast()
	f.undoLast()
	if f.dirty() {
		t.Fatal("undo did not restore original group and edge")
	}
}

func TestNodeContextMenuStaleTarget(t *testing.T) {
	f := newNodeMenuFixture(t)
	f.open("hero")
	f.CloseMenu()
	f.RightClickAt(ui.Point{X: 10, Y: 60})
	f.Frame()
	if len(f.Menu()) != 0 || f.selected != "hero" {
		t.Fatal("empty space reused a previous menu", f.Menu())
	}
	f.open("hero")
	f.selected = "note"
	f.choose(t, "creative_remove")
	if f.dirty() {
		t.Fatal("selection change redirected a pending deletion")
	}
	f.open("hero")
	other := &canvasTab{canvas: f.canvas.Clone(), owner: f.owner, selected: "hero"}
	other.canvas.ID = "other"
	other.committed = other.canvas.Clone()
	f.owner.active = other
	f.choose(t, "creative_remove")
	if f.dirty() || other.dirty() {
		t.Fatal("menu choice crossed boards with identical node IDs")
	}
}
