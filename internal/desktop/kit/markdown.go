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
	"sync"
	"weak"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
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
)

// MarkdownProps are how Markdown shows its source.
type MarkdownProps struct {
	// Variant is the look when Options.Theme is unset.
	Variant MarkdownVariant
	// Animated tells a source still being written, as a reply streaming
	// in: what is half written shows as it will most likely end. Clear it
	// once the source is complete, in the same place.
	Animated bool
	// Options are MyGo's, every one of them the caller's. Markdown fills
	// Theme (the Variant's, following the app theme while it stays
	// Kit's), Reveal, CodeBlock, the mermaid fence and, for a Document, HTML in
	// place when they are unset, so pass the same Options each frame: they also keep the
	// view's images. nil uses the window's shared Options of the Variant.
	Options *markdown.Options
}

type sharedMarkdownOptionsKey struct{}

// MyGo reshapes a paragraph on every reveal frame. Cap the source being
// paced, including its old prefix, so large blocks keep the caller's cadence.
const streamRevealLimit = 1024

var (
	streamReveal = markdown.Reveal{Unit: markdown.ByCharacter}
	staticReveal = markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}
)

// Markdown shows src, MyGo's markdown.View, or markdown.Stream while
// Animated: CommonMark with MyGo's extensions, selectable and copying as
// text, HTML or Markdown, links opening as Options say.
func Markdown(c *ui.Context, src string, p MarkdownProps) ui.Element {
	o := p.Options
	if o == nil {
		shared := *ui.Local(c.Root(), sharedMarkdownOptionsKey{}, func() *[2]markdown.Options { return new([2]markdown.Options) })
		o = &shared[p.Variant]
	}
	if o.Theme == nil || isMarkdownTheme(o.Theme) {
		o.Theme = MarkdownTheme(c, p.Variant)
	}
	if o.Reveal == nil || o.Reveal == &streamReveal || o.Reveal == &staticReveal {
		o.Reveal = &streamReveal
		// MyGo's ReduceMotion disables fading, but still paces characters.
		// Finished revisions also flush immediately instead of replaying history.
		if !p.Animated || c.Preferences().ReduceMotion || len(src) >= streamRevealLimit {
			o.Reveal = &staticReveal
		}
	}
	if o.CodeBlock == nil {
		o.CodeBlock = CodeBlock
	}
	BindMermaid(o, nil)
	// A document's HTML blocks show rendered (markdown_html.go); a reply's
	// show as their source.
	if p.Variant == Document && o.HTML == nil {
		o.HTML = htmlBlock(o)
	}
	if p.Variant == Document && o.LoadImage != nil && o.Block == nil {
		o.Block = documentImageBlock(o)
	}
	// A reply's tables span the message with rounded corners
	// (markdown_table.go).
	if p.Variant == Chat && o.Block == nil {
		o.Block = chatTableBlock(o)
	}
	if p.Animated {
		return markdown.Stream(c, src, o)
	}
	return markdown.View(c, src, o)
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

// chatTheme is the reply's look: 14 DIP text on 24 DIP lines, code blocks on
// a 3.5% foreground tint.
func chatTheme(p *theme.Palette) *markdown.Theme {
	return &markdown.Theme{
		FontSize:            14,
		LineHeight:          24.0 / 14,
		CodeSize:            13.0 / 14, // ems: Kit's 13 DIP mono size
		CodeLineHeight:      18 / 12.5,
		Text:                assistant(p),
		Muted:               p.MutedForeground,
		Link:                p.Link,
		Strong:              p.Primary, // answers emphasize in primary
		Code:                p.Foreground,
		CodeBackground:      p.Muted,
		CodeBlockBackground: p.Foreground.Alpha(0.035),
		CodeBlockBorder:     p.Border,
		CodeBlockRadius:     p.Radius,
		Mark:                p.Warning.Alpha(0.35),
		CodeBlockPadding:    12.0 / 14, // ems; the reference pads 12 x 10
		Rule:                p.Border,
		TableBorder:         p.Border,
		QuoteBar:            p.Border,
		QuoteText:           p.MutedForeground,
	}
}

// assistant is the reply's text color: the package's assistant message
// foreground, else the theme's.
func assistant(p *theme.Palette) ui.Color {
	if p.Variant != nil {
		return p.Variant.Messages["assistant"].Foreground.Or(p.Foreground)
	}
	return p.Foreground
}
