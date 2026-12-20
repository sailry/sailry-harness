// Markdown is adapted from Lobe MyGo's markdown.Markdown
// (github.com/lobehub/lobe-mygo pkg/markdown/markdown.go at 5b3ecde):
//
// MIT License
//
// Copyright (c) 2026 LobeHub
//
// Permission is hereby granted, free of charge, to any person obtaining a
// copy of this software and associated documentation files (the
// "Software"), to deal in the Software without restriction, including
// without limitation the rights to use, copy, modify, merge, publish,
// distribute, sublicense, and/or sell copies of the Software, and to
// permit persons to whom the Software is furnished to do so, subject to
// the following conditions:
//
// The above copyright notice and this permission notice shall be included
// in all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS
// OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
// MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.
// IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY
// CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT,
// TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE
// SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
//
// Changes: the caller's MyGo markdown.Options pass through whole, Kit filling
// the unset Theme, Reveal, code renderers and a document's HTML; the variants' themes from
// the palette rather than Lobe's type scale; code blocks as CodeBlock rather
// than Highlighter and Snippet; no wrapping column, the view being MyGo's
// own; short streamed blocks use MyGo's character reveal.

package kit

import (
	"runtime"
	"strings"
	"sync"
	"weak"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// MarkdownVariant picks the look Markdown gives a view whose Options
// leave Theme unset.
type MarkdownVariant int

const (
	// Document is for documents and details: MyGo's DefaultTheme of the
	// app theme.
	Document MarkdownVariant = iota
	// Chat is for replies: 14 DIP text on 24 DIP lines, emphasis in
	// primary, code blocks on a 3.5% foreground tint.
	Chat
	// MarkdownFile is the reading view of a Markdown file.
	MarkdownFile
	markdownVariantCount
)

// MarkdownBodyFont keeps file previews and rich editing at the same size.
const MarkdownBodyFont = 16

// MarkdownProps are how Markdown shows its source.
type MarkdownProps struct {
	// Variant is the look when Options.Theme is unset.
	Variant MarkdownVariant
	// Animated tells a source still being written, as a reply streaming
	// in: what is half written shows as it will most likely end. Clear it
	// once the source is complete, in the same place.
	Animated bool
	// Done, when set, follows completion of a retained stream instead of Animated.
	Done func() bool
	// Options are MyGo's, every one of them the caller's. Markdown fills
	// Theme (the Variant's, following the app theme while it stays
	// Kit's), Reveal, CodeBlock, the mermaid fence and, for a Document, HTML in
	// place when they are unset. Reuse the Options for a document so its
	// image cache stays with the view. nil uses Kit's variant defaults.
	Options *markdown.Options
	// OnLink, when set, handles link clicks inside rendered Markdown.
	OnLink func(dest string)
	// DecorateLink, when set, resolves an inline leading icon, color, and
	// optional hover tooltip for custom link schemes.
	DecorateLink func(dest string) (icon *ui.SVG, color markdown.Color, tooltip string, ok bool)
}

// MyGo reshapes a paragraph on every reveal frame. Cap the source being
// paced, including its old prefix, so large blocks keep the caller's cadence.
const streamRevealLimit = 1024

var (
	streamReveal = markdown.Reveal{Unit: markdown.ByCharacter}
	staticReveal = markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}
)

func configureMarkdown(c *ui.Context, p MarkdownProps, o *markdown.Options) {
	// Options can outlive this view. Drop window-bound callbacks on unmount
	// and restore any caller-provided decorators they temporarily replaced.
	decorate := p.DecorateLink
	if decorate != nil || o.LinkIcon == nil {
		icon, preview := o.LinkIcon, o.Preview
		ui.OnCleanup(func() {
			o.LinkIcon = icon
			if decorate != nil {
				o.Preview = preview
			}
		})
	}
	if decorate != nil {
		o.LinkIcon = func(dest string, size float32) (markdown.InlineObject, bool) {
			pal := theme.Of(c)
			if icon, color, _, ok := decorate(dest); ok && icon != nil {
				if color == (markdown.Color{}) {
					color = pal.LinkInk()
				}
				return markdown.InlineObject{Width: size + 4, Height: size * 0.85, Depth: size * 0.15, Draw: func(painter *ui.Painter, r ui.Rect) {
					painter.Icon(icon, ui.Rect{X: r.X, Y: r.Y, W: size, H: size}, color)
				}}, true
			}
			return DefaultLinkObject(dest, size, pal)
		}
		o.Preview = func(c *ui.Context, dest string) func(ui.Element) {
			_, _, tooltip, ok := decorate(dest)
			tipText := strings.TrimSpace(tooltip)
			if !ok || tipText == "" {
				return nil
			}
			return func(tip ui.Element) {
				markdownTooltip(c, tip, tipText)
			}
		}
	} else if o.LinkIcon == nil {
		o.LinkIcon = func(dest string, size float32) (markdown.InlineObject, bool) {
			return DefaultLinkObject(dest, size, theme.Of(c))
		}
	}
	if o.CodeBlock == nil {
		o.CodeBlock = CodeBlock
	}
	BindMermaid(o, nil)
	// A reply's tables span the message with rounded corners
	// (markdown_table.go).
	if p.Variant == Chat && o.Block == nil {
		o.Block = chatTableBlock(o)
	}
}

