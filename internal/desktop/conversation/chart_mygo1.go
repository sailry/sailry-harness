//go:build mygo1

package conversation

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	mc "github.com/egoist/mygo/ui/chart"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// seriesColor is the color of the i-th series or slice: the theme's chart
// colors in its series order.
func seriesColor(p *theme.Palette, i int) style.Color { return p.Series(i) }

// choose keeps keyboard focus on the plot. A resting pointer must not
// override keyboard navigation until the pointer actually moves.
func choose(c *ui.Context, e ui.Element, n int, under func(x, y float32) int, describe func(i int) string) *ui.Signal[int] {
	at := ui.NewSignal(-1)
	over := false
	var last ui.Point
	e.Focusable().Value(func() string {
		if i := at.Get(); i >= 0 {
			return describe(i)
		}
		return ""
	})
	e.OnPointerMove(func(x, y float32) {
		pos := ui.Point{X: x, Y: y}
		if !over || last != pos {
			at.Set(under(x, y))
		}
		last, over = pos, true
	}).OnHover(func(in bool) {
		if !in {
			over = false
			at.Set(-1)
		}
	}).OnFocus(func(focused bool) {
		if !focused && !over {
			at.Set(-1)
		}
	})
	e.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		old := at.Peek()
		next := old
		switch k.Key {
		case ui.KeyRight, ui.KeyDown:
			next++
		case ui.KeyLeft, ui.KeyUp:
			if old < 0 {
				next = n - 1
			} else {
				next--
			}
		case ui.KeyHome:
			next = 0
		case ui.KeyEnd:
			next = n - 1
		case ui.KeyEscape:
			at.Set(-1)
			return old >= 0
		default:
			return false
		}
		next = max(0, min(n-1, next))
		if next != old {
			at.Set(next)
			c.Announce(describe(next))
		}
		return true
	})
	ui.Watch(at.Get, func(_, _ int) { e.Repaint() })
	return at
}

// tip builds the value of the picked mark on Kit's floating surface, in
// the plot: the pointer goes through it.
func tip(c *ui.Context, margin [4]float32, build func()) {
	p := theme.Of(c)
	box := ui.Column().Key("tip").Style(style.Shrink(0), style.Margin(margin[0], margin[1:]...), style.Padding(4, 8), style.Gap(2)).IgnoreInput(true)
	kit.Floating(c, box).Style(style.Radius(p.Radius)).Children(build)
}

// tipLine is a line of a tip: a swatch for one of several series, the
// muted name, cut short, and the value. A tip is as wide as its lines.
func tipLine(c *ui.Context, swatch *style.Color, name, value string) {
	p := theme.Of(c)
	ui.Row().Style(style.Gap(6), style.Shrink(0), style.Align(style.Center)).Children(func() {
		if swatch != nil {
			ui.Box().Style(style.Size(8), style.Shrink(0), style.Radius(2), style.Background(*swatch))
		}
		if name = clip(name, tipRunes); name != "" {
			ui.Text(name).Style(style.FontSize(kit.CaptionFont), style.NoWrap(true), style.Shrink(0), style.TextColor(p.MutedForeground))
		}
		if value != "" {
			ui.Text(value).Style(style.FontSize(kit.CaptionFont), style.NoWrap(true), style.Shrink(0))
		}
	})
}

// build draws the chart at most chartWidth wide in a reply of width
// (none before the first layout), named name for assistive technology.
func (d *dataChart) build(c *ui.Context, name string, width float32) {
	ui.Dynamic(func() {
		if d.pie {
			d.buildPie(c, name)
			return
		}
		d.buildXY(c, name, width)
	})
}

