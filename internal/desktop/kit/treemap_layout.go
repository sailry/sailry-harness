package kit

import (
	"cmp"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// TreemapItem is one tile: its value sizes it, Detail is the value as its
// owner writes it (a size, a count) under the label.
type TreemapItem struct {
	ID, Label, Detail string
	Value             float64
}

// TreemapGroup is a category of tiles sharing a color, named with its total
// in the legend.
type TreemapGroup struct {
	ID, Label, Detail string
	Items             []TreemapItem
}

// TreemapOptions size the map; a zero Height is 280 DIP.
type TreemapOptions struct {
	Height float32
}

const (
	treemapGap      = 6
	treemapLabelW   = 56
	treemapLabelH   = 40
	treemapDetailH  = 56
	treemapDuration = 320 * time.Millisecond
)

func joinDetail(value, group string) string {
	if value == "" {
		return group
	}
	return value + " · " + group
}

func inflate(r ui.Rect, d float32) ui.Rect {
	return ui.Rect{X: r.X - d, Y: r.Y - d, W: max(0, r.W+2*d), H: max(0, r.H+2*d)}
}

// squarify divides r among values in proportion, as Bruls, Huizing and van
// Wijk's squarified treemap does: the largest first, each row of tiles laid
// along the shorter side while adding a tile keeps the row's worst aspect
// ratio from growing. The rectangles come back in the values' order; a
// value of zero or less gets an empty one.
func squarify(values []float64, r ui.Rect) []ui.Rect {
	out := make([]ui.Rect, len(values))
	order := make([]int, 0, len(values))
	total := 0.0
	for i, v := range values {
		if v > 0 {
			order = append(order, i)
			total += v
		}
	}
	if total <= 0 || r.W <= 0 || r.H <= 0 {
		return out
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(values[b], values[a]) })
	scale := float64(r.W) * float64(r.H) / total
	area := func(i int) float64 { return values[i] * scale }
	worst := func(row []int, side float64) float64 {
		sum, lo, hi := 0.0, area(row[0]), area(row[0])
		for _, i := range row {
			a := area(i)
			sum += a
			lo, hi = min(lo, a), max(hi, a)
		}
		s2, sum2 := side*side, sum*sum
		return max(s2*hi/sum2, sum2/(s2*lo))
	}
	free := r
	place := func(row []int) {
		sum := 0.0
		for _, i := range row {
			sum += area(i)
		}
		if free.W >= free.H {
			// A column at the left, as wide as the row's area needs.
			width := float32(sum / float64(free.H))
			y := free.Y
			for _, i := range row {
				h := float32(area(i) / float64(width))
				out[i] = ui.Rect{X: free.X, Y: y, W: width, H: h}
				y += h
			}
			free.X, free.W = free.X+width, max(0, free.W-width)
		} else {
			height := float32(sum / float64(free.W))
			x := free.X
			for _, i := range row {
				w := float32(area(i) / float64(height))
				out[i] = ui.Rect{X: x, Y: free.Y, W: w, H: height}
				x += w
			}
			free.Y, free.H = free.Y+height, max(0, free.H-height)
		}
	}
	var row []int
	for _, i := range order {
		side := float64(min(free.W, free.H))
		if len(row) == 0 || worst(append(row, i), side) <= worst(row, side) {
			row = append(row, i)
			continue
		}
		place(row)
		row = []int{i}
	}
	if len(row) > 0 {
		place(row)
	}
	return out
}
