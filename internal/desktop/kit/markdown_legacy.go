//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type sharedMarkdownOptionsKey struct{}

// Markdown shows src, MyGo's markdown.View, or markdown.Stream while
// Animated: CommonMark with MyGo's extensions, selectable and copying as
// text, HTML or Markdown, links opening as Options say.
func Markdown(c *ui.Context, src string, p MarkdownProps) ui.Element {
	if p.Done != nil {
		p.Animated = !p.Done()
	}
	o := p.Options
	if o == nil {
		if p.OnLink != nil || p.DecorateLink != nil {
			o = &markdown.Options{OnLink: p.OnLink}
		} else {
			shared := *ui.Local(c.Root(), sharedMarkdownOptionsKey{}, func() *[markdownVariantCount]markdown.Options { return new([markdownVariantCount]markdown.Options) })
			o = &shared[p.Variant]
		}
	} else if p.OnLink != nil {
		o.OnLink = p.OnLink
	}
	configureMarkdown(c, p, o)
	if o.Reveal == nil || o.Reveal == &streamReveal || o.Reveal == &staticReveal {
		o.Reveal = &streamReveal
		// MyGo's ReduceMotion disables fading, but still paces characters.
		// Finished revisions also flush immediately instead of replaying history.
		if !p.Animated || c.Preferences().ReduceMotion || len(src) >= streamRevealLimit {
			o.Reveal = &staticReveal
		}
	}
	// A document's HTML blocks show rendered (markdown_html.go); a reply's
	// show as their source.
	if p.Variant != Chat && o.HTML == nil {
		o.HTML = htmlBlock(o)
	}
	if p.Variant != Chat && o.LoadImage != nil && o.Block == nil {
		o.Block = documentImageBlock(o)
	}
	if p.Animated {
		return markdown.Stream(c, src, o)
	}
	return markdown.View(c, src, o)
}

func markdownTooltip(c *ui.Context, tip ui.Element, tipText string) {
	t := c.Theme()
	Floating(c, tip).Radius(theme.Of(c).Radius).
		MaxWidth(t.Space(80)).Padding(t.Space(1.25), t.Space(2)).FontSize(t.FontSize).
		Margin(0, 0, t.Space(1.5), 0).
		Children(func() { ui.Text(c, tipText) })
}