type markdownThemeKey struct {
	p weak.Pointer[theme.Palette]
	v MarkdownVariant
}

var (
	markdownThemes sync.Map // markdownThemeKey -> *markdown.Theme
	markdownOwn    sync.Map // weak.Pointer[markdown.Theme] -> struct{}: Kit's themes
)

func isMarkdownTheme(th *markdown.Theme) bool {
	if th == nil {
		return false
	}
	_, ok := markdownOwn.Load(weak.Make(th))
	runtime.KeepAlive(th)
	return ok
}

// MarkdownTheme is the look of a Variant in the app theme.
func MarkdownTheme(c *ui.Context, v MarkdownVariant) *markdown.Theme {
	return markdownThemeForPalette(theme.Of(c), v, func() *markdown.Theme {
		return markdown.DefaultTheme(c.Theme())
	})
}

func markdownThemeForPalette(p *theme.Palette, v MarkdownVariant, defaultTheme func() *markdown.Theme) *markdown.Theme {
	wp := weak.Make(p)
	key := markdownThemeKey{wp, v}
	if th, ok := markdownThemes.Load(key); ok {
		runtime.KeepAlive(p)
		return th.(*markdown.Theme)
	}
	var th *markdown.Theme
	if v == Chat {
		th = chatTheme(p)
	} else {
		th = defaultTheme()
		if th != nil && v == MarkdownFile {
			th.FontSize = MarkdownBodyFont
			th.LineHeight = 1.75
		}
		if th != nil && p != nil {
			link := p.LinkInk()
			th.Link = link
			th.LinkHover = linkHoverInk(p, link)
			th.LinkBackground = link.Alpha(0.12)
			th.LinkHoverBackground = link.Alpha(0.24)
			th.LinkRadius = 6
			th.LinkPaddingX = 5
			th.LinkPaddingY = 1
			th.LinkMarginX = 4
			th.FileLinkText = p.BodyInk()
			th.FileLinkLine = p.SecondaryInk()
			th.FileLinkBackground = p.Foreground.Alpha(0.05)
			th.FileLinkHoverBackground = p.Foreground.Alpha(0.11)
			th.FileLinkBorder = p.Foreground.Alpha(0.14)
			th.FileLinkHoverBorder = p.Foreground.Alpha(0.24)
			th.CodePaddingX = 4
			th.CodePaddingY = 0.5
			th.CodeMarginX = 3
		}
	}
	if th != nil && p != nil {
		tint := float32(0.035)
		if p.Dark {
			tint = 0.05
		}
		th.CodeBlockBackground = p.Background.Mix(p.Foreground, tint)
		th.CodeBlockBorder = p.Separator()
		th.CodeBlockRadius = p.RadiusLg
		th.TableRadius = p.RadiusLg
	}
	wth := weak.Make(th)
	if _, owned := markdownOwn.LoadOrStore(wth, struct{}{}); !owned && th != nil {
		runtime.AddCleanup(th, func(w weak.Pointer[markdown.Theme]) { markdownOwn.Delete(w) }, wth)
	}
	actual, loaded := markdownThemes.LoadOrStore(key, th)
	if !loaded && p != nil {
		runtime.AddCleanup(p, func(k markdownThemeKey) { markdownThemes.Delete(k) }, key)
	}
	runtime.KeepAlive(p)
	return actual.(*markdown.Theme)
}

