//go:build !mygo1

package kit

import (
	"math"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ChangeColumns keeps additions and deletions aligned across a list and its totals.
type ChangeColumns struct {
	added, removed float32
}

// MeasureChangeColumns takes the largest counts displayed in each column.
func MeasureChangeColumns(c *ui.Context, added, removed int) ChangeColumns {
	width := func(sign string, n int) float32 {
		if n <= 0 {
			return 0
		}
		w, _ := c.MeasureText(0, ui.Span{Text: sign + strconv.Itoa(n), Size: BadgeFont, Features: "tnum"})
		return float32(math.Ceil(float64(w)))
	}
	return ChangeColumns{added: width("+", added), removed: width("−", removed)}
}

// Draw aligns paired counts and lets a single count reach the trailing edge.
func (cols ChangeColumns) Draw(c *ui.Context, added, removed int) {
	if added <= 0 && removed <= 0 {
		return
	}
	p := theme.Of(c)
	count := func(width float32, sign string, n int, ink ui.Color) {
		if n <= 0 {
			return
		}
		label := ui.Text(c, sign+strconv.Itoa(n)).FontSize(BadgeFont).FontFeatures("tnum").SingleLine().
			Shrink(0).TextAlign(ui.End).TextColor(ink)
		if added > 0 && removed > 0 && width > 0 {
			label.Width(width)
		}
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		count(cols.added, "+", added, p.Success)
		count(cols.removed, "−", removed, p.Danger)
	})
}
