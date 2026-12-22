package desktop

import (
	"slices"
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	kit "github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

func (w *workspace) importToolbar(c *ui.Context, p *projectState, t *canvasTab) {
	busy := func() bool {
		w.watch()
		return t.importing || t.loading || t.deleting || t.recovery.blocked() || p.picker != nil
	}
	kit.IconButton(c, icons.FolderOpen, i18n.T(c, "creative_import"), 28, false).Key("import").Disabled(busy).OnClick(p.action(func() { p.insert(c, t, "file") }))
}

func (p *projectState) pasteImage(c *ui.Context, t *canvasTab) {
	p.pasteClipboard(c, t, importCenter(t), false)
}

func (p *projectState) pasteClipboard(c *ui.Context, t *canvasTab, at importPoint, allowText bool) {
	sv := c.Clipboard()
	offered := sv.Formats()
	for _, candidate := range []struct {
		format transfer.Format
		ext    string
	}{
		{transfer.PNG, "png"}, {"image/jpeg", "jpg"}, {"image/gif", "gif"}, {"image/webp", "webp"},
	} {
		if !slices.Contains(offered, candidate.format) {
			continue
		}
		data, err := sv.Data(candidate.format).Read(candidate.format)
		if err == nil && len(data) > 0 {
			p.startImport(c, t, at, importInput{image: slices.Clone(data), ext: candidate.ext})
			return
		}
	}
	if allowText && !t.loading && !t.deleting && t.inline == nil {
		if text := sv.Text(); text != "" {
			if strings.TrimSpace(text) == "" {
				return
			}
			// Clipboard text is content, never a local path or upload source.
			t.insertTextAt(at.x, at.y)
			if t.inline != nil {
				t.inline.value = strings.ReplaceAll(text, "\r\n", "\n")
				t.finishInline(c, false)
			}
			return
		}
	}
	p.notice(c, "creative_no_image", true)
}

func (w *workspace) importArea(c *ui.Context, p *projectState, t *canvasTab, render func()) {
	area := ui.Column().Key(t).Style(st.Width(st.Fill), st.Grow(1), st.MinWidth(0), st.MinHeight(0)).Focusable()
	area.Children(render)
	valid := func() bool {
		return p.dialog == nil && p.picker == nil && p == w.current && p.active == t && !t.recovery.blocked()
	}
	at := func(x, y float32) importPoint {
		wx, wy := t.editor.worldAt(float64(x), float64(y))
		return importAt(t, wx, wy)
	}
	windowPoint := func(point ui.Point) importPoint {
		r := area.Bounds()
		return at(point.X-r.X, point.Y-r.Y)
	}
	var pointer, drop ui.Point
	var over bool
	area.OnPointerMove(func(x, y float32) { pointer = ui.Point{X: x, Y: y}; over = true }).OnHover(func(in bool) { over = in })
	area.OnKey(func(ev ui.KeyEvent) bool {
		if ev.Mods != ui.Cmd || ev.Key != ui.KeyV {
			return false
		}
		if ev.Repeat || !valid() || t.inline != nil || c.FocusTakesText() {
			return true
		}
		point := importCenter(t)
		if over {
			point = at(pointer.X, pointer.Y)
		}
		p.pasteClipboard(c, t, point, true)
		w.publish()
		return true
	})
	area.OnDrop(func(d native.FileDrag, point ui.Point) {
		if !valid() {
			return
		}
		if t.importing {
			p.notice(c, "creative_import_busy", true)
		} else if t.loading || !p.importReference(t, windowPoint(point), d) {
			p.notice(c, "creative_import_scope", true)
		}
		w.publish()
	})
	// Native file drags do not move the mouse. Their last window coordinate
	// belongs to this target, even if the editor has scrolled since entry.
	area.OnFileDragMove(func(point ui.Point) { drop = point }).OnFileDrop(func(paths []string) {
		if !valid() || len(paths) == 0 {
			return
		}
		p.startImport(c, t, windowPoint(drop), importInput{paths: slices.Clone(paths)})
		w.publish()
	})
}
