package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Markdown mounts one view for the whole stream. Its source and completion
// can change independently, without replacing earlier blocks or selection.
func Markdown[V ui.StringValue](c *ui.Context, src V, p MarkdownProps) *markdown.ViewElement {
	o := p.Options
	if o == nil {
		o = &markdown.Options{}
	}
	if p.OnLink != nil {
		o.OnLink = p.OnLink
	}
	configureMarkdown(c, p, o)
	if o.Theme == nil || isMarkdownTheme(o.Theme) {
		ui.Watch(func() *markdown.Theme { return MarkdownTheme(c, p.Variant) }, func(next, _ *markdown.Theme) {
			if o.Theme == nil || isMarkdownTheme(o.Theme) {
				o.Theme = next
			}
		})
	}
	var view *markdown.ViewElement
	if p.Variant != Chat {
		// A fragment inside an HTML block or image run belongs to this view,
		// not the child Markdown view containing the link.
		open := func(dest string) {
			openDocumentLink(c, o, dest)
			if o.OnLink == nil && len(dest) != 0 && dest[0] == '#' && view != nil {
				view.ScrollToAnchor(dest)
			}
		}
		if o.HTML == nil {
			o.HTML = htmlBlock(o, open)
			ui.OnCleanup(func() { o.HTML = nil })
		}
		if o.LoadImage != nil && o.Block == nil {
			o.Block = documentImageBlock(o, s.Start, open)
			ui.OnCleanup(func() { o.Block = nil })
		}
	}
	read, _ := textSource(src)
	done := p.Done
	if done == nil {
		done = func() bool { return !p.Animated }
	}
	// Reveal controls pacing, not parser completion: an unclosed fence must
	// still disable copying when motion is reduced or the budget is exceeded.
	text := func() string {
		value := read()
		if o.Reveal == nil || o.Reveal == &streamReveal || o.Reveal == &staticReveal {
			o.Reveal = &streamReveal
			if done() || c.Preferences().ReduceMotion || len(value) >= streamRevealLimit {
				o.Reveal = &staticReveal
			}
		}
		return value
	}
	view = markdown.Stream(text, done, o)
	return view
}

func markdownTooltip(c *ui.Context, tip ui.Element, text string) {
	Floating(c, tip).Style(s.Dynamic(func() s.Attr {
		t := c.Theme()
		return s.Of(s.Radius(theme.Of(c).Radius), s.MaxWidth(t.Space(80)),
			s.Padding(t.Space(1.25), t.Space(2)), s.FontSize(t.FontSize), s.MarginBottom(t.Space(1.5)))
	})).Children(func() { ui.Text(text) })
}
