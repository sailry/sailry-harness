//go:build !mygo1

package desktop

import (
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
)

// Measure the same font and inset used by the card. Bound only measurement,
// not the saved text: long notes remain editable in a scrolling text area.
func annotationHeight(c *ui.Context, value string, width float64) float64 {
	text := boundedBody(value, 6144)
	lines := 1 + strings.Count(text, "\n")
	if c != nil && lines < 64 {
		_, one := c.MeasureText(0, ui.Span{Text: "M", Size: kit.RowFont})
		_, h := c.MeasureText(float32(max(1, width-26)), ui.Span{Text: text, Size: kit.RowFont})
		if one > 0 {
			lines = max(lines, int(math.Round(float64(h/one))))
		}
	}
	return max(72, 24+float64(min(64, lines))*20)
}

func (t *canvasTab) inlineField(c *ui.Context, d *inlineEdit, w, h float32) {
	pal := theme.Of(c)
	var field ui.Element
	if d.body {
		field = ui.TextAreaBase(c.Key(d), &d.value).LineHeight(1.4).Label(i18n.T(c, "creative_text")).Placeholder(i18n.T(c, "creative_text"))
	} else {
		field = ui.TextInputBase(c.Key(d), &d.value).Label(i18n.T(c, "workspace_rename"))
	}
	field.Size(w, h).FontSize(kit.RowFont).Padding(6, 9).Radius(6).Background(pal.Surface).Border(1, pal.Border).FocusRing(false).TextColor(pal.SurfaceForeground).CaretColor(pal.Foreground).AutoFocus()
	if d.body && d.node.Kind == "text" {
		field.Padding(9, 13).Radius(pal.RadiusLg)
	}
	if !d.initialized && !d.body {
		field.SetTextSelection(0, len(d.value))
		d.initialized = true
	}
	composing := field.Composing()
	field.OnTextKey(func(k ui.TextKey) bool {
		if composing || t.inline != d || k.Mods != 0 || (k.Key != ui.KeyEnter && k.Key != ui.KeyEscape) {
			return false
		}
		t.finishInline(c, k.Key == ui.KeyEscape)
		return true
	})
	if field.FocusLeft() && t.inline == d {
		if !t.finishInline(c, false) {
			field.Focus()
		}
	}
}

func (t *canvasTab) renderInline(c *ui.Context) {
	d := t.inline
	if d == nil || d.node.ID == "" {
		return
	}
	e := &t.editor
	r := e.rect(d.node)
	x, y := r.X+4, r.Y+3
	w, h := min(max(150, r.W-8), float32(e.width)-8), float32(32)
	if d.body {
		if d.node.Kind == "text" {
			x, y = r.X, r.Y
			w = min(max(150, r.W), float32(e.width)-8)
			h = float32(d.cardHeight(c))
			if float64(w) != d.node.W {
				h = float32(annotationHeight(c, d.value, float64(w)))
			}
		} else {
			h = max(66, r.H-6)
		}
		h = min(h, float32(e.height)-8)
	}
	if w <= 0 || h <= 0 {
		return
	}
	x, y = max(4, min(x, float32(e.width)-w-4)), max(4, min(y, float32(e.height)-h-4))
	ui.Column(c.Key("inline")).Absolute().Left(x).Top(y).Size(w, h).Children(func() { t.inlineField(c, d, w, h) })
}
