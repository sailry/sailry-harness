package conversation

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/firede/limu/diagram"
	"github.com/firede/limu/diagram/pie"
	"github.com/firede/limu/diagram/xychart"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// Data charts of a reply (content/visuals): a Mermaid xychart or pie is
// drawn here from limu's parsed model with MyGo's ui/chart, in the theme,
// with the value of the mark under the pointer. Every other diagram, and a
// chart whose data cannot be drawn, is CrychicUI's picture (visuals.go).
// CrychicUI's chart components are not the painters: they are a fixed look
// over the same ui/chart, and MyGo comes first.

const (
	// chartWidth is the widest a chart is, chartHeight the height of a
	// plot with its axis labels, and chartTall the most a chart of many
	// rows takes, both at the text size 14 (chartScale); pieSize is a
	// pie's box, which holds no text and keeps its size.
	chartWidth  = 560
	chartHeight = 200
	chartTall   = 260
	pieSize     = 180
	// The most a chart draws; more is the diagram's picture.
	maxPoints = 366
	maxSeries = 8
	maxSlices = 12
	// barWidth is the widest a bar is, however few there are.
	barWidth = 40
	// tickRunes, tipRunes and labelRunes are the most characters of a
	// label on an axis, in a tip, and in a legend or read out.
	tickRunes  = 14
	tipRunes   = 20
	labelRunes = 60
)

// series is a row of a chart's values, one per label, NaN where the
// source gives none.
type series struct {
	name   string
	line   bool
	values []float64
}

// dataChart is the checked data of a Mermaid xychart or pie.
type dataChart struct {
	pie    bool
	title  string
	labels []string // the categories, or a pie's slices
	ticks  []string // the labels as an axis shows them
	series []series // a pie has one
	// horizontal runs the categories down and the values across.
	horizontal bool
	// category and value are the axes' titles.
	category, value string
	// lo and hi are the value axis, fixed when the source set them.
	lo, hi float64
	fixed  bool
	// showData adds a pie's values to its legend; total is their sum.
	showData bool
	total    float64
}

// chartOf is the chart of a diagram limu prepared: nil for a diagram that
// is not a data chart, for data limu cannot parse, and for data the
// painters cannot show honestly.
func chartOf(p *diagram.Prepared) *dataChart {
	switch p.Type {
	case diagram.XYChart:
		if m, err := xychart.ParsePrepared(p); err == nil {
			return xyChart(m, p.Config)
		}
	case diagram.Pie:
		if m, err := pie.ParsePrepared(p); err == nil {
			return pieChart(m)
		}
	}
	return nil
}

