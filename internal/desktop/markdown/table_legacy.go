//go:build !mygo1

package markdown

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func measureSpans(c *ui.Context, spans []span) float32 { w, _ := c.MeasureText(0, spans...); return w }

// table builds a table: rows of cells as wide as their column's widest,
// up to Theme.TableMaxColumn, which wrap beyond, scrolling sideways when
// wider than the view.
func (st *viewState) table(c *ui.Context, i int, base spanStyle) ui.Element {
	d := st.doc
	th := &st.th
	b := d.Block(i)
	cols := len(b.Align)
	padX, padY := th.em(th.TableCellPadding[0]), th.em(th.TableCellPadding[1])
	ts, widths := st.tableWidths(c, i, base)
	frame := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Border(1, th.TableBorder).Radius(th.TableRadius).Clip()
	innerW := frame.LayoutBounds().W - 2
	if innerW <= 0 {
		if !ts.laidOut {
			ts.laidOut = true
			c.Invalidate()
		}
		innerW = ts.innerW
	} else {
		diff := innerW - ts.innerW
		if diff < 0 {
			diff = -diff
		}
		if diff > 0.5 {
			ts.innerW = innerW
			c.Invalidate()
		}
	}
	displayWidths := displayColumns(widths, innerW)
	return frame.Children(func() {
		scroll := ui.ScrollHorizontal(c).AlignSelf(ui.Stretch).MinWidth(0)
		scroll.Children(func() {
			grid := ui.Column(c).Shrink(0).Role(ui.RoleTable)
			grid.Children(func() {
				n := 0
				for r := i + 1; r < d.Block(i).Next; r = d.Block(r).Next {
					row := d.Block(r)
					rowEl := ui.Row(c).Role(ui.RoleRow).AlignItems(ui.Stretch)
					if row.Header {
						rowEl.Background(th.TableHeader)
					} else if n%2 == 1 && th.TableStripe.A > 0 {
						rowEl.Background(th.TableStripe)
					}
					if n > 0 {
						rowEl.BorderWidth(1, 0, 0, 0).BorderColor(th.TableBorder)
					}
					if st.fade != nil && b.Open {
						if a := st.fade(row.Start); a < 1 {
							rowEl.Opacity(a)
						}
					}
					header := row.Header
					rowEl.Children(func() {
						k := 0
						for cell := r + 1; cell < d.Block(r).Next; cell = d.Block(cell).Next {
							if k >= cols {
								break
							}
							s := base
							role := ui.RoleCell
							if header {
								s.weight = th.StrongWeight
								role = ui.RoleColumnHeader
							}
							box := ui.Column(c).Width(displayWidths[k]).Shrink(0).Padding(padY, padX).Role(role)
							if k > 0 {
								box.BorderWidth(0, 0, 0, 1).BorderColor(th.TableBorder)
							}
							align := ui.Start
							switch b.Align[k] {
							case parser.AlignCenter:
								align = ui.Center
							case parser.AlignRight:
								align = ui.End
							}
							box.Children(func() { st.paragraph(c, cell, s).TextAlign(align) })
							k++
						}
					})
					n++
				}
			})
		})
	})
}
