//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
)

// The retained row owns its conversion. Each chunk keeps its own image size
// lookup until asynchronous loads finish; sibling chunks cannot overwrite it.
func htmlBlock(o *markdown.Options, open func(string)) func(*ui.Context, string) {
	return func(c *ui.Context, source string) {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			for i, chunk := range splitHTML(source) {
				inner := &markdown.Options{}
				copyNestedOptions(c, inner, o)
				inner.OnLink = open
				align := s.Start
				if chunk.centred {
					align = s.Center
				}
				inner.Block = documentImageBlock(inner, align, open)
				if len(chunk.imageSizes) > 0 {
					inner.ImageSize = func(dest string) (float32, float32) {
						if size, ok := chunk.imageSizes[dest]; ok {
							return size[0], size[1]
						}
						if o.ImageSize != nil {
							return o.ImageSize(dest)
						}
						return 0, 0
					}
				}
				view := markdown.View(chunk.markdown, inner).Key(i)
				if chunk.centred {
					view.Style(s.AlignSelf(s.Center), s.MaxWidth(s.Percent(100)))
				}
			}
		})
	}
}
