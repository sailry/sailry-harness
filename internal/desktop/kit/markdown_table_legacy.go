//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func drawMarkdownTable(c *ui.Context, d *parser.Document, i int, o *markdown.Options, rows [][]string, headers []bool, weights []float32, radius float32) {
	p, th, b := theme.Of(c), o.Theme, d.Block(i)
	grid := ui.Column(c.Key(b.Start)).FillWidth().MinWidth(0).Border(1, th.TableBorder).Radius(radius).Clip().Role(ui.RoleTable)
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
