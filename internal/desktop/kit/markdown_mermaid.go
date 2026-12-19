package kit

import (
	"maps"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
)

const (
	// maxDiagramSource is the longest source drawn as a diagram: a longer
	// one stays a code block, as layout runs on the UI goroutine. Pele's
	// own limit is 50,000 characters.
	maxDiagramSource = 64 * 1024
	// diagramHeight is the tallest a diagram is and diagramScale the
	// smallest it is scaled to fit the reply: one still larger scrolls.
	diagramHeight = 420
	diagramScale  = 0.7
	// visualGap is between a visual and its caption.
	visualGap = 6
)

// MermaidChart optionally draws a surface's own chart for a Mermaid source.
// Returning false leaves the source to the standard diagram renderer.
type MermaidChart func(c *ui.Context, box ui.Element, source, title string) bool

// BindMermaid adds the fence renderer to a Kit Markdown view's retained options
// without replacing a caller's language handlers or modifying a shared map.
func BindMermaid(o *markdown.Options, chart MermaidChart) {
	if o.Code["mermaid"] != nil {
		return
	}
	code := maps.Clone(o.Code)
	if code == nil {
		code = make(map[string]func(*ui.Context, *markdown.CodeBlockView))
	}
	code["mermaid"] = func(c *ui.Context, b *markdown.CodeBlockView) {
		if b.Open {
			o.CodeBlock(c, b)
			return
		}
		box := mermaidBox(c)
		if !showMermaid(c, box, b.Code(), "", o.Theme.FontSize, chart) {
			box.Children(func() { o.CodeBlock(c, b) })
		}
	}
	o.Code = code
}
