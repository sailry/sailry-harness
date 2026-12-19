//go:build mygo1

package kit

import (
	"net/url"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
)

func documentImageBlock(o *markdown.Options, justify s.Alignment, open func(string)) func(*ui.Context, *parser.Document, int) bool {
	// Runs without explicit dimensions share the document's native image cache.
	shared := &markdown.Options{}
	return func(c *ui.Context, d *parser.Document, i int) bool {
		if o.LoadImage == nil || d.Block(i).Kind != parser.Paragraph {
			return false
		}
		runs := paragraphImageRuns(d, i)
		if len(runs) == 0 {
			return false
		}
		var layout ui.Element
		if len(runs) > 1 && !slices.ContainsFunc(runs, func(run documentImageRun) bool { return !run.image }) {
			layout = ui.Row().Style(s.Wrap(true), s.Justify(justify), s.Align(s.Center))
		} else {
			layout = ui.Column()
		}
		copyNestedOptions(c, shared, o)
		shared.OnLink = open
		layout.Style(s.Gap(8)).Children(func() {
			for k, run := range runs {
				inner := shared
				if run.width > 0 || run.height > 0 {
					// Image dimensions are read after the asynchronous load.
					inner = &markdown.Options{}
					copyNestedOptions(c, inner, o)
					inner.OnLink = open
					inner.ImageSize = func(string) (float32, float32) { return run.width, run.height }
				}
				if run.link == "" {
					markdown.View(run.markdown, inner).Key(k).Style(s.MaxWidth(s.Percent(100)))
					continue
				}
				link := ui.ButtonBase().Key(k).Role(ui.RoleLink).Style(s.Cursor(s.CursorPointer), s.MaxWidth(s.Percent(100))).
					OnClick(func() { open(run.link) })
				if o.LinkMenu != nil {
					link.ContextMenu(func(m *ui.Menu) { o.LinkMenu(m, run.link) })
				}
				link.Children(func() { markdown.View(run.markdown, inner).Style(s.MaxWidth(s.Percent(100))) })
				if o.Preview != nil {
					if fill := o.Preview(c, run.link); fill != nil {
						ui.TooltipBase(link, run.link, fill)
						continue
					}
				}
				link.Tooltip(run.link)
			}
		})
		return true
	}
}

func openDocumentLink(c *ui.Context, outer *markdown.Options, dest string) {
	switch {
	case outer.OnLink != nil:
		outer.OnLink(dest)
	case strings.HasPrefix(dest, "#"):
		outer.Anchor = dest
		outer.AnchorVersion++
	case ui.SafeToOpen(dest):
		c.OpenURL(dest)
	case outer.Router != nil:
		u, err := url.Parse(dest)
		if err == nil && !u.IsAbs() && u.Host == "" && !strings.ContainsAny(dest, "\\\x00") && !strings.HasPrefix(dest, "//") {
			outer.Router.Push(dest)
		}
	}
}