// buildXY is an xychart: bars side by side per category and lines over
// them on one value axis, light grid lines at its ticks, small muted axis
// labels (categories that would overlap are left out), the source's axis
// titles, and a legend of the named series when there are several.
func (d *dataChart) buildXY(c *ui.Context, name string, width float32) {
	p := theme.Of(c)
	n := len(d.labels)
	if width <= 0 || width > chartWidth {
		width = chartWidth
	}
	size := kit.MessageTextSize(c)
	font, k := axisFont(size), chartScale(size)
	height := float32(chartHeight)
	if d.horizontal {
		height = min(max(float32(n)*24+28, 120), chartTall)
	}
	height *= k
	bars := 0
	for _, s := range d.series {
		if !s.line {
			bars++
		}
	}
	// Once laid out, follow the actual column width. Changing tick density
	// must not replace the plot, its keyboard focus or the selected mark.
	chart := ui.Column().Key("chart").Style(style.Width(style.Fill), style.MaxWidth(chartWidth), style.MinWidth(0), style.Gap(4))
	bounds := chart.Size()
	step := ui.NewMemo(func() float32 {
		if d.horizontal {
			return (height - 24*k) / float32(n)
		}
		w := bounds.Get().Width
		if w <= 0 {
			w = width
		}
		return max(1, w-48*k) / float32(n)
	})
	room := float32(0)
	if d.horizontal {
		room = font + 4
	} else {
		for _, label := range d.ticks {
			room = max(room, textWidth(label, font)+10)
		}
	}
	band := ui.NewMemoFunc(func() mc.Band {
		b := mc.NewBand(d.labels...)
		switch {
		case bars > 0 && step.Get() >= 6:
			return b.Padding(.3, .15)
		case bars > 0 && step.Get() >= 3:
			return b.Padding(.15, .1)
		}
		return b
	}, func(a, b mc.Band) bool { return a.Inner == b.Inner && a.Outer == b.Outer })
	scale := mc.NewLinear(d.lo, d.hi)
	if !d.fixed {
		scale = scale.Nice(4)
	}
	scale.Format = axisNumbers(scale.Lo, scale.Hi)
	values := scale.Ticks(4)
	valueSide, categorySide := mc.Left, mc.Bottom
	above, below := d.value, d.category
	if d.horizontal {
		valueSide, categorySide = mc.Bottom, mc.Left
		above, below = below, above
	}
	axes := mc.Axes{Gap: 6}
	axes.Ticks = func(side mc.Side) []mc.Tick {
		if side == valueSide {
			return values
		}
		if side != categorySide {
			return nil
		}
		every := max(1, int(math.Ceil(float64(room/step.Get()))))
		bins := band.Get()
		var categories []mc.Tick
		for i := 0; i < n; i += every {
			at := bins.At(i)
			if d.horizontal {
				at = 1 - at
			}
			categories = append(categories, mc.Tick{At: at, Value: float64(i), Label: d.ticks[i]})
		}
		return categories
	}
	axes.Label = func(_ mc.Side, t mc.Tick) {
		ui.Text(t.Label).Style(style.NoWrap(true), style.FontSize(font), style.TextColor(p.MutedForeground))
	}
	title := func(s string) ui.Element {
		return ui.Text(s).Style(style.FontSize(font), style.SingleLine(true), style.MinWidth(0), style.TextColor(p.MutedForeground))
	}
	chart.Children(func() {
		if above != "" {
			title(above)
		}
		mc.Plot(axes, func(area ui.Element) {
			area.Role(ui.RoleImage).Label(name)
			hot := choose(c, area, n, func(x, y float32) int {
				b := area.Bounds()
				bins := band.Peek()
				at, best := x/max(b.W, 1), 0
				if d.horizontal {
					at = y / max(b.H, 1)
				}
				for i := range n {
					if abs32(bins.At(i)-at) < abs32(bins.At(best)-at) {
						best = i
					}
				}
				return best
			}, d.describe)
			area.Draw(func(pt *ui.Painter, r ui.Rect) { d.paint(pt, r, p, band.Peek(), scale, values, bars, hot.Peek()) })
			ui.Dynamic(func() {
				if i := hot.Get(); i >= 0 {
					d.tipXY(c, area, band.Get(), scale, i)
				}
			})
		}).Style(style.Width(style.Fill), style.Height(height))
		if below != "" {
			title(below).Style(style.AlignSelf(style.Center))
		}
		d.legend(c)
	})
}

