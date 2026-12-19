//go:build mygo1

package kit

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit/crychic/mermaid"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func mermaidBox(*ui.Context) ui.Element {
	return ui.Column().Key("mermaid").Style(s.AlignSelf(s.Stretch), s.MinWidth(0))
}

// Mermaid shows a standalone diagram, falling back to selectable source.
func Mermaid(c *ui.Context, box ui.Element, src, title string, size float32, chart MermaidChart) {
	if !showMermaid(c, box, src, title, size, chart) {
		box.Style(s.Gap(visualGap)).Children(func() {
			caption(c, title, size)
			Code(c, ui.Column().Key("source"), src, CodeOptions{Tint: true})
		})
	}
}

func showMermaid(c *ui.Context, box ui.Element, src, title string, size float32, chart MermaidChart) bool {
	if len(src) > maxDiagramSource || strings.TrimSpace(src) == "" {
		return false
	}
	if chart != nil && chart(c, box, src, title) {
		return true
	}
	pic, ok := mermaid.PictureOf(c, src)
	if !ok {
		return false
	}
	name := title
	if name == "" {
		name = pic.Title
	}
	if name == "" {
		name = pic.Kind
	}
	look := func() *ui.Theme {
		p := theme.Of(c)
		t := *c.Theme()
		t.Surface, t.SurfaceHover, t.Border, t.Radius = p.Muted, p.Secondary, p.Border, p.Radius/2
		return &t
	}
	box.Style(s.Gap(visualGap)).Children(func() {
		if !pic.Titled {
			caption(c, title, size)
		}
		// Size follows both the initial layout and subsequent pane resizes.
		bounds := box.Size()
		// Clipping subtracts float32 window coordinates. Leave a subpixel
		// below the hard cap so a fractional top cannot round the height up.
		const viewportHeight = diagramHeight - 1.0/64
		scale := ui.NewMemo(func() float32 {
			k := min(float32(1), diagramHeight/pic.Height)
			if width := bounds.Get().Width; width > 0 {
				k = min(k, width/pic.Width)
			}
			return k
		})
		width := func() float32 {
			k := max(scale.Get(), diagramScale)
			if k < 1 {
				return float32(int(pic.Width * k))
			}
			return pic.Width
		}
		ui.DynamicOn(func() bool { return scale.Get() < diagramScale }, func(scrolls bool) {
			view := func() {
				ui.Themed(look).Key("picture").Style(s.Background(s.Transparent), s.Width(width), s.NoShrink(true), s.AlignSelf(s.Start)).Children(func() {
					image, ok := mermaid.Draw(c, src, mermaid.Options{Label: name, Failed: i18n.T(c, "artifact_preview_failed")})
					if ok && !scrolls {
						image.Style(s.MaxHeight(viewportHeight))
					}
				})
			}
			if scrolls {
				ui.Column().Key("diagram").Style(s.Overflow(s.ScrollBoth), s.Width(s.Fill), s.Height(min(pic.Height*diagramScale, viewportHeight))).Children(view)
			} else {
				view()
			}
		})
	})
	return true
}

func caption(c *ui.Context, text string, size float32) {
	if text != "" {
		ui.Text(text).Key("caption").Style(s.FontSize(size), s.TextColor(theme.Of(c).MutedForeground))
	}
}
