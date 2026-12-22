package desktop

import (
	"math"
	"strings"

	st "github.com/egoist/mygo/style"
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
		font := st.FontSize(kit.RowFont)
		one := c.ShapeText("M", font, 0).Height
		h := c.ShapeText(text, font, float32(max(1, width-26))).Height
		if one > 0 {
			lines = max(lines, int(math.Round(float64(h/one))))
		}
	}
	return max(72, 24+float64(min(64, lines))*20)
}

func (t *canvasTab) inlineField(c *ui.Context, d *inlineEdit, w, h float32) {
	t.mountField(c, d, ui.NewSignal(d.value)).Style(st.Width(w), st.Height(h))
}

func (t *canvasTab) mountField(c *ui.Context, d *inlineEdit, value *ui.Signal[string]) ui.Element {
	var composing func() bool
	changed := func() {
		d.value = value.Peek()
		if d.body && d.node.Kind == "text" {
			d.cardHeight(c)
		}
	}
	key := func(k ui.TextKey) bool {
		if composing() || t.inline != d || k.Mods != 0 || k.Key != ui.KeyEnter && k.Key != ui.KeyEscape {
			return false
		}
		changed()
		t.finishInline(c, k.Key == ui.KeyEscape)
		t.editor.publish()
		return true
	}
	var field ui.Element
	if d.body {
		label := func() string { return i18n.T(c, "creative_text") }
		area := ui.TextAreaBase(value).Placeholder(label).OnChange(changed).OnTextKey(key)
		composing = area.Composing
		field = area.Label(label).Style(st.LineHeight(1.4))
	} else {
		input := ui.TextInputBase(value).OnChange(changed).OnTextKey(key)
		composing = input.Composing
		field = input.Label(func() string { return i18n.T(c, "workspace_rename") })
		if !d.initialized {
			input.SetTextSelection(0, len(d.value))
			d.initialized = true
		}
	}
	field.Key(d).Style(st.FontSize(kit.RowFont), st.Padding(6, 9), st.Radius(6), st.BorderWidth(1), st.Dynamic(func() st.Attr {
		pal := theme.Of(c)
		return st.Of(st.Background(pal.Surface), st.BorderColor(pal.Border), st.TextColor(pal.SurfaceForeground), st.CaretColor(pal.Foreground))
	})).FocusRing(false).AutoFocus()
	if d.body && d.node.Kind == "text" {
		field.Style(st.Padding(9, 13), st.Dynamic(func() st.Attr { return st.Radius(theme.Of(c).RadiusLg) }))
	}
	field.OnFocusLeave(func() {
		if t.inline != d {
			return
		}
		changed()
		if !t.finishInline(c, false) {
			field.Focus()
			return
		}
		t.editor.publish()
	})
	return field
}

func (t *canvasTab) renderInline(c *ui.Context, d *inlineEdit, size ui.Reader[ui.Size]) {
	value := ui.NewSignal(d.value)
	// Position changes do not replace the native text client or its IME session.
	t.mountField(c, d, value).Style(st.Position(st.Absolute), st.Dynamic(func() st.Attr {
		bounds := size.Get()
		d.value = value.Get()
		if bounds.Width <= 8 || bounds.Height <= 8 {
			return st.Size(0)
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
		x, y = max(4, min(x, float32(e.width)-w-4)), max(4, min(y, float32(e.height)-h-4))
		return st.Of(st.Left(x), st.Top(y), st.Width(w), st.Height(h))
	}))
}
