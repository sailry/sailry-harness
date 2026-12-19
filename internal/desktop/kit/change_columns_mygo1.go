//go:build mygo1

package kit

import (
	"math"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ChangeColumns keeps additions and deletions aligned across a list and its totals.
type ChangeColumns struct {
	added, removed float32
}

var changeCountStyle = s.Of(s.FontSize(BadgeFont), s.FontFeatures("tnum"), s.SingleLine(true))

// MeasureChangeColumns takes the largest counts displayed in each column.
func MeasureChangeColumns(c *ui.Context, added, removed int) ChangeColumns {
	width := func(sign string, n int) float32 {
		if n <= 0 {
			return 0
		}
		line := c.ShapeText(sign+strconv.Itoa(n), changeCountStyle, 0)
		return float32(math.Ceil(float64(line.Width)))
	}
	return ChangeColumns{added: width("+", added), removed: width("−", removed)}
}

// Draw aligns paired counts and lets a single count reach the trailing edge.
func (cols ChangeColumns) Draw(c *ui.Context, added, removed int) {
	if added <= 0 && removed <= 0 {
		return
	}
	count := func(width float32, sign string, n int, ink func() s.Color) {
		if n <= 0 {
			return
		}
		label := ui.Text(sign+strconv.Itoa(n)).Style(changeCountStyle, s.Shrink(0), s.TextAlign(s.End), s.TextColor(ink))
		if added > 0 && removed > 0 && width > 0 {
			label.Style(s.Width(width))
		}
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Shrink(0)).Children(func() {
		count(cols.added, "+", added, func() s.Color { return theme.Of(c).Success })
		count(cols.removed, "−", removed, func() s.Color { return theme.Of(c).Danger })
	})
}