// paint draws an xychart's plot in r: the grid, the picked category's
// band (bars) or rule (lines), the bars and the lines with their points.
func (d *dataChart) paint(pt *ui.Painter, r ui.Rect, p *theme.Palette, band mc.Band, scale mc.Linear, ticks []mc.Tick, bars, hot int) {
	// at is the point k along the categories and f up the values.
	at := func(k, f float32) (x, y float32) {
		if d.horizontal {
			return r.X + f*r.W, r.Y + k*r.H
		}
		return r.X + k*r.W, r.Y + (1-f)*r.H
	}
	// span is the box between two such points.
	span := func(k0, f0, k1, f1 float32) ui.Rect {
		x0, y0 := at(k0, f0)
		x1, y1 := at(k1, f1)
		return ui.Rect{X: min(x0, x1), Y: min(y0, y1), W: abs32(x1 - x0), H: abs32(y1 - y0)}
	}
	unit := func(f float32) float32 { return min(max(f, 0), 1) }
	// wide is a bar along the categories: its share of the band, at most
	// barWidth, the bars of a category together in the middle of the band.
	extent := r.W
	if d.horizontal {
		extent = r.H
	}
	wide := float32(0)
	if bars > 0 {
		wide = min(band.Width()/float32(bars), barWidth/max(extent, 1))
	}
	for _, t := range ticks {
		x0, y0 := at(0, t.At)
		x1, y1 := at(1, t.At)
		pt.Line(x0, y0, x1, y1, 1, p.Border)
	}
	if hot >= 0 {
		if b := band.Band(hot); bars > 0 {
			// Around the bars: half the room between bands, at most 10 DIPs.
			half := wide*float32(bars)/2 + min(band.Width()*band.Inner/(2*(1-band.Inner)), 10/max(extent, 1))
			pt.Fill(span(b.Mid()-half, 0, b.Mid()+half, 1), p.Hover, 4)
		} else {
			x0, y0 := at(b.Mid(), 0)
			x1, y1 := at(b.Mid(), 1)
			pt.Line(x0, y0, x1, y1, 1, p.MutedForeground.Alpha(0.5))
		}
	}
	// Marks past a range the source set stop at the plot's edge, with
	// room for a point on it.
	pt.Clip(ui.Rect{X: r.X - 5, Y: r.Y - 5, W: r.W + 10, H: r.H + 10}, 0, func() {
		base := unit(scale.At(min(max(0, scale.Lo), scale.Hi)))
		k := 0
		for s, sr := range d.series {
			if sr.line {
				continue
			}
			ink := seriesColor(p, s)
			for i, v := range sr.values {
				if math.IsNaN(v) {
					continue
				}
				lo := band.Band(i).Mid() - wide*float32(bars)/2
				box := span(lo+wide*float32(k), base, lo+wide*float32(k+1), unit(scale.At(v)))
				col := ink
				if hot >= 0 && hot != i {
					col = ink.Alpha(0.45)
				}
				pt.Fill(box, col, min(2, box.W/2, box.H/2))
			}
			k++
		}
		ground := kit.Opaque(p.Background)
		for s, sr := range d.series {
			if !sr.line {
				continue
			}
			ink := seriesColor(p, s)
			var path ui.Path
			drawn, down := false, false
			for i, v := range sr.values {
				if math.IsNaN(v) {
					down = false
					continue
				}
				if x, y := at(band.At(i), scale.At(v)); down {
					path.LineTo(x, y)
					drawn = true
				} else {
					path.MoveTo(x, y)
				}
				down = true
			}
			if drawn {
				pt.StrokePath(&path, 2, ink)
			}
			last := len(sr.values) - 1
			for i, v := range sr.values {
				if math.IsNaN(v) {
					continue
				}
				// Few points show each; of many, the picked one and one
				// with no neighbor, which has no line.
				alone := (i == 0 || math.IsNaN(sr.values[i-1])) && (i == last || math.IsNaN(sr.values[i+1]))
				size := float32(6)
				switch {
				case i == hot:
					size = 8
				case last >= 24 && !alone:
					continue
				}
				x, y := at(band.At(i), scale.At(v))
				dot := func(size float32, c style.Color) {
					pt.Fill(ui.Rect{X: x - size/2, Y: y - size/2, W: size, H: size}, c, size/2)
				}
				dot(size+3, ground)
				dot(size, ink)
			}
		}
	})
}

