package markdown

import "github.com/egoist/mygo/ui"

// tableState keeps a table's column widths, which only grow while the
// table is being written, so that its columns do not jump as its cells
// fill.
type tableState struct {
	widths []float32
	seen   bool
	serial uint64
}

// A row owns its layout. Updating a single cell or fading a newly added
// row must leave all selectable text elements mounted.
type tableRow struct {
	index, number, next int
	header              bool
	opacity             *ui.Signal[float32]
	cells               []*ui.Signal[uint64]
}

func (st *viewState) tableRows(c *ui.Context, i int, base spanStyle, previous []*tableRow) ([]*tableRow, []float32) {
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
	rows := make([]*tableRow, 0, len(previous))
	for r := i + 1; r < d.Block(i).Next; r = d.Block(r).Next {
		row := d.Block(r)
		var item *tableRow
		if len(rows) < len(previous) {
			item = previous[len(rows)]
		}
		if item == nil || item.index != r || item.next != row.Next || item.header != row.Header {
			item = &tableRow{index: r, number: len(rows), next: row.Next, header: row.Header,
				opacity: ui.NewSignal(float32(1)).OwnedWrite(), cells: make([]*ui.Signal[uint64], cols)}
		}
		opacity := float32(1)
		if st.fade != nil && b.Open {
			opacity = st.fade(row.Start)
		}
		if item.opacity.Peek() != opacity {
			item.opacity.Set(opacity)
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
			// Zero identifies an empty cell, even if the parser recreates
			// its block on every append.
			if item.cells[k] == nil {
				item.cells[k] = ui.NewSignal(p.measurement).OwnedWrite()
			} else if item.cells[k].Peek() != p.measurement {
				item.cells[k].Set(p.measurement)
			}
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
