package kit

import (
	"strings"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// MyGo's markdown view leaves HTML blocks to its Options.HTML and shows
// them as their source without one; it has no HTML renderer of its own.
// A document's blocks, as a README's centred badges and links, show here
// as the Markdown they convert to, in a view sharing the document's look,
// links and selection. A block aligned to the centre (align="center", or
// <center>) shows centred. Images use the document's captured image loader.

// htmlChunk is a part of an HTML block: its Markdown, whether it is centred,
// and any explicit <img width height> dimensions stripped during conversion.
type htmlChunk struct {
	markdown   string
	centred    bool
	imageSizes map[string][2]float32
}

// Each mounted block owns only its current conversion. A process-wide cache
// would keep closed documents (including inline image data) alive.
type htmlBlockCache struct {
	source string
	chunks []htmlChunk
}

func (cache *htmlBlockCache) convert(source string) []htmlChunk {
	if cache.source != source {
		cache.source, cache.chunks = source, splitHTML(source)
	}
	return cache.chunks
}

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

// copyNestedOptions supplies the views within o's document with its look
// and links, sharing its selection. Links forward through the outer document
// so its headings remain the fragment targets. They take no HTML of their own,
// so a tag the conversion leaves shows as text.
func copyNestedOptions(c *ui.Context, inner, o *markdown.Options) {
	inner.Theme, inner.Extensions, inner.CodeBlock = o.Theme, o.Extensions, o.CodeBlock
	inner.LinkMenu, inner.Preview, inner.LoadImage, inner.ImageSize = o.LinkMenu, o.Preview, o.LoadImage, o.ImageSize
	inner.LinkIcon, inner.Resolve = o.LinkIcon, o.Resolve
	inner.Code, inner.WrapCode, inner.Math, inner.InlineMath = o.Code, o.WrapCode, o.Math, o.InlineMath
	inner.Reveal, inner.ShareSelection = o.Reveal, true
	inner.OnLink = func(dest string) { openDocumentLink(c, o, dest) }
}

// splitHTML splits an HTML block into runs of its top-level nodes, centred
// or not, each converted to Markdown once.
func splitHTML(source string) []htmlChunk {
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(source), body)
	if err != nil {
		return []htmlChunk{{markdown: source}}
	}
	var chunks []htmlChunk
	var run strings.Builder
	var sizes map[string][2]float32
	centred := false
	flush := func() {
		if run.Len() == 0 {
			return
		}
		md, err := htmltomarkdown.ConvertString(run.String())
		run.Reset()
		chunkSizes := sizes
		sizes = nil
		if err != nil || strings.TrimSpace(md) == "" {
			return
		}
		chunks = append(chunks, htmlChunk{markdown: md, centred: centred, imageSizes: chunkSizes})
	}
	for _, n := range nodes {
		if n.Type == html.TextNode && strings.TrimSpace(n.Data) == "" {
			continue
		}
		if c := isCentred(n); c != centred {
			flush()
			centred = c
		}
		collectHTMLImageSizes(n, &sizes)
		if err := html.Render(&run, n); err != nil {
			return []htmlChunk{{markdown: source}}
		}
	}
	flush()
	return chunks
}

// isCentred reports whether n is a block aligned to the centre.
func isCentred(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if n.DataAtom == atom.Center {
		return true
	}
	for _, a := range n.Attr {
		if a.Key == "align" && strings.EqualFold(strings.TrimSpace(a.Val), "center") {
			return true
		}
	}
	return false
}
