package host

import (
	"math"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

// readout is what a chart's tip tells of the sample under the pointer: the
// samples the series were taken from, for their times, how a value is
// written, and the room the widest value takes, so the tip keeps its width
// as the values change.
type readout struct {
	history []Point
	text    func(v float64) string
	width   float32
}

// percents reads a utilization chart's values as its legend writes them:
// 12.5%.
func percents(history []Point) readout {
	return readout{history, func(v float64) string { return orDash(Percent(v)) }, 56}
}

// rates reads a transfer chart's values as its figures write them:
// 512.0 KiB/s.
func rates(c *ui.Context, history []Point) readout {
	return readout{history, func(v float64) string { return rate(c, v) }, 104}
}

// sizes reads the values of a chart of a share of total bytes as sizes:
// 8.0 GiB.
func sizes(history []Point, total uint64) readout {
	return readout{history, func(v float64) string { return orDash(Bytes(v / 100 * float64(total))) }, 80}
}

// fractions places n values evenly along a plot whose last value is at its
// right edge and which holds HistoryLimit of them: a short history starts
// part way along, as it fills.
func fractions(n int) []float32 {
	xs := make([]float32, n)
	for i := range xs {
		xs[i] = 1 - float32(n-1-i)/float32(HistoryLimit-1)
	}
	return xs
}

// heights maps values onto a plot from 0 to top; NaN stays NaN.
func heights(values []float64, top float64) []float32 {
	ys := make([]float32, len(values))
	for i, v := range values {
		if math.IsNaN(v) || top <= 0 {
			ys[i] = float32(math.NaN())
			continue
		}
		ys[i] = float32(min(max(v/top, 0), 1))
	}
	return ys
}

// percentTicks are a utilization chart's left ticks: every quarter.
func percentTicks() []chart.Tick {
	scale := chart.NewLinear(0, 100)
	var ticks []chart.Tick
	for _, v := range []float64{0, 25, 50, 75, 100} {
		ticks = append(ticks, chart.Tick{At: scale.At(v), Value: v, Label: strconv.Itoa(int(v)) + "%"})
	}
	return ticks
}

// rateTicks are a transfer chart's left ticks: none, half and the top, as
// rates.
func rateTicks(top float64) []chart.Tick {
	var ticks []chart.Tick
	for _, f := range []float64{0, 0.5, 1} {
		ticks = append(ticks, chart.Tick{At: float32(f), Value: top * f, Label: Bytes(top*f) + "/s"})
	}
	return ticks
}

// clockTicks are a chart's bottom ticks: up to count of the history's
// times, evenly apart, the last at the right edge.
func clockTicks(history []Point, count int) []chart.Tick {
	if len(history) == 0 || count < 2 {
		return nil
	}
	xs := fractions(len(history))
	var ticks []chart.Tick
	last := -1
	for i := range count {
		at := (len(history) - 1) * i / (count - 1)
		if at == last {
			continue
		}
		last = at
		ticks = append(ticks, chart.Tick{At: xs[at], Label: Clock(history[at].At)})
	}
	return ticks
}

// ceiling is a transfer chart's top: the largest value, at least 1 KiB,
// rounded up to a power of two so the axis does not move with every
// sample.
func ceiling(all ...[]float64) float64 {
	top := 1024.0
	for _, values := range all {
		for _, v := range values {
			if !math.IsNaN(v) {
				top = max(top, v)
			}
		}
	}
	return math.Pow(2, math.Ceil(math.Log2(top)))
}
