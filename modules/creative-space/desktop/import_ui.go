//go:build !mygo1

package desktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	kit "github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

func (w *workspace) importToolbar(c *ui.Context, p *projectState, t *canvasTab) {
	busy := t.importing || t.loading || t.deleting || t.recovery.blocked() || p.picker != nil
	kit.IconButton(c.Key("import"), icons.FolderOpen, i18n.T(c, "creative_import"), 28, false).
		Disabled(busy).OnClick(func() { p.insert(c, t, "file") })
}

func (p *projectState) pasteImage(c *ui.Context, t *canvasTab) {
	p.pasteClipboard(c, t, importCenter(t), false)
}

func (p *projectState) pasteClipboard(c *ui.Context, t *canvasTab, at importPoint, allowText bool) {
	sv := c.Services()
	offered := sv.ClipboardFormats()
	for _, candidate := range []struct {
		format transfer.Format
		ext    string
	}{
		{transfer.PNG, "png"}, {"image/jpeg", "jpg"}, {"image/gif", "gif"}, {"image/webp", "webp"},
	} {
		if !slices.Contains(offered, candidate.format) {
			continue
		}
		data, err := sv.ReadClipboardData(candidate.format).Read(candidate.format)
		if err == nil && len(data) > 0 {
			p.startImport(c, t, at, importInput{image: slices.Clone(data), ext: candidate.ext})
			return
		}
	}
	if allowText && !t.loading && !t.deleting && t.inline == nil {
		if text := sv.ReadClipboard(); text != "" {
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
	area := ui.Column(c.Key("import-area").Key(t)).FillWidth().Grow(1).MinWidth(0).MinHeight(0).Focusable()
	// FileDrop hit-tests the drop point but does not move MyGo's pointer.
	// Observe that hit in stage coordinates without taking any editor input.
	type hit struct {
		x, y  float32
		valid bool
	}
	last := ui.Local(area, "file-hit", func() hit { return hit{} })
	area.Children(func() {
		render()
		ui.Box(c.Key("file-hit")).Absolute().Left(0).Right(0).Top(0).Bottom(0).
			HitTest(func(x, y float32, r ui.Rect) bool {
				*last = hit{x - r.X, y - r.Y, true}
				return false
			}).DroppedFiles()
	})
	if p.dialog != nil || p.picker != nil || p != w.current || p.active != t || t.recovery.blocked() {
		return
	}
	paste := !c.FocusTakesText() && t.inline == nil && area.Shortcut(ui.Cmd, ui.KeyV) && !c.ShortcutRepeated()
	d, dropped := ui.Drop[native.FileDrag](area)
	paths := area.DroppedFiles()
	if !paste && !dropped && len(paths) == 0 {
		return
	}
	cx, cy := t.editor.center()
	at := importAt(t, cx, cy)
	x, y, over := area.PointerPosition()
	if len(paths) > 0 && last.valid {
		x, y, over = last.x, last.y, true
	}
	if over {
		wx, wy := t.editor.worldAt(float64(x), float64(y))
		at = importAt(t, wx, wy)
	}
	if paste {
		p.pasteClipboard(c, t, at, true)
	}
	if dropped {
		if t.importing {
			p.notice(c, "creative_import_busy", true)
		} else if t.loading || !p.importReference(t, at, d) {
			p.notice(c, "creative_import_scope", true)
		}
	}
	if len(paths) > 0 {
		p.startImport(c, t, at, importInput{paths: slices.Clone(paths)})
	}
}
