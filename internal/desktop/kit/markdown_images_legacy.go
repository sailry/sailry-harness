//go:build !mygo1

package kit

import (
	"net/url"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
)

// Pinned MyGo only loads images in paragraphs containing images alone; raw
// inline <img> and linked images otherwise show as text. Split only those
// document paragraphs into native Markdown runs. The outer view retains the
// original source, and nested views share its selection and image loader.
func documentImageBlock(o *markdown.Options) func(*ui.Context, *parser.Document, int) bool {
	return alignedDocumentImageBlock(o, ui.Start)
}

func alignedDocumentImageBlock(o *markdown.Options, justify ui.Align) func(*ui.Context, *parser.Document, int) bool {
	inner := &markdown.Options{}
	var source string
	cache := map[int][]documentImageRun{}
	return func(c *ui.Context, d *parser.Document, i int) bool {
		if o.LoadImage == nil || d.Block(i).Kind != parser.Paragraph {
			return false
		}
		if source != d.Source() {
			source = d.Source()
			clear(cache)
		}
		runs, ok := cache[i]
		if !ok {
			runs = paragraphImageRuns(d, i)
			cache[i] = runs
		}
		if len(runs) == 0 {
			return false
		}
		copyNestedOptions(c, inner, o)
		var layout ui.Element
		if len(runs) > 1 && !slices.ContainsFunc(runs, func(run documentImageRun) bool { return !run.image }) {
			layout = ui.Row(c).Wrap().Justify(justify).AlignItems(ui.Center)
		} else {
			layout = ui.Column(c)
		}
		layout.Gap(8).Children(func() {
			for k, run := range runs {
				prevImageSize := inner.ImageSize
				if run.width > 0 || run.height > 0 {
					w, h := run.width, run.height
					inner.ImageSize = func(string) (float32, float32) { return w, h }
				}
				if run.link == "" {
					markdown.View(c.Key(k), run.markdown, inner).MaxWidthPercent(100)
					inner.ImageSize = prevImageSize
					continue
				}
				// MyGo links are text-only; an image view needs a container with link semantics.
				link := ui.ButtonBase(c.Key(k)).Role(ui.RoleLink).Cursor(ui.CursorPointer).Tooltip(run.link).MaxWidthPercent(100)
				if link.Clicked() {
					openDocumentLink(c, o, run.link)
				}
				if o.LinkMenu != nil {
					link.ContextMenu(func(m *ui.Menu) { o.LinkMenu(m, run.link) })
				}
				link.Children(func() { markdown.View(c, run.markdown, inner).MaxWidthPercent(100) })
				if o.Preview != nil {
					if fill := o.Preview(c, run.link); fill != nil {
						ui.TooltipBase(c, link, fill)
					}
				}
				inner.ImageSize = prevImageSize
			}
		})
		return true
	}
}

// Nested runs have no document headings of their own. Route their links through
// the captured outer options so fragment jumps reach the complete document.
func openDocumentLink(c *ui.Context, outer *markdown.Options, dest string) {
	if outer.OnLink != nil {
		outer.OnLink(dest)
		return
	}
	if strings.HasPrefix(dest, "#") {
		outer.Anchor = dest
		outer.AnchorVersion++
		return
	}
	if ui.SafeToOpen(dest) {
		c.OpenURL(dest)
		return
	}
	if router := c.Router(); router != nil {
		u, err := url.Parse(dest)
		if err == nil && !u.IsAbs() && u.Host == "" && !strings.ContainsAny(dest, "\\\x00") && !strings.HasPrefix(dest, "//") {
			router.Push(dest)
		}
	}
}
