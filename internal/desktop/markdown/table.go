package markdown

import "github.com/egoist/mygo/ui"

// tableState keeps a table's column widths, which only grow while the
// table is being written, so that its columns do not jump as its cells
// fill.
type tableState struct {
	widths  []float32
	innerW  float32
	laidOut bool
	seen    bool
}

func (st *viewState) tableWidths(c *ui.Context, i int, base spanStyle) (*tableState, []float32) {
	d := st.doc
	th := &st.th
	b := d.Block(i)
	if st.tables == nil {
		st.tables = map[int]*tableState{}
	}
	ts := st.tables[b.Start]
	if ts == nil {
		ts = &tableState{}
		st.tables[b.Start] = ts
	}
	ts.seen = true
	cols := len(b.Align)
	padX := th.em(th.TableCellPadding[0])
	maxW := th.em(th.TableMaxColumn)
	// The widths of the columns, from their cells' text.
	widths := make([]float32, cols)
	if b.Open {
		copy(widths, ts.widths)
	}
	for r := i + 1; r < d.Block(i).Next; r = d.Block(r).Next {
		row := d.Block(r)
		k := 0
		for cell := r + 1; cell < d.Block(r).Next; cell = d.Block(cell).Next {
			if k >= cols {
				break
			}
			s := base
			if row.Header {
				s.weight = th.StrongWeight
			}
			p := st.para(cell, s)
			if !p.measured {
				p.width, p.measured = 0, true
				for _, pc := range p.pieces {
					p.width += measureSpans(c, pc.spans)
				}
			}
			widths[k] = max(widths[k], min(p.width, maxW)+2*padX+1)
			k++
		}
	}
	ts.widths = append(ts.widths[:0], widths...)
	return ts, widths
}

func displayColumns(widths []float32, innerW float32) []float32 {
	cols := len(widths)
	displayWidths := make([]float32, cols)
	copy(displayWidths, widths)
	var totalW float32
	for _, w := range widths {
		totalW += w
	}
	if cols > 0 && innerW > totalW {
		extra := innerW - totalW
		var sum float32
		for k := range displayWidths {
			if totalW > 0 {
				displayWidths[k] += extra * (widths[k] / totalW)
			} else {
				displayWidths[k] = innerW / float32(cols)
			}
			sum += displayWidths[k]
		}
		displayWidths[cols-1] += innerW - sum
	}
	return displayWidths
}
