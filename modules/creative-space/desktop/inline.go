package desktop

import (
	"math"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
)

// Pending text lives on the stage, not in the graph. An empty or cancelled
// annotation must never create a card, enlarge its parent or enter history.
type inlineEdit struct {
	node                      model.Node
	value                     string
	adding, body, initialized bool
	anchored                  bool
	measuredValue             string
	measuredHeight            float64
}

func (t *canvasTab) node(id string) *model.Node {
	for i := range t.canvas.Nodes {
		if t.canvas.Nodes[i].ID == id {
			return &t.canvas.Nodes[i]
		}
	}
	return nil
}

func (p *projectState) insert(c *ui.Context, t *canvasTab, kind string) {
	if p.active != t || t.deleting || t.importing || p.dialog != nil || p.picker != nil || !t.finishInline(c, false) {
		return
	}
	if kind == "file" {
		p.openProjectPicker(c, t)
		return
	}
	if kind != "text" {
		return // Frames can only be created by grouping existing cards.
	}
	n := model.Node{ID: model.NewID(), Kind: kind, W: 224, H: 72, Name: i18n.T(c, "creative_text")}
	if selected := t.node(t.selected); selected != nil {
		n.Parent = selected.Parent
		if selected.Kind == "frame" {
			n.Parent = selected.ID
		}
	}
	x, y := t.editor.center()
	n.X, n.Y = x-n.W/2, y-n.H/2
	next := t.canvas.Clone()
	model.Place(&next, &n)
	t.editor.reveal(n)
	t.inline = &inlineEdit{node: n, adding: true, body: true}
}

// insertTextAt starts a draft at an explicit world point. Selection and the
// toolbar's automatic placement must not redirect a double-click to another frame.
func (t *canvasTab) insertTextAt(x, y float64) {
	if t.loading || t.deleting || t.recovery.blocked() || !t.finishInline(nil, false) {
		return
	}
	at := importAt(t, x, y)
	t.inline = &inlineEdit{adding: true, body: true, anchored: true, node: model.Node{
		ID: model.NewID(), Kind: "text", Parent: at.frame, X: x, Y: y, W: 224, H: 72,
	}}
}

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

// Tab switches can commit without a UI context. Reuse the last measurement
// at the card's world width, independent of the current viewport zoom.
func (d *inlineEdit) cardHeight(c *ui.Context) float64 {
	if d.measuredHeight != 0 && d.measuredValue == d.value {
		return d.measuredHeight
	}
	d.measuredValue = d.value
	d.measuredHeight = annotationHeight(c, d.value, d.node.W)
	return d.measuredHeight
}

// Grow only the containing frame; never move a card that the user positioned.
func encloseCard(canvas *model.Canvas, n model.Node) {
	if n.Parent == "" {
		return
	}
	for i := range canvas.Nodes {
		f := &canvas.Nodes[i]
		if f.ID == n.Parent && f.Kind == "frame" {
			model.ExpandFrame(f, n)
			return
		}
	}
}

func (e *editor) reveal(n model.Node) {
	r := e.rect(n)
	if r.X < 0 || r.Y < 0 || r.X+r.W > float32(e.width) || r.Y+r.H > float32(e.height) || r.W < 120 || r.H < 36 {
		e.fitNodes([]model.Node{n})
	}
}

// The inline editor is clamped to the viewport, but the card belongs at the
// original world point. Pan only the overflow so blur leaves the text in view.
func (e *editor) keepTextVisible(n model.Node) {
	if e.zoom <= 0 || e.width <= 8 || e.height <= 8 {
		return
	}
	// At overview scale the painted card can be smaller than one glyph.
	// Never shrink a tall note to fit: keep its first lines readable instead.
	r := e.rect(n)
	if r.W < 120 || r.H < 36 {
		zoom := min(1, (e.width-8)/n.W, max(120/n.W, 36/n.H))
		if zoom > e.zoom {
			e.zoomAt(ui.InputEvent{X: r.X, Y: r.Y}, zoom/e.zoom)
			r = e.rect(n)
		}
	}
	shift := func(start, size float32, viewport float64) float64 {
		end := max(4, viewport-4-float64(size))
		return (float64(start) - max(4, min(float64(start), end))) / e.zoom
	}
	e.x += shift(r.X, r.W, e.width)
	e.y += shift(r.Y, r.H, e.height)
}

func (p *projectState) editNode(t *canvasTab, id string) {
	if n := t.node(id); n != nil {
		t.beginInline(id, n.Kind == "text")
	}
}

func (t *canvasTab) beginInline(id string, body bool) {
	if t.deleting || !t.finishInline(nil, false) {
		return
	}
	if id == "" {
		t.inline = &inlineEdit{value: t.canvas.Name}
		return
	}
	n := t.node(id)
	if n == nil {
		return
	}
	t.selected = id
	t.editor.selectOnly(id)
	t.editor.reveal(*n)
	t.inline = &inlineEdit{node: *n, value: n.Name, body: body}
	if body {
		t.inline.value = n.Text
	}
}

func annotationName(value string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(boundedBody(value, 512)), "\n")
	runes := []rune(strings.Join(strings.FieldsFunc(line, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " "))
	if len(runes) > 48 {
		return string(runes[:48]) + "…"
	}
	return string(runes)
}

func (t *canvasTab) finishInline(c *ui.Context, cancel bool) bool {
	d := t.inline
	if d == nil {
		return true
	}
	value := strings.TrimSpace(d.value)
	if cancel || t.deleting || value == "" && (d.adding || !d.body || d.node.Kind == "text") {
		t.inline = nil
		return true
	}
	// Rebase on the live draft, never on a captured canvas. A save ack or a
	// completed file transfer may have arrived while the field had focus.
	next := t.canvas.Clone()
	switch {
	case d.adding:
		n := d.node
		n.Text = d.value
		n.H = d.cardHeight(c)
		if name := annotationName(value); name != "" {
			n.Name = name
		}
		if d.anchored {
			encloseCard(&next, n)
		} else {
			model.Place(&next, &n)
		}
		next.Nodes = append(next.Nodes, n)
	case d.node.ID == "":
		next.Name = value
	default:
		for i := range next.Nodes {
			n := &next.Nodes[i]
			if n.ID != d.node.ID {
				continue
			}
			if d.body {
				if n.Kind == "text" && n.Name == annotationName(n.Text) && annotationName(value) != "" {
					n.Name = annotationName(value)
				}
				if n.Kind == "text" && n.Text != d.value {
					n.H = d.cardHeight(c)
					encloseCard(&next, *n)
				}
				n.Text = d.value
			} else {
				n.Name = value
			}
			break
		}
	}
	if next.Validate() != nil {
		if t.owner != nil {
			t.owner.notice(c, "creative_invalid", true)
		}
		return false
	}
	t.inline = nil
	if sameContents(t.canvas, next) {
		return true
	}
	before := t.canvas
	t.canvas = next
	if d.adding {
		t.selected = d.node.ID
		t.editor.selectOnly(t.selected)
	}
	if d.body && d.node.Kind == "text" {
		if n := t.node(d.node.ID); n != nil {
			t.editor.keepTextVisible(*n)
		}
	}
	t.checkpoint(before)
	return true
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
