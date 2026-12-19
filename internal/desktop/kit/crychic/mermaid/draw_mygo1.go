//go:build mygo1

package mermaid

import (
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"

	pele "github.com/Broderick-Westrope/pele-go"
	_ "github.com/Broderick-Westrope/pele-go/all" // The old diagram package registered all types.
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Options keeps the Markdown caller independent of the legacy component.
// Failed is its localized error heading; Draw declines errors before mounting.
type Options struct{ Label, Failed string }

func labelWidth(text, family string, size float32, st pele.Style) float32 {
	weight := s.Regular
	if st&pele.Bold != 0 {
		weight = s.Bold
	}
	font := s.Of(s.Font(family), s.FontSize(size), s.FontWeight(weight), s.Italic(st&pele.Italic != 0))
	return ui.ShapeText(text, font, 0).Width
}

// Keep the layout when a diagram moves between differently themed surfaces.
// Cache just the last compiled variant, not every accent used in a session.
type scene struct {
	Picture
	svg string

	mu    sync.Mutex
	look  palette
	image *ui.SVG
}

func newScene(p Picture, svg string) *scene { return &scene{Picture: p, svg: svg} }

func (p *scene) textBytes() int { return len(p.svg) }

type palette struct {
	background, text, muted, surface, alt, border, accent, danger s.Color
	radius                                                        float32
}

func (p *scene) vector(t *ui.Theme) *ui.SVG {
	look := palette{t.Background, t.Text, t.TextMuted, t.Surface, t.SurfaceHover, t.Border, t.Accent, t.Danger, t.Radius}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.image == nil || p.look != look {
		img, err := ui.ParseSVG([]byte(look.apply(p.svg)))
		if err != nil || img == nil || len(img.Unsupported()) != 0 {
			return nil
		}
		p.look, p.image = look, img
	}
	return p.image
}

func (p *scene) drawable(c *ui.Context) bool { return p.vector(c.Theme()) != nil }

func css(c s.Color) string {
	c = c.SRGB()
	return fmt.Sprintf("#%02x%02x%02x%02x", c.R, c.G, c.B, c.A)
}

// MyGo supports SVG custom properties but needs a geometry attribute for
// rx and a concrete paint for Pele's nested cluster color-mix expression.
var clusterMix = regexp.MustCompile(`color-mix\(in srgb,var\(--_a\) ([0-9.]+)%,var\(--_bg\)\)`)

func (l palette) apply(svg string) string {
	props := fmt.Sprintf("--pele-bg:%s;--pele-fg:%s;--pele-muted:%s;--pele-line:%s;--pele-surface:%s;--pele-surface-alt:%s;--pele-border:%s;--pele-accent:%s;--pele-critical:%s;",
		css(l.background), css(l.text), css(l.muted), css(l.text), css(l.surface), css(l.alt), css(l.border), css(l.accent), css(l.danger))
	svg = strings.Replace(svg, ` style="`, ` style="`+props, 1)
	svg = strings.ReplaceAll(svg, ` style="rx:var(--_r)`, ` rx="`+strconv.FormatFloat(float64(l.radius), 'f', -1, 32)+`" style="`)
	return clusterMix.ReplaceAllStringFunc(svg, func(expr string) string {
		percent, _ := strconv.ParseFloat(clusterMix.FindStringSubmatch(expr)[1], 32)
		return css(l.background.Mix(l.alt, float32(percent)/100))
	})
}

func (p *scene) draw(c *ui.Context, source string, o Options) (ui.Element, bool) {
	theme := c.Theme()
	img := p.vector(theme)
	if img == nil {
		slog.Debug("crychic: Mermaid failed", "bytes", len(source), "code", "svg")
		return ui.Element{}, false
	}
	slog.Debug("crychic: Mermaid drew", "bytes", len(source), "width", p.Width, "height", p.Height)
	box := ui.Box().Role(ui.RoleImage).Label(o.Label).Style(s.AlignSelf(s.Start), s.NoShrink(true))
	// A local Themed marks its children for paint without changing the
	// window's theme signal. Read the scoped theme from the painter and
	// retain the last valid image on either layout or parse failure.
	update := func(t *ui.Theme) {
		theme = t
		scene := lookup(t, source)
		if scene == nil {
			return
		}
		next := scene.vector(t)
		if next == nil {
			return
		}
		w, h := img.Size()
		img = next
		if nw, nh := img.Size(); nw != w || nh != h {
			box.Relayout()
		}
	}
	// The image widget keeps its intrinsic height at narrow widths. Measure
	// the fitted box itself so scrolling and the next block use that height.
	return box.Measure(func(maxW, _ float32) (float32, float32) {
		w, h := img.Size()
		width := min(maxW, w)
		return width, h * width / w
	}).Draw(func(p *ui.Painter, r ui.Rect) {
		if t := p.Theme(); t != theme {
			update(t)
		}
		p.Image(img, r, ui.Contain)
	}), true
}
