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
	serial  uint64
}

// Each measured cell receives a new serial after its paragraph changes. The
// newest serial in a row therefore changes even for a late link resolution or
// the last opaque frame. Empty cells need no serial: the parser can recreate
// them with fresh revisions on every append.
type tableRow struct {
	index, number, next int
	populated           int
	header              bool
	opacity             float32
	measurement         uint64
}

func (st *viewState) tableRows(c *ui.Context, i int, base spanStyle) ([]tableRow, []float32) {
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
	var rows []tableRow
	for r := i + 1; r < d.Block(i).Next; r = d.Block(r).Next {
		row := d.Block(r)
		item := tableRow{index: r, number: len(rows), next: row.Next, header: row.Header, opacity: 1}
		if st.fade != nil && b.Open {
			item.opacity = st.fade(row.Start)
		}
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
			if p.measurement == 0 && len(p.pieces) > 0 {
				ts.serial++
				p.measurement = ts.serial
				for _, pc := range p.pieces {
					p.width += measureSpans(c, pc.spans)
				}
			}
			// Clearing an earlier cell can leave the row's newest serial unchanged.
			if len(p.pieces) != 0 {
				item.populated++
			}
			item.measurement = max(item.measurement, p.measurement)
			widths[k] = max(widths[k], min(p.width, maxW)+2*padX+1)
			k++
		}
		rows = append(rows, item)
	}
	ts.widths = append(ts.widths[:0], widths...)
	return rows, widths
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
