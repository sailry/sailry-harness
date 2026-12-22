package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

func TestCreativeRetainedInlineDraft(t *testing.T) {
	var a native.Assembly
	Register(&a)
	catalog := i18n.New(a.Locales...)
	p, tab := fixture(t)
	preview := newPreviewFixture(t, p.node)
	delete(p.projects, p.scope)
	p.scope, p.services = preview.key, preview.services
	p.projects[p.scope] = p
	tab.node("hero").Path = preview.file.Path
	tab.committed = tab.canvas.Clone()
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		theme.Apply(c, "", theme.Dark)
		p.renderPanel(c)
	}, 440, 720, 1, "en", uitest.Quiet)
	e := &tab.editor
	t.Cleanup(func() {
		tt.Close()
		if e.stage != (ui.Element{}) || e.repaint != nil || e.preview != nil || e.beforeChange != nil || p.previews.repaint != nil || p.previews.ctx != nil {
			t.Error("unmounted stage retained callbacks or preview resources")
		}
	})
	frame := func() { tt.Frame(); tt.Frame() }
	frame()
	stage, width := e.stage, e.width
	if stage == (ui.Element{}) || preview.worker == nil {
		t.Fatal("missing stage or image request")
	}
	tab.insertTextAt(100, 100)
	p.publish()
	frame()
	draft := tab.inline
	tt.Type("草稿")
	frame()
	// A streamed workspace change, thumbnail completion and layout pass
	// must leave the same input focused, without committing the pending card.
	p.listing = true
	p.publish()
	frame()
	preview.run()
	preview.apply()
	frame()
	tt.Resize(640, 560)
	tt.SetLocale("zh-CN")
	frame()
	if reads := tt.Untracked(); len(reads) > 0 {
		t.Fatalf("untracked text editor reads: %v", reads)
	}
	if field, ok := tt.AccessByRole(ui.RoleTextField, catalog.In("zh-CN", "creative_text")); !ok || !field.Focused {
		t.Fatalf("localized editor lost focus: %+v", field)
	}
	if e.stage != stage || e.width == width || p.previews.entries[preview.file.Path].src == nil {
		t.Fatal("stage replaced or did not receive size and preview updates")
	}
	if draft == nil || tab.inline != draft || draft.value != "草稿" || tab.dirty() {
		t.Fatal("workspace updates lost or committed the draft")
	}
	tt.Type("保留")
	frame()
	if draft.value != "草稿保留" {
		t.Fatal("input lost focus or selection", draft.value)
	}
	tt.Key(0, ui.KeyEscape)
	frame()
	if tab.inline != nil || tab.dirty() {
		t.Fatal("cancelling the draft changed the canvas")
	}
}

func TestCreativeInlineGestures(t *testing.T) {
	var a native.Assembly
	Register(&a)
	catalog := i18n.New(a.Locales...)
	p, tab := fixture(t)
	tab.canvas.Nodes = nil
	tab.canvas.Edges = nil
	tab.committed = tab.canvas.Clone()
	tab.selected = ""
	tt := uitest.New(func(c *ui.Context) { i18n.Bind(c, catalog); theme.Apply(c, "", theme.Dark); p.renderPanel(c) }, 440, 720, 1, "zh-CN", uitest.Quiet)
	t.Cleanup(tt.Close)
	frame := func() { tt.Frame(); tt.Frame() }
	frame()
	shot := func(name string) {
		if dir := os.Getenv("SAILRY_UI_SHOTS"); dir != "" {
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	click := func(key string) {
		t.Helper()
		label := catalog.In("zh-CN", key)
		b, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || b.Disabled {
			t.Fatal("missing button", label, tt.Texts())
		}
		r := b.Bounds
		tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		frame()
	}
	double := func(x, y float32) {
		tt.Advance(time.Second)
		tt.ClickAt(ui.Point{X: x, Y: y})
		frame()
		tt.PressButton(ui.Point{X: x, Y: y}, 0, 2)
		tt.ReleaseButton(ui.Point{X: x, Y: y}, 0)
		frame()
	}
	// Create a group from two real cards; the toolbar cannot make an empty frame.
	for _, text := range []string{"参考一", "参考二"} {
		click("creative_text")
		tt.Type(text)
		tt.Key(0, ui.KeyEnter)
		frame()
	}
	if len(tab.canvas.Nodes) != 2 {
		t.Fatal("missing seed cards")
	}
	tab.editor.fit()
	frame()
	const stageY = 54 // Panel header; tools are below the canvas.
	first := tab.editor.rect(tab.canvas.Nodes[0])
	tt.HoldModifiers(ui.Shift)
	tt.ClickAt(ui.Point{X: first.X + first.W/2, Y: stageY + first.Y + first.H/2})
	tt.HoldModifiers(0)
	frame()
	click("creative_group")
	if tab.inline != nil || p.dialog != nil || len(tab.canvas.Nodes) != 3 || tab.canvas.Nodes[2].Kind != "frame" {
		t.Fatal("group should be on stage immediately")
	}
	container := tab.canvas.Nodes[2]
	tab.editor.fit()
	frame()
	b := tab.editor.rect(container)
	double(b.X+62, b.Y+stageY+16)
	if tab.inline == nil || tab.inline.node.ID != container.ID || tab.inline.body || p.dialog != nil {
		t.Fatal("double-click did not edit the frame header", tt.Texts())
	}
	tt.Type("海报方案")
	frame()
	shot("rename")
	tt.Key(0, ui.KeyEnter)
	frame()
	if tab.inline != nil || tab.canvas.Nodes[2].Name != "海报方案" {
		t.Fatal("rename not committed", tab.canvas.Nodes[2].Name)
	}
	click("creative_text")
	tt.Type("主视觉：暖色逆光")
	frame()
	shot("note")
	tt.ClickAt(ui.Point{X: 15, Y: 80})
	frame()
	if len(tab.canvas.Nodes) != 4 || tab.canvas.Nodes[3].Parent != container.ID || tab.canvas.Nodes[3].Text != "主视觉：暖色逆光" || tab.inline != nil {
		t.Fatal("text was not placed on blur", tab.canvas, tab.inline)
	}
	shot("placed")
	r := tab.editor.rect(tab.canvas.Nodes[3])
	double(r.X+30, r.Y+stageY+12)
	if tab.inline == nil || !tab.inline.body {
		t.Fatal("cannot edit existing annotation")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("背景：雨后街道")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("夜景")
	tt.Key(0, ui.KeyEnter)
	frame()
	if tab.canvas.Nodes[3].Text != "背景：雨后街道\n夜景" {
		t.Fatal("multiline edit lost", tab.canvas.Nodes[3])
	}
	click("menu_undo")
	if tab.canvas.Nodes[3].Text != "主视觉：暖色逆光" {
		t.Fatal("editing did not undo as one change")
	}
	click("menu_redo")
	if tab.canvas.Nodes[3].Text != "背景：雨后街道\n夜景" {
		t.Fatal("redo lost annotation")
	}
	click("creative_text")
	tt.Key(0, ui.KeyEscape)
	frame()
	if len(tab.canvas.Nodes) != 4 || tab.inline != nil {
		t.Fatal("cancel created orphan")
	}
}
