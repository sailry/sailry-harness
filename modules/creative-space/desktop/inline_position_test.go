package desktop

import (
	"testing"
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
