package kit

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// A reply's table spans the message: MyGo's sizes a table to its cells and
// rounds it by a fraction of an em, so Chat draws its own in the Block
// hook. Columns share the width by how much text they hold, each at least
// markdownTableColumnMin, and wrap their cells; every cell is a nested
// view sharing the reply's selection, so links, code and emphasis stay.
const (
	markdownTableRadius    = 8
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
	grid := ui.Column(c.Key(b.Start)).FillWidth().MinWidth(0).Border(1, th.TableBorder).Radius(markdownTableRadius).Clip().Role(ui.RoleTable)
	opts := ui.Local(grid, "cells", func() markdownTableOptions { return markdownTableOptions{} })
	opts.sync(o)
	grid.Children(func() {
		for r, row := range rows {
			rowEl := ui.Row(c.Key(r)).FillWidth().MinWidth(0).Role(ui.RoleRow).AlignItems(ui.Stretch)
			switch {
			case headers[r]:
				header := th.TableHeader
				if header == (ui.Color{}) {
					header = p.Foreground.Alpha(0.04) // MyGo's default header tint
				}
				rowEl.Background(header)
			case r%2 == 0 && th.TableStripe.A > 0:
				rowEl.Background(th.TableStripe)
			}
			if r > 0 {
				rowEl.BorderWidth(1, 0, 0, 0).BorderColor(th.TableBorder)
			}
			rowEl.Children(func() {
				for k, text := range row {
					role, cellOpts := ui.RoleCell, &opts.body
					if headers[r] {
						role, cellOpts = ui.RoleColumnHeader, &opts.header
						if text != "" {
							text = "**" + text + "**"
						}
					}
					cell := ui.Column(c.Key(k)).Grow(weights[k]+4).Basis(0).MinWidth(markdownTableColumnMin).
						Padding(8, 12).Role(role).Justify(ui.Center)
					switch b.Align[k] {
					case parser.AlignCenter:
						cell.AlignItems(ui.Center)
					case parser.AlignRight:
						cell.AlignItems(ui.End)
					}
					if k > 0 {
						cell.BorderWidth(0, 0, 0, 1).BorderColor(th.TableBorder)
					}
					cell.Children(func() {
						if text != "" {
							markdown.View(c.Key("text"), text, cellOpts)
						}
					})
				}
			})
		}
	})
}