// tipXY shows the picked category's values inside the plot: over the mark
// of a single series, after the end of a horizontal bar, and beside the
// category, clear of its marks, for several series.
func (d *dataChart) tipXY(c *ui.Context, area ui.Element, band mc.Band, scale mc.Linear, i int) {
	p := theme.Of(c)
	top, rows := float32(0), 0
	for _, s := range d.series {
		if v := s.values[i]; !math.IsNaN(v) {
			top = max(top, min(max(scale.At(v), 0), 1))
			rows++
		}
	}
	if rows == 0 {
		return
	}
	content := func() {
		if len(d.series) == 1 {
			tipLine(c, nil, d.labels[i], number(d.series[0].values[i]))
			return
		}
		if d.labels[i] != "" {
			tipLine(c, nil, d.labels[i], "")
		}
		for s, sr := range d.series {
			if v := sr.values[i]; !math.IsNaN(v) {
				ink := seriesColor(p, s)
				tipLine(c, &ink, sr.name, number(v))
			}
		}
	}
	k := band.At(i)
	if d.horizontal {
		// After the longest bar's end, within the plot's height; where
		// the bar leaves no room, under its row or over it.
		row := band.Band(i)
		after := func(y float32, v style.Alignment) {
			mc.Anchor(top, 1-y, style.Start, v, func() { tip(c, [4]float32{0, 0, 0, 8}, content) })
		}
		switch {
		case top > 0.6 && k < 0.5:
			mc.Anchor(1, 1-row.Hi, style.End, style.Start, func() { tip(c, [4]float32{6, 0, 0, 0}, content) })
		case top > 0.6:
			mc.Anchor(1, 1-row.Lo, style.End, style.End, func() { tip(c, [4]float32{0, 0, 6, 0}, content) })
		case k < 0.3:
			after(row.Lo, style.Start)
		case k > 0.7:
			after(row.Hi, style.End)
		default:
			after(k, style.Center)
		}
		return
	}
	if len(d.series) > 1 {
		if k < 0.5 {
			mc.Anchor(k, 1, style.Start, style.Start, func() { tip(c, [4]float32{0, 0, 0, 12}, content) })
		} else {
			mc.Anchor(k, 1, style.End, style.Start, func() { tip(c, [4]float32{0, 12, 0, 0}, content) })
		}
		return
	}
	if h := area.Bounds().H; h > 0 {
		top = min(top, 1-34/h) // the room a tip of one line takes
	}
	side := style.Center
	switch {
	case k < 0.2:
		side = style.Start
	case k > 0.8:
		side = style.End
	}
	mc.Anchor(k, max(top, 0), side, style.End, func() { tip(c, [4]float32{0, 0, 8, 0}, content) })
}

// legend names the series under the plot when there are several and the
// source named any: a square for bars, a stroke for a line.
func (d *dataChart) legend(c *ui.Context) {
	named := false
	for _, s := range d.series {
		named = named || s.name != ""
	}
	if len(d.series) < 2 || !named {
		return
	}
	p := theme.Of(c)
	font := axisFont(kit.MessageTextSize(c))
	ui.Row().Key("legend").Style(style.Wrap(true), style.GapX(12), style.GapY(2), style.MinWidth(0)).Children(func() {
		for i, s := range d.series {
			if s.name == "" {
				continue
			}
			ui.Row().Key(i).Style(style.Gap(5), style.MinWidth(0), style.Align(style.Center)).Children(func() {
				mark := ui.Box().Style(style.Shrink(0), style.Background(seriesColor(p, i)))
				if s.line {
					mark.Style(style.Size(10), style.Radius(1))
				} else {
					mark.Style(style.Size(8), style.Radius(2))
				}
				ui.Text(s.name).Style(style.FontSize(font), style.SingleLine(true), style.MinWidth(0), style.TextColor(p.MutedForeground))
			})
		}
	})
}

