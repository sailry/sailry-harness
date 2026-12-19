//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func drawMarkdownTable(c *ui.Context, d *parser.Document, i int, o *markdown.Options, rows [][]string, headers []bool, weights []float32, radius float32) {
	th, b := o.Theme, d.Block(i)
	var opts markdownTableOptions
	opts.sync(o)
	grid := ui.Column().Key(b.Start).Style(s.Width(s.Fill), s.MinWidth(0), s.BorderWidth(1), s.BorderColor(th.TableBorder), s.Radius(radius), s.Overflow(s.Clip)).Role(ui.RoleTable)
	grid.Children(func() {
		for r, row := range rows {
			rowEl := ui.Row().Key(r).Role(ui.RoleRow).Style(s.Width(s.Fill), s.MinWidth(0), s.Align(s.Stretch))
			switch {
			case headers[r]:
				header := th.TableHeader
				if header == (s.Color{}) {
					header = theme.Of(c).Foreground.Alpha(0.04)
				}
				rowEl.Style(s.Background(header))
			case r%2 == 0 && th.TableStripe.A > 0:
				rowEl.Style(s.Background(th.TableStripe))
			}
			if r > 0 {
				rowEl.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(th.TableBorder))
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
					cell := ui.Column().Key(k).Role(role).Style(s.Grow(weights[k]+4), s.Basis(0), s.MinWidth(markdownTableColumnMin), s.Padding(8, 12), s.Justify(s.Center))
					switch b.Align[k] {
					case parser.AlignCenter:
						cell.Style(s.Align(s.Center))
					case parser.AlignRight:
						cell.Style(s.Align(s.End))
					}
					if k > 0 {
						cell.Style(s.BorderWidth(0, 0, 0, 1), s.BorderColor(th.TableBorder))
					}
					if text != "" {
						cell.Children(func() { markdown.View(text, cellOpts) })
					}
				}
			})
		}
	})
}
