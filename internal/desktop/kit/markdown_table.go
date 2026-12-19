package kit

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// A reply's table spans the message. Columns share the width according to
// their content, each at least markdownTableColumnMin wide. Nested views
// keep links, code, emphasis and the reply's selection in wrapped cells.
const (
	markdownTableColumnMin = 56
	// markdownTableWeightCap keeps one long cell from starving the others.
	markdownTableWeightCap = 40
)

// markdownTableOptions are a table's cell views': the reply's links and
// inline objects, a static reveal and a header look whose strong text is
// the body's color, since a Chat reply's strong text is in primary.
type markdownTableOptions struct {
	body, header markdown.Options
	headerTheme  markdown.Theme
}

func (t *markdownTableOptions) sync(o *markdown.Options) {
	for _, dst := range []*markdown.Options{&t.body, &t.header} {
		dst.Extensions = o.Extensions
		dst.LinkMenu, dst.OnLink, dst.LinkIcon = o.LinkMenu, o.OnLink, o.LinkIcon
		dst.Resolve, dst.CodeLink, dst.Preview = o.Resolve, o.CodeLink, o.Preview
		dst.InlineMath, dst.LoadImage = o.InlineMath, o.LoadImage
		dst.Reveal, dst.ShareSelection = &staticReveal, true
	}
	t.body.Theme = o.Theme
	if o.Theme != nil {
		t.headerTheme = *o.Theme
		t.headerTheme.Strong = o.Theme.Text
		t.header.Theme = &t.headerTheme
	}
}

// chatTableBlock is the Chat variant's Block hook: it builds tables and
// leaves every other block to MyGo.
func chatTableBlock(o *markdown.Options) func(*ui.Context, *parser.Document, int) bool {
	return func(c *ui.Context, d *parser.Document, i int) bool {
		if d.Block(i).Kind != parser.Table {
			return false
		}
		markdownTable(c, d, i, o)
		return true
	}
}

func markdownTable(c *ui.Context, d *parser.Document, i int, o *markdown.Options) {
	p := theme.Of(c)
	th := o.Theme
	b := d.Block(i)
	cols := len(b.Align)
	if cols == 0 {
		return
	}
	// Each row's cells' sources, and each column's share of the width.
	var rows [][]string
	var headers []bool
	weights := make([]float32, cols)
	for r := i + 1; r < b.Next; r = d.Block(r).Next {
		row := make([]string, cols)
		k := 0
		for cell := r + 1; cell < d.Block(r).Next && k < cols; cell = d.Block(cell).Next {
			row[k] = strings.TrimSpace(d.Lines(cell))
			weights[k] = max(weights[k], float32(min(utf8.RuneCountInString(row[k]), markdownTableWeightCap)))
			k++
		}
		rows = append(rows, row)
		headers = append(headers, d.Block(r).Header)
	}
	radius := th.TableRadius
	if radius == 0 {
		radius = p.RadiusLg
	}
	drawMarkdownTable(c, d, i, o, rows, headers, weights, radius)
}
