//go:build mygo1

package markdown

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func (st *viewState) table(c *ui.Context, i int, base spanStyle) {
	d, th := st.doc, &st.th
	b := d.Block(i)
	_, widths := st.tableWidths(c, i, base)
	frame := ui.Column().Style(s.MinWidth(0), s.BorderWidth(1), s.BorderColor(th.TableBorder), s.Radius(th.TableRadius), s.Overflow(s.Clip))
	size := frame.Size()
	display := ui.NewMemoFunc(func() []float32 { return displayColumns(widths, size.Get().Width-2) }, nil)
	frame.Children(func() {
		ui.Column().Style(s.MinWidth(0), s.Overflow(s.ScrollX), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.NoShrink(true)).Role(ui.RoleTable).Children(func() {
				n := 0
				for r := i + 1; r < b.Next; r = d.Block(r).Next {
					row := d.Block(r)
					line := ui.Row().Role(ui.RoleRow).Style(s.Align(s.Stretch))
					role := ui.RoleCell
					cellBase := base
					if row.Header {
						role = ui.RoleColumnHeader
						cellBase.weight = th.StrongWeight
						line.Style(s.Background(th.TableHeader))
					} else if n%2 == 1 && th.TableStripe.A > 0 {
						line.Style(s.Background(th.TableStripe))
					}
					if n > 0 {
						line.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(th.TableBorder))
					}
					n++
					if st.fade != nil && b.Open {
						line.Style(s.Opacity(st.fade(row.Start)))
					}
					line.Children(func() {
						col := 0
						for j := r + 1; j < row.Next && col < len(widths); j = d.Block(j).Next {
							k := col
							col++
							cell := ui.Column().Role(role).Style(s.Width(func() float32 { return display.Get()[k] }), s.NoShrink(true), s.Padding(th.em(th.TableCellPadding[1]), th.em(th.TableCellPadding[0])))
							if k > 0 {
								cell.Style(s.BorderWidth(0, 0, 0, 1), s.BorderColor(th.TableBorder))
							}
							align := s.Start
							switch b.Align[k] {
							case parser.AlignCenter:
								align = s.Center
							case parser.AlignRight:
								align = s.End
							}
							cell.Children(func() { st.paragraph(c, j, cellBase).Style(s.TextAlign(align)) })
						}
					})
				}
			})
		})
	})
}
