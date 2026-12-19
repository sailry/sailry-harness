//go:build mygo1

package desktop

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestInlinePastePlainText(t *testing.T) {
	p, tab, _ := importFixture(t)
	tab.editor.tab = tab
	v := uitest.Fast(func(c *ui.Context) {
		p.importArea(c, p, tab, func() {
			tab.editor.render(c, &tab.canvas, tab.selected, func(id string) { tab.selected = id }, func() {}, func(string) {})
		})
	}, 800, 640, "en")
	t.Cleanup(v.Close)
	v.Frame()
	v.Frame()
	v.ClickAt(ui.Point{X: 40, Y: 100})
	v.Frame()
	v.PressButton(ui.Point{X: 40, Y: 100}, 0, 2)
	v.ReleaseButton(ui.Point{X: 40, Y: 100}, 0)
	v.Frame()
	wx, wy := tab.editor.worldAt(40, 100)
	if d := tab.inline; d == nil || !d.adding || d.node.X != wx || d.node.Y != wy {
		t.Fatal("double-click failed to open an annotation at the clicked world point", d)
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	v.ClickAt(ui.Point{X: 60, Y: 100})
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
	tab.editor.redraw()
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
