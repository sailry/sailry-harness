package host

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The monitor's charts are MyGo's ui/chart: its Plot with the axes, its
// Line, Area and Sector paths painted in the plot's Draw, and its RuleX and
// Point marks at the sample under the pointer. Kit has no chart, and
// CrychicUI's take no live series with gaps for missing samples (NaN panics).

// tones are the monitor's series colours, from the theme's status and chart
// colours (the reference's Tones). The upload is the chart violet, where
// the reference draws it in the download's blue.
type tones struct {
	cpu, gpu, memory, cache   style.Color
	swap                      style.Color
	download, upload          style.Color
	write, read               style.Color
	track, grid               style.Color
	warning, danger, positive style.Color
}

func tonesOf(p *theme.Palette) tones {
	return tones{
		cpu: p.Success, gpu: p.Chart[1], memory: p.Warning, cache: p.Warning.Alpha(0.5), swap: p.MutedForeground.Alpha(0.5),
		download: p.Chart[1], upload: p.Chart[3], write: p.Warning, read: p.Success,
		track: p.MutedForeground.Alpha(0.16), grid: p.Border,
		warning: p.Warning, danger: p.Danger, positive: p.Success,
	}
}

// load is a load's colour: the series' own, the warning from 80%.
func (t tones) load(percent float64, own style.Color) style.Color {
	if percent >= 80 {
		return t.warning
	}
	return own
}

// capacity is a volume's colour by how full it is: the warning from 70%,
// the danger from 85%.
func (t tones) capacity(percent float64) style.Color {
	switch {
	case percent >= 85:
		return t.danger
	case percent >= 70:
		return t.warning
	}
	return t.positive
}

// series is one line of a chart: its values, oldest first, NaN where a
// sample had none, its colour, and the name the chart's tip gives it.
type series struct {
	values []float64
	color  style.Color
	name   string
}

// plot is a single snapshot shared by the axes, paint and hover bindings.
type plot struct {
	top          float64
	left, bottom []chart.Tick
	read         readout
	all          []series
}

// areaChart keeps the native plot and its pointer target mounted across
// samples. Only changed axes are laid out again; the area repaints in place.
func areaChart(c *ui.Context, height float32, label string, source func() plot) {
	data := ui.NewMemoFunc(source, nil)
	font := style.Of(style.FontSize(kit.RowFont), style.Font("monospace"), style.NoWrap(true))
	axes := chart.Axes{Gap: 6, Ticks: func(side chart.Side) []chart.Tick {
		switch side {
		case chart.Left:
			return data.Get().left
		case chart.Bottom:
			return data.Get().bottom
		}
		return nil
	}, Label: func(_ chart.Side, tick chart.Tick) {
		ui.Text(tick.Label).Style(font, style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
	}}
	// The last timestamp is centered on the plot's right edge.
	ui.Themed(func() *ui.Theme {
		look := *c.Theme()
		look.TooltipDelay = -1
		return &look
	}).Key("chart").Style(style.Background(style.Transparent), style.Width(style.Fill), style.Height(height), style.PaddingEnd(func() float32 {
		bottom := data.Get().bottom
		if len(bottom) == 0 {
			return 0
		}
		return c.ShapeText(bottom[len(bottom)-1].Label, font, 0).Width / 2
	})).Children(func() {
		chart.Plot(axes, func(area ui.Element) {
			area.Label(label).Draw(func(pt *ui.Painter, r ui.Rect) {
				snapshot := data.Peek()
				left, top, all := snapshot.left, snapshot.top, snapshot.all
				t := tonesOf(theme.Of(c))
				for _, tick := range left {
					y := chart.Y(r, tick.At)
					pt.Line(r.X, y, r.X+r.W, y, 1, t.grid)
				}
				if len(left) == 0 {
					pt.Line(r.X, r.Y+r.H, r.X+r.W, r.Y+r.H, 1, t.grid)
				}
				for _, s := range all {
					xs, ys := fractions(len(s.values)), heights(s.values, top)
					pt.FillPath(chart.Area(r, xs, nil, ys, chart.CurveMonotone), s.color.Alpha(0.12))
					pt.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 1.5, s.color)
				}
			})
			ui.Effect(func() { data.Get(); area.Repaint() })
			hover(c, area, label, data)
		}).Style(style.Size(style.Fill))
	})
}

