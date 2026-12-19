//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
)

// htmlBlock builds an HTML block of the document o shows.
func htmlBlock(o *markdown.Options) func(c *ui.Context, source string) {
	inner, centred := &markdown.Options{}, &markdown.Options{}
	inner.Block = documentImageBlock(inner)
	centred.Block = alignedDocumentImageBlock(centred, ui.Center)
	return func(c *ui.Context, source string) {
		copyNestedOptions(c, inner, o)
		copyNestedOptions(c, centred, o)
		block := ui.Column(c).FillWidth()
		cache := ui.Local(block, "html-block", func() htmlBlockCache { return htmlBlockCache{} })
		block.Children(func() {
			for i, chunk := range cache.convert(source) {
				opts := inner
				if chunk.centred {
					opts = centred
				}
				prevImageSize := opts.ImageSize
				if len(chunk.imageSizes) > 0 {
					sizes := chunk.imageSizes
					opts.ImageSize = func(dest string) (float32, float32) {
						if sz, ok := sizes[dest]; ok {
							return sz[0], sz[1]
						}
						if prevImageSize != nil {
							return prevImageSize(dest)
						}
						return 0, 0
					}
				}
				if chunk.centred {
					markdown.View(c.Key(i), chunk.markdown, opts).AlignSelf(ui.Center)
				} else {
					markdown.View(c.Key(i), chunk.markdown, opts)
				}
				opts.ImageSize = prevImageSize
			}
		})
	}
}
