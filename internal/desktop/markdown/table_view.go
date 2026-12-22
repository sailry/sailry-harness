package markdown

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// Keep the scroll frame and the rows outside the binding that measures them.
func (st *viewState) streamTable(c *ui.Context, r *blockRow, base spanStyle) {
	rows := ui.NewSignalFunc([]tableRow(nil), slices.Equal).OwnedWrite()
	widths := ui.NewSignalFunc([]float32(nil), slices.Equal).OwnedWrite()
	ui.Effect(func() {
		r.frame.Get()
		items, w := st.tableRows(c, r.index, base)
		widths.Set(w)
		rows.Set(items)
	})
	st.tableGrid(c, r.align, widths.Get, rows)
}

func (st *viewState) table(c *ui.Context, i int, base spanStyle) {
	items, widths := st.tableRows(c, i, base)
	st.tableGrid(c, st.doc.Block(i).Align, func() []float32 { return widths }, ui.NewSignalFunc(items, slices.Equal))
}

// Publish the available width during layout. Element.Size reports it after
// paint, so a fresh table would wrap at its intrinsic width for one frame
// and move every preceding message in a bottom-anchored transcript.
type tableViewport struct{ width *ui.Signal[float32] }

func (tableViewport) ContentSize() (float32, float32) { return 0, 0 }
func (v tableViewport) Place(w, _ float32)            { v.width.Set(w) }

func (st *viewState) tableGrid(c *ui.Context, align []parser.Align, widths func() []float32, rows *ui.Signal[[]tableRow]) {
	th := &st.th
	frame := ui.Column().Style(s.MinWidth(0), s.BorderWidth(1), s.BorderColor(th.TableBorder), s.Radius(th.TableRadius), s.Overflow(s.Clip))
	width := ui.NewSignal(float32(0))
	display := ui.NewMemoFunc(func() []float32 { return displayColumns(widths(), width.Get()) }, slices.Equal)
	frame.Children(func() {
		ui.Box().Style(s.Height(0)).Placer(tableViewport{width})
		ui.Column().Style(s.MinWidth(0), s.Overflow(s.ScrollX), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.NoShrink(true)).Role(ui.RoleTable).Children(func() {
				ui.For(rows, func(row tableRow) int { return row.index }, func(row tableRow) {
					line := ui.Row().Role(ui.RoleRow).Style(s.Align(s.Stretch), s.Opacity(row.opacity))
					role := ui.RoleCell
					if row.header {
						role = ui.RoleColumnHeader
						line.Style(s.Background(th.TableHeader))
					} else if row.number%2 == 1 && th.TableStripe.A > 0 {
						line.Style(s.Background(th.TableStripe))
					}
					if row.number > 0 {
						line.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(th.TableBorder))
					}
					line.Children(func() {
						for k, a := range align {
							j := row.index + 1 + k
							if j >= row.next {
								break
							}
							cell := ui.Column().Role(role).Style(s.Width(func() float32 { return display.Get()[k] }), s.NoShrink(true), s.Padding(th.em(th.TableCellPadding[1]), th.em(th.TableCellPadding[0])))
							if k > 0 {
								cell.Style(s.BorderWidth(0, 0, 0, 1), s.BorderColor(th.TableBorder))
							}
							justify := s.Start
							switch a {
							case parser.AlignCenter:
								justify = s.Center
							case parser.AlignRight:
								justify = s.End
							}
							// Use exactly the runs measured for this row, including a
							// healed or fading cell which para would otherwise rebuild.
							cell.Children(func() {
								render := func() { st.renderParagraph(c, j, &st.paras[j].p).Style(s.TextAlign(justify)) }
								if st.o.LinkInteractive != nil && !st.paras[j].p.dataOnly() {
									ui.Dynamic(render)
								} else {
									render()
								}
							})
						}
					})
				})
			})
		})
	})
}