// Follow a resting pointer, not the index of a sample that moves with time.
func hover(c *ui.Context, area ui.Element, label string, data *ui.Memo[plot]) {
	pointer := ui.NewSignal(float32(-1))
	area.OnPointerMove(func(x, _ float32) { pointer.Set(x) }).OnHover(func(over bool) {
		if !over {
			pointer.Set(-1)
		}
	})
	size := area.Size()
	nearest := ui.NewMemo(func() int {
		x := pointer.Get()
		if x < 0 {
			return -1
		}
		w := size.Get().Width
		if w <= 0 || kit.TipsHidden(c) {
			return -1
		}
		return chart.Nearest(fractions(len(data.Get().read.history)), x/w)
	})
	ui.Dynamic(func() {
		at := nearest.Get()
		if at < 0 {
			return
		}
		snapshot := data.Get()
		x := fractions(len(snapshot.read.history))[at]
		chart.RuleX(x, 1).Key("guide").Style(style.Background(theme.Of(c).MutedForeground.Alpha(.5))).PassThrough(true)
		for i, s := range snapshot.all {
			if at >= len(s.values) {
				continue
			}
			if y := heights(s.values[at:at+1], snapshot.top)[0]; !math.IsNaN(float64(y)) {
				chart.Point(x, y, 6, 6).Key(i).Style(style.Radius(3), style.Background(s.color)).PassThrough(true)
			}
		}
	})
	// Attached popup panels claim their entire bounds even when their content
	// ignores input. A native tooltip lets the pointer reach the plot below.
	area.TooltipPlacement(ui.Placement{Side: ui.SideRight, Align: style.Center, Offset: 8}).TooltipFollowsPointer(style.Horizontal)
	ui.TooltipBase(area, label, func(tip ui.Element) {
		kit.Anchored(tip, area, kit.TipLayer)
		kit.Floating(c, tip).Style(style.Radius(func() float32 { return theme.Of(c).Radius }), style.Padding(6, 10), style.Gap(4)).Hidden(func() bool { return nearest.Get() < 0 })
		ui.Dynamic(func() {
			p := theme.Of(c)
			at := nearest.Get()
			if at < 0 {
				return
			}
			snapshot := data.Get()
			all, read := snapshot.all, snapshot.read
			ui.Text(Clock(read.history[at].At)).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.TextColor(p.MutedForeground))
			for i, s := range all {
				if at >= len(s.values) {
					continue
				}
				ui.Row().Key(i).Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					tick(c, s.color)
					ui.Text(s.name).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Grow(1), style.TextColor(p.MutedForeground))
					ui.Text(read.text(s.values[at])).Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.SingleLine(true), style.MinWidth(read.width), style.TextAlign(style.End))
				})
			}
		})
	})
}

// sparkline is a small line of values from 0 to top, without axes or a
// tip: the processes' loads, which the reference does not read on hover
// either.
func sparkline(c *ui.Context, values []float64, top float64, color style.Color, w, h float32) ui.Element {
	return ui.Box().Style(style.Width(w), style.Height(h), style.Shrink(0)).Draw(func(pt *ui.Painter, r ui.Rect) {
		xs, ys := fractions(len(values)), heights(values, top)
		pt.FillPath(chart.Area(r, xs, nil, ys, chart.CurveLinear), color.Alpha(0.12))
		pt.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), 1, color)
	})
}

// arc is a part of a ring: its share of the circle from 0 to 1, and its
// colour.
type arc struct {
	share float64
	color style.Color
}

// ring is a donut size across and width thick: the arcs in order from
// twelve o'clock over a track. center builds what stands in its middle, nil
// for nothing.
func ring(c *ui.Context, size, width float32, track style.Color, label string, center func(), arcs ...arc) ui.Element {
	return ui.Box().Style(style.Size(size), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center)).Label(label).Draw(func(pt *ui.Painter, r ui.Rect) {
		drawRing(pt, r, size/2, width, track, arcs)
	}).Children(func() {
		if center != nil {
			center()
		}
	})
}

func drawRing(pt *ui.Painter, r ui.Rect, outer, width float32, track style.Color, arcs []arc) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	pt.FillPath(chart.Sector(cx, cy, outer-width, outer, chart.Slice{Start: 0, End: 2 * math.Pi}), track)
	at := 0.0
	for _, a := range arcs {
		share := min(max(a.share, 0), 1-at)
		if share <= 0 || math.IsNaN(share) {
			continue
		}
		pt.FillPath(chart.Sector(cx, cy, outer-width, outer, chart.Slice{Start: 2 * math.Pi * at, End: 2 * math.Pi * (at + share)}), a.color)
		at += share
	}
}

// rings are concentric rings size across, each width thick and gap apart,
// outermost first: the load averages against the processors.
func rings(c *ui.Context, size, width, gap float32, track style.Color, label string, arcs ...arc) ui.Element {
	return ui.Box().Style(style.Size(size), style.Shrink(0)).Label(label).Draw(func(pt *ui.Painter, r ui.Rect) {
		outer := size / 2
		for _, a := range arcs {
			drawRing(pt, r, outer, width, track, []arc{a})
			outer -= width + gap
		}
	})
}