// chatTheme uses 14 DIP text on 24 DIP lines.
func chatTheme(p *theme.Palette) *markdown.Theme {
	link := p.LinkInk()
	strong := strongInk(p)
	return &markdown.Theme{
		FontSize:                14,
		LineHeight:              24.0 / 14,
		CodeSize:                1, // Match the surrounding message size.
		CodeLineHeight:          18 / 12.5,
		Text:                    assistant(p),
		Muted:                   p.MutedForeground,
		Link:                    link,
		LinkHover:               linkHoverInk(p, link),
		LinkBackground:          link.Alpha(0.06),
		LinkHoverBackground:     link.Alpha(0.24),
		LinkRadius:              6,
		LinkPaddingX:            5,
		LinkPaddingY:            1,
		LinkMarginX:             4,
		FileLinkText:            p.BodyInk(),
		FileLinkLine:            p.SecondaryInk(),
		FileLinkBackground:      p.Foreground.Alpha(0.05),
		FileLinkHoverBackground: p.Foreground.Alpha(0.11),
		FileLinkBorder:          p.Foreground.Alpha(0.14),
		FileLinkHoverBorder:     p.Foreground.Alpha(0.24),
		Strong:                  strong,
		StrongWeight:            400,
		StrongBackground:        strong.Alpha(0.06),
		StrongRadius:            5,
		StrongPaddingX:          4,
		StrongPaddingY:          0.5,
		StrongMarginX:           3,
		Code:                    p.Foreground,
		CodeBackground:          p.Muted,
		CodePaddingX:            4,
		CodePaddingY:            0.5,
		CodeMarginX:             3,
		Mark:                    p.Warning.Alpha(0.35),
		CodeBlockPadding:        12.0 / 14, // 12 DIP on all sides
		Rule:                    p.Border,
		TableBorder:             p.Border,
		QuoteBar:                p.Border,
		QuoteText:               p.MutedForeground,
	}
}

// DefaultLinkObject builds the default leading icon object for standard
// Markdown links, rendering multi-color file-type icons for file references
// and monochrome semantic icons for URLs and schemes.
func DefaultLinkObject(dest string, size float32, p *theme.Palette) (markdown.InlineObject, bool) {
	if markdown.IsFileLink(dest) {
		svg := icons.FileTypeIcon(dest)
		if svg == nil {
			return markdown.InlineObject{}, false
		}
		return markdown.InlineObject{Width: size + 4, Height: size * 0.85, Depth: size * 0.15, Draw: func(painter *ui.Painter, r ui.Rect) {
			painter.Image(svg, ui.Rect{X: r.X, Y: r.Y, W: size, H: size}, ui.Contain)
		}}, true
	}
	icon, color, ok := DefaultLinkIcon(dest, p)
	if !ok || icon == nil {
		return markdown.InlineObject{}, false
	}
	return markdown.InlineObject{Width: size + 4, Height: size * 0.85, Depth: size * 0.15, Draw: func(painter *ui.Painter, r ui.Rect) {
		painter.Icon(icon, ui.Rect{X: r.X, Y: r.Y, W: size, H: size}, color)
	}}, true
}

// DefaultLinkIcon chooses a semantic leading icon for standard Markdown link
// destinations when no custom scheme decorator claimed the link.
func DefaultLinkIcon(dest string, p *theme.Palette) (*ui.SVG, markdown.Color, bool) {
	d := strings.TrimSpace(dest)
	if d == "" || strings.HasPrefix(d, "#") {
		return nil, markdown.Color{}, false
	}
	lower := strings.ToLower(d)
	color := p.LinkInk()
	switch {
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		return icons.Globe, color, true
	case strings.HasPrefix(lower, "mailto:"):
		return icons.Inbox, color, true
	case strings.HasPrefix(lower, "file://"):
		return icons.FileText, color, true
	}
	if scheme, _, hasScheme := strings.Cut(lower, ":"); hasScheme && !strings.ContainsAny(scheme, "/\\.") {
		return icons.ExternalLink, color, true
	}
	return icons.FileText, color, true
}

// assistant is the reply's text color: the package's assistant message
// foreground, else the theme's.
func assistant(p *theme.Palette) markdown.Color {
	if p.Variant != nil {
		return p.Variant.Messages["assistant"].Foreground.Or(p.Foreground)
	}
	return p.Foreground
}

func strongInk(p *theme.Palette) markdown.Color {
	if p == nil {
		return markdown.Color{}
	}
	return p.LinkInk()
}

func linkHoverInk(p *theme.Palette, base markdown.Color) markdown.Color {
	if p == nil {
		return base
	}
	if p.Dark {
		return base.Mix(p.Foreground, 0.42)
	}
	return base.Mix(p.Foreground, 0.16)
}