// xyChart checks an xychart's model. It is not drawn for no series or
// more than maxSeries, no category or more than maxPoints, a value that is
// not finite, no value at all, series of different lengths on a numeric
// axis, or a range past what a float64 holds. A category without a value
// is a gap.
func xyChart(m *xychart.Model, config diagram.Config) *dataChart {
	if m == nil || len(m.Plots) == 0 || len(m.Plots) > maxSeries {
		return nil
	}
	d := &dataChart{title: m.Title, category: clip(m.XAxis.Title, labelRunes), value: clip(m.YAxis.Title, labelRunes)}
	orientation := m.Orientation
	if xy, ok := config["xyChart"].(map[string]any); ok && orientation == "" {
		orientation, _ = xy["chartOrientation"].(string)
	}
	d.horizontal = orientation == "horizontal"
	banded := m.XAxis.Type == "band"
	labels := m.XAxis.Categories
	if !banded {
		labels = nil
		for _, p := range m.Plots {
			if len(p.Data) > len(labels) {
				labels = make([]string, len(p.Data))
				for i, at := range p.Data {
					labels[i] = at.X
					if v, err := strconv.ParseFloat(at.X, 64); err == nil {
						labels[i] = number(v)
					}
				}
			}
		}
	}
	n := len(labels)
	if n == 0 || n > maxPoints {
		return nil
	}
	for _, l := range labels {
		d.labels, d.ticks = append(d.labels, clip(l, labelRunes)), append(d.ticks, clip(l, tickRunes))
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	bars := false
	for _, p := range m.Plots {
		if !banded && len(p.Data) != n {
			return nil
		}
		s := series{name: clip(p.Title, labelRunes), line: p.Type == "line", values: make([]float64, n)}
		for i := range s.values {
			v := math.NaN()
			if i < len(p.Data) {
				v = p.Data[i].Value
			}
			if math.IsInf(v, 0) {
				return nil
			}
			if s.values[i] = v; !math.IsNaN(v) {
				lo, hi = min(lo, v), max(hi, v)
			}
		}
		bars = bars || !s.line
		d.series = append(d.series, s)
	}
	if lo > hi {
		return nil
	}
	if y := m.YAxis; m.HasSetYAxis && y.Min < y.Max && !math.IsInf(y.Min, 0) && !math.IsInf(y.Max, 0) {
		d.lo, d.hi, d.fixed = y.Min, y.Max, true
	} else {
		// Bars are read from zero; a flat line keeps zero in view too.
		if bars || lo == hi {
			lo, hi = min(lo, 0), max(hi, 0)
		}
		if lo == hi {
			hi = 1
		}
		d.lo, d.hi = lo, hi
	}
	if math.IsInf(d.hi-d.lo, 0) {
		return nil
	}
	return d
}

// pieChart checks a pie's model. It is not drawn for no slice or more
// than maxSlices, a value that is negative or not finite, or a sum of
// zero.
func pieChart(m *pie.Model) *dataChart {
	if m == nil || len(m.Sections) == 0 || len(m.Sections) > maxSlices {
		return nil
	}
	d := &dataChart{pie: true, title: m.Title, showData: m.ShowData}
	s := series{values: make([]float64, len(m.Sections))}
	for i, part := range m.Sections {
		if !(part.Value >= 0) || math.IsInf(part.Value, 0) {
			return nil
		}
		d.labels = append(d.labels, clip(part.Label, labelRunes))
		s.values[i] = part.Value
		d.total += part.Value
	}
	if !(d.total > 0) || math.IsInf(d.total, 0) {
		return nil
	}
	d.series = []series{s}
	return d
}

// clip is s on one line within n characters, a longer one cut short with
// an ellipsis.
func clip(s string, n int) string {
	if len(s) > 4*n+64 {
		// Enough bytes for n characters and the spaces between them.
		s = strings.ToValidUTF8(s[:4*n+64], "")
	}
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// number writes a value in full, without the digits a float64 adds.
func number(v float64) string {
	if a := math.Abs(v); a != 0 && (a >= 1e15 || a < 1e-4) {
		return strconv.FormatFloat(v, 'g', 4, 64)
	}
	if v = math.Round(v*1e4) / 1e4; v == 0 {
		v = 0 // no -0
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// axisNumbers writes the ticks of an axis from lo to hi, all in one unit:
// thousands as k, millions as M and billions as B where the axis reaches
// ten thousand, as Count does.
func axisNumbers(lo, hi float64) func(float64) string {
	per, unit := 1.0, ""
	switch reach := max(math.Abs(lo), math.Abs(hi)); {
	case reach >= 1e15:
		return number
	case reach >= 1e9:
		per, unit = 1e9, "B"
	case reach >= 1e6:
		per, unit = 1e6, "M"
	case reach >= 1e4:
		per, unit = 1e3, "k"
	}
	return func(v float64) string {
		if v == 0 {
			return "0"
		}
		return number(v/per) + unit
	}
}

// share is a slice's part of its pie, in percent.
func (d *dataChart) share(i int) string {
	pct := 100 * d.series[0].values[i] / d.total
	digits := 0
	if pct > 0 && pct < 10 {
		digits = 1
	}
	return strings.TrimSuffix(strconv.FormatFloat(pct, 'f', digits, 64), ".0") + "%"
}

// describe tells assistive technology the values at a label, as the tip
// shows them: "W45: 2015", or "W45: Pro 65, Free 54".
func (d *dataChart) describe(i int) string {
	if d.pie {
		return d.labels[i] + ": " + number(d.series[0].values[i]) + " (" + d.share(i) + ")"
	}
	var parts []string
	for _, s := range d.series {
		if v := s.values[i]; !math.IsNaN(v) {
			parts = append(parts, strings.TrimSpace(s.name+" "+number(v)))
		}
	}
	return strings.TrimPrefix(d.labels[i]+": "+strings.Join(parts, ", "), ": ")
}

// Axis and legend labels follow the message size down to the regular UI
// minimum. Scale the plot and its margins together for larger text.
func axisFont(size float32) float32   { return max(kit.RowFont, size-3) }
func legendFont(size float32) float32 { return max(kit.RowFont, size-2) }
func legendRow(size float32) float32  { return size + 6 }
func chartScale(size float32) float32 { return size / 14 }

// textWidth estimates s at the axis font: a full-width character takes
// the font's size and any other a little over half of it. The axis is laid
// out with the real widths; this only decides which labels to leave out.
func textWidth(s string, font float32) float32 {
	var w float32
	for _, r := range s {
		if r >= 0x2E80 {
			w += font
		} else {
			w += font * 0.58
		}
	}
	return w
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
