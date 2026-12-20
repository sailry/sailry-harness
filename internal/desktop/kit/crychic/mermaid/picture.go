package mermaid

import (
	"context"
	"encoding/xml"
	"strconv"
	"strings"
	"sync"

	pele "github.com/Broderick-Westrope/pele-go"
	"github.com/egoist/mygo/ui"
)

// Picture is what the library draws of a Mermaid source: its size
// before it is fitted to a width, in the theme's font and text size; the
// kind of diagram; the title the source gives assistive technology
// (accTitle); and whether the picture draws a title of its own.
type Picture struct {
	Width, Height float32
	Kind, Title   string
	Titled        bool
}

// layoutKey identifies the inputs to Pele, independent of the palette.
type layoutKey struct {
	source, font string
	size         float32
}

// Bound both the number of entries and the source and SVG text retained.
// Pele can expand a small input to several megabytes of vector data.
const (
	pictureLimit = 256
	cacheBytes   = 8 << 20
)

// pictures keeps what Pele made of each source, so a source is laid out
// once here however often its diagram is built, and one Pele cannot read
// is not read again every frame.
var pictures = struct {
	sync.Mutex
	bytes int
	m     map[layoutKey]*scene
}{m: map[layoutKey]*scene{}}

// measurer measures labels as the library's does, in the fonts that draw
// them, so the size found here is the size of what it draws.
type measurer struct{ font string }

func (m measurer) Width(text string, size float64, st pele.Style) float64 {
	family := m.font
	if st&pele.Mono != 0 {
		family = "monospace"
	}
	if st&(pele.Sub|pele.Sup) != 0 {
		size /= 1.2
	}
	return float64(labelWidth(text, family, float32(size), st))
}

func lookup(t *ui.Theme, source string) *scene {
	key := layoutKey{source, t.Font, t.Rem(1)}
	pictures.Lock()
	defer pictures.Unlock()
	p, seen := pictures.m[key]
	if !seen {
		p = picture(key)
		cost := len(source)
		if p != nil {
			cost += p.textBytes()
		}
		if cost > cacheBytes {
			return p
		}
		if len(pictures.m) >= pictureLimit || pictures.bytes+cost > cacheBytes {
			clear(pictures.m)
			pictures.bytes = 0
		}
		pictures.m[key] = p
		pictures.bytes += cost
	}
	return p
}

// picture keeps links and external images disabled for untrusted model output.
func picture(key layoutKey) *scene {
	if reserved(key.source) {
		return nil
	}
	off := false
	res, err := pele.Render(context.Background(), key.source, pele.Options{
		Measurer: measurer{key.font}, FontFamily: &key.font, FontSize: pele.Ptr(float64(key.size)), Links: &off, Images: &off})
	if err != nil {
		return nil
	}
	w, h, title := drawing(res.SVG)
	if w <= 0 || h <= 0 {
		return nil
	}
	return newScene(Picture{Width: w, Height: h, Kind: string(res.Type), Title: title,
		Titled: strings.Contains(res.SVG, `class="pele-title"`)}, res.SVG)
}

// reserved reports a source that reads a custom property in Pele's own
// namespaces through var(). Pele passes a style's value on as written, and
// the library fails the whole drawing on a name there it does not know.
func reserved(source string) bool {
	s := strings.ToLower(source)
	for {
		at := strings.Index(s, "var(")
		if at < 0 {
			return false
		}
		s = strings.TrimLeft(s[at+4:], " \t\r\n\f")
		if strings.HasPrefix(s, "--_") || strings.HasPrefix(s, "--pele-") {
			return true
		}
	}
}

// drawing reads what the library takes from the root of Pele's drawing:
// the size it draws at, which is the root's and may be rounded from the
// result's, and the title for assistive technology, the root's first child.
func drawing(svg string) (w, h float32, title string) {
	dec := xml.NewDecoder(strings.NewReader(svg))
	token, _ := dec.Token()
	root, ok := token.(xml.StartElement)
	if !ok {
		return 0, 0, ""
	}
	for _, a := range root.Attr {
		v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(a.Value), "px"), 32)
		if err != nil {
			continue
		}
		switch a.Name.Local {
		case "width":
			w = float32(v)
		case "height":
			h = float32(v)
		}
	}
	if token, _ = dec.Token(); token == nil {
		return w, h, ""
	} else if first, ok := token.(xml.StartElement); !ok || first.Name.Local != "title" {
		return w, h, ""
	}
	token, _ = dec.Token()
	chars, _ := token.(xml.CharData)
	return w, h, strings.TrimSpace(string(chars))
}

// PictureOf reports the natural size and title, or false when the caller
// should show the original source instead of a diagram.
func PictureOf(c *ui.Context, source string) (Picture, bool) {
	p := lookup(c.Theme(), source)
	if p == nil || !p.drawable(c) {
		return Picture{}, false
	}
	return p.Picture, true
}

// Draw builds a still diagram, not an arrival that replays on each scroll.
// The caller owns failure presentation and falls back to the original source.
func Draw(c *ui.Context, source string, o Options) (ui.Element, bool) {
	// Resolve the initial vector synchronously for fallback and measurement.
	// The retained painter owns subsequent scoped theme changes.
	theme := ui.Untrack(c.Theme)
	p := lookup(theme, source)
	if p == nil {
		return ui.Element{}, false
	}
	if o.Label == "" {
		o.Label = p.Title
	}
	if o.Label == "" {
		o.Label = p.Kind
	}
	return p.draw(theme, source, o)
}