// buildPie is a pie with its legend beside it: each slice's label and
// share, and its value where the source asks to show the data. The slice
// under the pointer, or of the legend row under it, stands out.
func (d *dataChart) buildPie(c *ui.Context, name string) {
	p := theme.Of(c)
	values := d.series[0].values
	n := len(values)
	shown := 0
	for _, v := range values {
		if v > 0 {
			shown++
		}
	}
	pad := 0.02
	if shown < 2 {
		pad = 0
	}
	slices := mc.Pie(values, pad)
	size := kit.MessageTextSize(c)
	const outer = pieSize/2 - 2
	ui.Row().Key("chart").Style(style.Width(style.Fill), style.MaxWidth(chartWidth), style.MinWidth(0), style.Gap(20), style.Align(style.Center)).Children(func() {
		wheel := ui.Box().Key("pie").Style(style.Size(pieSize), style.Shrink(0)).Role(ui.RoleImage).Label(name)
		hot := choose(c, wheel, n, func(x, y float32) int {
			if i, ok := mc.SliceAt(slices, x-pieSize/2, y-pieSize/2, 0, outer); ok && values[i] > 0 {
				return i
			}
			return -1
		}, d.describe)
		row := ui.NewSignal(-1)
		ui.Watch(row.Get, func(_, _ int) { wheel.Repaint() })
		wheel.Draw(func(pt *ui.Painter, r ui.Rect) {
			lit := hot.Peek()
			if lit < 0 {
				lit = row.Peek()
			}
			for i, s := range slices {
				if values[i] <= 0 {
					continue
				}
				ink := seriesColor(p, i)
				if lit >= 0 && lit != i {
					ink = ink.Alpha(0.4)
				}
				pt.FillPath(mc.Sector(r.X+r.W/2, r.Y+r.H/2, 0, outer, s), ink)
			}
		})
		wheel.Children(func() {
			ui.DynamicOn(hot.Get, func(hot int) {
				if hot < 0 {
					return
				}
				x, y := mc.Polar(pieSize/2, pieSize/2, 0.6*outer, slices[hot].Mid())
				mc.Anchor(x/pieSize, 1-max(y, 34)/pieSize, style.Center, style.End, func() {
					tip(c, [4]float32{0, 0, 6, 0}, func() { tipLine(c, nil, d.labels[hot], number(values[hot])+" · "+d.share(hot)) })
				})
			})
		})
		entry := func(i int) {
			line := ui.Row().Key(i).Style(style.Height(legendRow(size)), style.Gap(6), style.MinWidth(0), style.Align(style.Center))
			line.OnHover(func(on bool) {
				if on {
					row.Set(i)
				} else if row.Peek() == i {
					row.Set(-1)
				}
			})
			text := func() style.Color {
				if hot.Get() == i || row.Get() == i {
					return p.Foreground
				}
				return p.MutedForeground
			}
			line.Children(func() {
				ui.Box().Style(style.Size(8), style.Shrink(0), style.Radius(2), style.Background(seriesColor(p, i)))
				ui.Text(d.labels[i]).Style(style.FontSize(legendFont(size)), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(text))
				value := d.share(i)
				if d.showData {
					value = number(values[i]) + " · " + value
				}
				ui.Text(value).Style(style.FontSize(legendFont(size)), style.NoWrap(true), style.Shrink(0), style.TextColor(p.MutedForeground))
			})
		}
		// Up to six slices in one column, more in two.
		half := n
		if n > 6 {
			half = (n + 1) / 2
		}
		ui.Row().Key("legend").Style(style.Grow(1), style.MinWidth(0), style.Gap(16)).Children(func() {
			for from := 0; from < n; from += half {
				ui.Column().Key(from).Style(style.Shrink(1), style.MinWidth(0)).Children(func() {
					for i := from; i < min(from+half, n); i++ {
						entry(i)
					}
				})
			}
		})
	})
}
