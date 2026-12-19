package desktop

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestInlineAtWorldPoint(t *testing.T) {
	_, tab, _ := importFixture(t)
	for _, value := range []string{"", " \n\t"} {
		tab.insertTextAt(495, 288)
		tab.inline.value = value
		if !tab.finishInline(nil, false) || tab.dirty() || len(tab.undo) != 0 || tab.inline != nil {
			t.Fatal("blank annotation enlarged frame or entered history")
		}
	}
	tab.insertTextAt(-350, 42)
	if d := tab.inline; d == nil || d.node.Parent != "" || d.node.X != -350 || d.node.Y != 42 {
		t.Fatal("stale frame selection took a root annotation")
	}
	tab.finishInline(nil, true)
	tab.selected = ""
	tab.insertTextAt(495, 288)
	tab.inline.value = "First\nSecond\nThird\nFourth"
	if !tab.finishInline(nil, false) || len(tab.undo) != 1 {
		t.Fatal("missing text checkpoint")
	}
	n := tab.canvas.Nodes[2]
	f := tab.canvas.Nodes[0]
	if n.X != 495 || n.Y != 288 || n.Parent != f.ID || n.H <= 72 || n.Name != "First" || f.X+f.W < n.X+n.W || f.Y+f.H < n.Y+n.H {
		t.Fatal("text or frame did not follow the insertion point", n, f)
	}
	tab.beginInline(n.ID, true)
	tab.inline.value = "  "
	tab.finishInline(nil, false)
	if tab.canvas.Nodes[2] != n || len(tab.undo) != 1 {
		t.Fatal("blank edit removed existing text")
	}
	tab.beginInline(n.ID, true)
	tab.inline.value = "Short"
	tab.finishInline(nil, false)
	if edited := tab.canvas.Nodes[2]; edited.H >= n.H || edited.X != n.X || edited.Y != n.Y {
		t.Fatal("editing did not resize in place", edited)
	}
	tab.undoLast()
	tab.undoLast()
	if tab.dirty() {
		t.Fatal("undo did not restore the original frame")
	}
}

func TestInlinePastePlainText(t *testing.T) {
	p, tab, _ := importFixture(t)
	tab.editor.tab = tab
	v := uitest.Fast(func(c *ui.Context) {
		p.importArea(c, p, tab, func() {
			tab.editor.render(c.Key(tab), &tab.canvas, tab.selected, func(id string) { tab.selected = id }, func() {}, func(string) {})
		})
	}, 800, 640, "en")
	v.Frame()
	v.Frame()
	v.ClickAt(40, 100)
	v.Frame()
	v.ClickAt(40, 100)
	v.Frame()
	wx, wy := tab.editor.worldAt(40, 100)
	if d := tab.inline; d == nil || !d.adding || d.node.X != wx || d.node.Y != wy {
		t.Fatal("double-click failed to open an annotation at the clicked world point", d)
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	v.ClickAt(60, 100)
	v.Frame()
	v.SetClipboard(" \n")
	v.Key(ui.Cmd, ui.KeyV)
	v.Frame()
	if tab.dirty() || tab.inline != nil {
		t.Fatal("blank clipboard text created a card")
	}
	text := "/not/a/local/upload.png\r\n" + strings.Repeat("多行内容", 40)
	v.SetClipboard(text)
	v.Key(ui.Cmd, ui.KeyV)
	v.Frame()
	if tab.importing || len(tab.canvas.Nodes) != 3 || len(tab.undo) != 1 {
		t.Fatal("missing plain text paste")
	}
	n := tab.canvas.Nodes[2]
	if n.Kind != "text" || n.Path != "" || n.Parent != "" || n.Text != strings.ReplaceAll(text, "\r\n", "\n") || n.H <= 72 {
		t.Fatal("clipboard content changed or wrapping did not resize the card", n)
	}
	tab.beginInline(n.ID, true)
	v.Frame()
	v.Frame()
	v.SetClipboard("replacement")
	v.Key(ui.Cmd, ui.KeyA)
	v.Key(ui.Cmd, ui.KeyV)
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if len(tab.canvas.Nodes) != 3 || tab.canvas.Nodes[2].Text != "replacement" {
		t.Fatal("editor paste created a second card")
	}
}
