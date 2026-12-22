package conversation

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// contextFull is every section in a scroll above Show less.
func contextFull(c *ui.Context, s *ContextMeterState, read meterRead) {
	ui.ScrollView().Key("sections").Style(style.Width(style.Fill), usageMaxHeight(c), style.PaddingX(18)).Children(func() {
		read.section(func(d *ContextStats) ContextStats {
			return ContextStats{
				Model: d.Model, Tokens: d.Tokens, Estimated: d.Estimated,
				Limit: d.Limit, Threshold: d.Threshold, Reserve: d.Reserve,
				Compactions: d.Compactions, Steps: d.Steps, Parts: d.Parts,
				Complete: d.Complete, LastCompaction: d.LastCompaction,
			}
		}, func(d *ContextStats) { contextOccupancy(c, s, d, read) })
		read.section(func(d *ContextStats) ContextStats {
			return ContextStats{
				Input: d.Input, Output: d.Output, CurrentCached: d.CurrentCached,
				CurrentInput: d.CurrentInput, Cached: d.Cached, PreviousCacheRate: d.PreviousCacheRate,
				PartialTokens: d.PartialTokens, Turns: d.Turns, Cost: d.Cost,
				Reasoning: d.Reasoning, Tools: d.Tools, ToolCalls: d.ToolCalls,
				Children: d.Children, Delegated: d.Delegated, RunCount: d.RunCount,
			}
		}, func(d *ContextStats) { contextUsage(c, s, d) })
		read.section(func(d *ContextStats) ContextStats {
			return ContextStats{Active: d.Active, Phases: d.Phases}
		}, func(d *ContextStats) { contextTiming(c, d, read) })
		read.section(func(d *ContextStats) ContextStats {
			v := ContextStats{Response: d.Response, FirstToken: d.FirstToken, Elapsed: d.Elapsed,
				PairedResponse: d.PairedResponse, WaitingAfterResponse: d.WaitingAfterResponse}
			if d.Response == nil {
				v.Speed = d.Speed
			}
			return v
		}, func(d *ContextStats) { contextConnection(c, d) })
	})
}

// contextSection is a section: its title and aside over its rows, a border
// above all but the first.
func contextSection(c *ui.Context, id, title, aside string, first bool, body func()) {
	p := theme.Of(c)
	if !first {
		ui.Divider().Key("divider/" + id).Style(style.Background(p.Border))
	}
	ui.Column().Key("section/"+id).Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(16, 0, 16, 0), style.Gap(12)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Text(title).Style(style.FontSize(kit.RowFont), style.Grow(1), style.SingleLine(true))
			if aside != "" {
				kit.Level(c, ui.Text(aside).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground),
					style.SingleLine(true), style.MinWidth(0), style.Shrink(1)), kit.CaptionFont, aside)
			}
		})
		body()
	})
}

// contextRow is a label and its value, with a color dot before it where
// chart is a color, and its note as the tooltip.
func contextRow(c *ui.Context, label, value string, chart int, note string) {
	p := theme.Of(c)
	row := ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Height(26), style.Gap(8), style.Align(style.Center))
	if note != "" {
		kit.Tooltip(c, row, note)
	}
	row.Children(func() {
		if chart != 0 {
			ui.Box().Style(style.Size(7), style.Shrink(0), style.Radius(2), style.Background(chartColor(p, chart)))
		}
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.TextColor(p.MutedForeground))
		ui.Text(value).Style(style.FontSize(kit.RowFont), style.MinWidth(0), style.MaxWidth(style.Percent(65)),
			style.Shrink(1), style.FontFeatures("tnum"), style.SingleLine(true), style.TextAlign(style.End))
	})
}

// contextFold is a row that opens rows under it: its label, a value and a
// chevron.
func contextFold(c *ui.Context, s *ContextMeterState, id, label, value string, body func()) {
	p := theme.Of(c)
	open := ui.NewSignal(s.fold(id))
	ui.Column().Key("fold/"+id).Style(style.Width(style.Fill), style.MinWidth(0)).Children(func() {
		b := ui.ButtonBase().Key("toggle").Label(label).Style(style.Width(style.Fill), style.Height(26),
			style.Gap(8), style.Align(style.Center), style.Cursor(style.CursorPointer)).Expanded(open.Get).Style(style.TextColor(p.MutedForeground))
		b.Style(style.Hover(style.TextColor(p.Foreground)))
		b.OnClick(func() {
			s.toggle(id)
			open.Set(s.fold(id))
		}).Children(func() {
			ui.Text(label).Style(style.FontSize(kit.RowFont), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			if value != "" {
				ui.Text(value).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.TextColor(p.Foreground), style.SingleLine(true))
			}
			ui.Icon(func() *ui.SVG {
				if open.Get() {
					return icons.ChevronDown
				}
				return icons.ChevronRight
			}).Style(style.FontSize(14))
		})
		ui.Dynamic(func() {
			if !open.Get() {
				return
			}
			ui.Column().Key("body").Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(4, 0, 0, 0)).Children(body)
		})
	})
}

// contextFigures are equal columns of a label over a value, those without a
// value left out; each figure's note is its tooltip.
type contextFigure struct {
	label, value, note string
	color              style.Color
}

func contextFigures(c *ui.Context, id string, size float32, figures []contextFigure) {
	p := theme.Of(c)
	var shown []contextFigure
	for _, f := range figures {
		if f.value != "" {
			shown = append(shown, f)
		}
	}
	if len(shown) == 0 {
		return
	}
	ui.Row().Key("figures/"+id).Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		for i, f := range shown {
			cell := ui.Column().Key(fmt.Sprint(i)).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(6))
			if f.note != "" {
				kit.Tooltip(c, cell, f.note)
			}
			color := f.color
			if color == (style.Color{}) {
				color = p.Foreground
			}
			cell.Children(func() {
				ui.Text(f.label).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground), style.SingleLine(true))
				ui.Text(f.value).Style(style.FontSize(size), style.FontFeatures("tnum"), style.TextColor(color), style.SingleLine(true))
			})
		}
	})
}

// contextBar is a 6 high bar of parts' shares of whole, side by side.
type barPart struct {
	value float64
	color style.Color
}

func contextBar(c *ui.Context, label string, whole float64, parts []barPart) ui.Element {
	p := theme.Of(c)
	return ui.Box().Style(style.Width(style.Fill), style.Height(6)).Label(label).Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(r, p.Muted, 3)
		if whole <= 0 {
			return
		}
		pt.Clip(r, 3, func() {
			x := r.X
			for _, part := range parts {
				w := min(r.W*float32(part.value/whole), r.X+r.W-x)
				if w <= 0 {
					continue
				}
				pt.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: r.H}, part.color, 0)
				x += w + 1
			}
		})
	})
}

// contextOccupancy is the window: the tokens used of it and the percent, a
// bar with the compaction line and the output reserve, the room left, the
// history of steps and the categories of the steps, or of the one chosen.
func contextOccupancy(c *ui.Context, s *ContextMeterState, d *ContextStats, read meterRead) {
	p := theme.Of(c)
	roomLimit, roomKey := d.Limit, "meter_left"
	if d.Threshold > 0 {
		roomLimit, roomKey = d.Threshold, "meter_remaining"
	}
	room, reserve := "", ""
	if remaining := d.remaining(roomLimit); remaining != nil {
		room = i18n.T(c, roomKey, "count", Count(int(*remaining)))
	}
	if d.Reserve > 0 {
		reserve = i18n.T(c, "meter_reserve") + " " + Count(int(d.Reserve))
	}
	contextSection(c, "occupancy", i18n.T(c, "meter_title"), d.occupancyAside(c), true, func() {
		head := ui.Row().Key("figure").Style(style.Width(style.Fill), style.Gap(5), style.Align(style.End))
		basis := "meter_basis_observed"
		if d.Estimated {
			basis = "meter_basis_estimate"
		}
		if d.Tokens != nil {
			kit.Tooltip(c, head, i18n.T(c, basis))
		}
		head.Children(func() {
			ui.Text(tokenLabel(d.Tokens, d.Estimated)).Style(style.FontSize(26), style.FontFeatures("tnum"), style.SingleLine(true))
			if d.Limit > 0 {
				ui.Text("/ "+Count(int(d.Limit))).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground),
					style.Margin(0, 0, 4, 0), style.SingleLine(true))
			}
			ui.Box().Style(style.Grow(1))
			if v := d.percent(); v >= 0 {
				ui.Text(percentLabel(v)).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.Margin(0, 0, 3, 0), style.SingleLine(true))
			}
		})
		ui.Box().Key("meter").Style(style.Width(style.Fill), style.Height(12)).Label(i18n.T(c, "meter_title")).Draw(func(pt *ui.Painter, r ui.Rect) {
			bar := ui.Rect{X: r.X, Y: r.Y + 3, W: r.W, H: 6}
			pt.Fill(bar, p.Muted, 3)
			if d.Limit == 0 {
				return
			}
			at := func(v uint64) float32 { return r.X + r.W*min(float32(float64(v)/float64(d.Limit)), 1) }
			if d.Tokens != nil && *d.Tokens > 0 {
				pt.Clip(bar, 3, func() { pt.Fill(ui.Rect{X: bar.X, Y: bar.Y, W: max(at(*d.Tokens)-r.X, 3), H: bar.H}, p.Chart[1], 0) })
			}
			if d.Reserve > 0 {
				x := at(d.Limit - min(d.Reserve, d.Limit))
				pt.Line(x, bar.Y, x, bar.Y+bar.H, 1, p.MutedForeground)
			}
			if d.Threshold > 0 {
				x := at(d.Threshold)
				pt.Line(x, r.Y, x, r.Y+r.H, 1, p.MutedForeground)
			}
		})
		if room != "" || reserve != "" {
			ui.Row().Key("notes").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
				ui.Text(room).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground), style.Grow(1), style.SingleLine(true))
				ui.Text(reserve).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground), style.SingleLine(true))
			})
		}
		selected := ui.NewSignal(s.Selected)
		ui.Dynamic(func() {
			selected.Get()
			chosen := contextHistory(c, s, d, selected)
			parts, complete := d.Parts, d.Complete
			if chosen != nil {
				parts, complete = chosen.Parts, chosen.Complete
			}
			var shown []ContextPart
			for _, part := range parts {
				if part.Tokens != nil && *part.Tokens > 0 {
					shown = append(shown, part)
				}
			}
			if len(shown) == 0 && d.LastCompaction == nil {
				return
			}
			contextFold(c, s, "occupancy", i18n.T(c, "meter_details"), "", func() {
				for _, part := range shown {
					note := ""
					if part.Identified {
						note = i18n.T(c, "meter_identified_note")
					}
					contextRow(c, i18n.T(c, part.Key), tokenLabel(part.Tokens, true), part.Chart, note)
				}
				if !complete && len(shown) > 0 {
					ui.Text(i18n.T(c, "meter_payload_partial")).Key("partial").Style(style.FontSize(kit.CaptionFont),
						style.TextColor(p.MutedForeground), style.Padding(4, 0, 0, 0))
				}
				if record := d.LastCompaction; record != nil {
					outcome := i18n.T(c, "meter_failed")
					if record.Succeeded {
						outcome = i18n.T(c, "meter_succeeded")
					}
					label := i18n.T(c, "meter_last_compaction")
					if record.Reveal == nil {
						contextRow(c, label, outcome, 0, "")
						return
					}
					b := ui.ButtonBase().Key("compaction").Label(label).Style(style.Width(style.Fill), style.Cursor(style.CursorPointer))
					b.OnClick(func() {
						if current := read().LastCompaction; current != nil && current.Reveal != nil {
							current.Reveal()
						}
					}).Children(func() { contextRow(c, label, outcome, 0, "") })
				}
			})
		})
	})
}

// contextHistory draws the latest steps as bars of their tokens against the
// tallest; a click chooses a step for the details, again the whole. It
// returns the step chosen, nil for none.
func contextHistory(c *ui.Context, s *ContextMeterState, d *ContextStats, selected *ui.Signal[string]) *ContextStep {
	if len(d.Steps) == 0 {
		return nil
	}
	p := theme.Of(c)
	recent := d.Steps[max(0, len(d.Steps)-historySlots):]
	var chosen *ContextStep
	peak := uint64(1)
	for i := range recent {
		if recent[i].ID == s.Selected {
			chosen = &recent[i]
		}
		if recent[i].Tokens != nil {
			peak = max(peak, *recent[i].Tokens)
		}
	}
	if chosen == nil {
		s.Selected = ""
	}
	fields := func(step *ContextStep) (title, tokens, tps, ttft string) {
		speed, first := contextUnknown, contextUnknown
		if step.Speed != nil {
			speed = fmt.Sprintf("%.1f", *step.Speed)
		}
		if step.FirstTokenUs != nil {
			first = contextDuration(c, *step.FirstTokenUs)
		}
		title = strings.ReplaceAll(i18n.T(c, "meter_step"), "%{count}", fmt.Sprint(step.Step))
		tokens = tokenLabel(step.Tokens, step.Estimated)
		return title, tokens, contextTPSLabel + " " + speed, i18n.T(c, "meter_first_response") + " " + first
	}
	ui.Row().Key("history").Style(style.Width(style.Fill), style.Height(historyHeight), style.Gap(4), style.Align(style.End)).Children(func() {
		for i := range historySlots {
			if i >= len(recent) {
				ui.Box().Key(fmt.Sprint("stub/", i)).Style(style.Grow(1), style.Basis(0), style.Height(historyStub), style.Radius(1), style.Background(p.Muted))
				continue
			}
			step := &recent[i]
			color := p.Chart[1]
			if chosen != nil && chosen != step {
				color = p.MutedForeground.Alpha(0.5)
			}
			height := float32(historyStub)
			if step.Tokens != nil && *step.Tokens > 0 {
				height = max(historyStub, float32(*step.Tokens)/float32(peak)*historyHeight)
			}
			title, tokens, tps, ttft := fields(step)
			labels := []string{title, tokens}
			if step.Model != "" {
				labels = append(labels, step.Model)
			}
			label := strings.Join(append(labels, tps, ttft), "  ")
			b := ui.ButtonBase().Key("step/"+step.ID).Label(label).Style(style.Grow(1), style.Basis(0), style.Height(historyHeight),
				style.Cursor(style.CursorPointer)).AccessSelected(chosen == step)
			kit.ChartTooltip(c, b, stepTip(c, step))
			b.OnClick(func() {
				if s.Selected == step.ID {
					s.Selected = ""
				} else {
					s.Selected = step.ID
				}
				selected.Set(s.Selected)
			}).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - height, W: r.W, H: height}, color, 2)
			})
		}
	})
	if chosen != nil {
		title, tokens, tps, ttft := fields(chosen)
		field := func(text string) ui.Element {
			return ui.Text(text).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground), style.FontFeatures("tnum"), style.SingleLine(true))
		}
		ui.Column().Key("chosen").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Row().Key("identity").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(10)).Children(func() {
				field(title).Style(style.Shrink(0))
				field(tokens).Style(style.Shrink(0))
				if chosen.Model != "" {
					field(chosen.Model).Style(style.Shrink(1), style.MinWidth(0))
				}
			})
			ui.Row().Key("timing").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(10)).Children(func() {
				field(tps)
				field(ttft)
			})
		})
	}
	return chosen
}

// contextUsage shows the session's tokens, input cache breakdown, tool calls
// and subagents.
func contextUsage(c *ui.Context, s *ContextMeterState, d *ContextStats) {
	if d.Input == nil && d.Output == nil && d.CurrentCached == nil && d.ToolCalls == nil && d.Children == 0 {
		return
	}
	var aside []string
	if d.Turns != nil {
		aside = append(aside, strings.ReplaceAll(i18n.T(c, "meter_turns"), "%{count}", Count(int(*d.Turns))))
	}
	if d.Cost != "" {
		aside = append(aside, "≈ $"+d.Cost)
	}
	count := func(n *uint64) string {
		if n == nil {
			return ""
		}
		return d.usageCount(*n)
	}
	outputNote := i18n.T(c, "meter_output_note")
	if d.Reasoning != nil {
		outputNote = i18n.T(c, "meter_reasoning") + " " + Count(int(*d.Reasoning))
	}
	figures := []contextFigure{
		{label: i18n.T(c, "meter_input"), value: count(d.Input), note: i18n.T(c, "meter_input_note")},
		{label: i18n.T(c, "meter_output"), value: count(d.Output), note: outputNote},
	}
	if d.Input != nil && d.Output != nil {
		figures = append(figures, contextFigure{label: i18n.T(c, "meter_tokens"), value: d.totalTokens()})
	}
	title := i18n.T(c, "meter_session_usage")
	if d.RunCount > 1 {
		title = i18n.T(c, "meter_bot_usage")
	}
	contextSection(c, "usage", title, strings.Join(aside, " · "), false, func() {
		contextFigures(c, "usage", 20, figures)
		contextCache(c, d)
		if d.ToolCalls == nil && d.Children == 0 {
			return
		}
		ui.Column().Key("entries").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			if d.ToolCalls != nil {
				label, value := i18n.T(c, "meter_tool_calls"), Count(int(*d.ToolCalls))
				if len(d.Tools) == 0 {
					contextRow(c, label, value, 0, "")
				} else {
					contextFold(c, s, "tools", label, value, func() {
						for _, tool := range d.Tools {
							contextRow(c, tool.Name, Count(int(tool.Count)), 0, "")
						}
					})
				}
			}
			if d.Children > 0 {
				contextFold(c, s, "children", i18n.T(c, "meter_subagents"), Count(int(d.Children)), func() {
					contextRow(c, i18n.T(c, "meter_child_usage"), Count(int(d.Delegated)), 0, "")
				})
			}
		})
	})
}

// contextCache partitions input, never total tokens. The session rate uses
// the totals across requests, not an average of recent percentages.
func contextCache(c *ui.Context, d *ContextStats) {
	current, hasCurrent := CacheHitRate(d.CurrentInput, d.CurrentCached)
	if d.Input == nil && !hasCurrent {
		return
	}
	rate, hits, misses := contextUnknown, contextUnknown, contextUnknown
	rateNote := i18n.T(c, "meter_input_note")
	if !d.PartialTokens && d.Input != nil && d.Cached != nil && *d.Cached <= *d.Input {
		hits, misses = fmt.Sprint(*d.Cached), fmt.Sprint(*d.Input-*d.Cached)
		if hit, ok := CacheHitRate(d.Input, d.Cached); ok {
			rate = CacheHitLabel(hit)
			rateNote = fmt.Sprintf("%s / %s: %d / %d", i18n.T(c, "meter_cache_read"), i18n.T(c, "meter_input"), *d.Cached, *d.Input)
			contextBar(c, i18n.T(c, "meter_cache_hit"), 100, []barPart{{hit, theme.Of(c).Success}})
		}
	}
	ui.Column().Key("cache-rows").Style(style.Width(style.Fill)).Children(func() {
		if d.Input != nil {
			note := i18n.T(c, "meter_input_note")
			label := i18n.T(c, "meter_session_cache")
			if d.RunCount > 1 {
				label = i18n.T(c, "composer_cache_hit")
			}
			contextRow(c, label, rate, 0, rateNote)
			contextRow(c, i18n.T(c, "meter_cache_hit"), hits, 0, note)
			// The statistics module owns the uncached-input label. Standalone
			// meters can still name the quantity using the shared catalog.
			uncached, ok := i18n.Lookup(c, "composer_uncached_input")
			if !ok {
				uncached = i18n.T(c, "meter_input") + " − " + i18n.T(c, "meter_cache_read")
			}
			contextRow(c, uncached, misses, 0, note)
		}
		if hasCurrent {
			value := CacheHitLabel(current)
			if previous := d.PreviousCacheRate; previous != nil {
				value = CacheHitLabel(*previous) + " → " + value
			}
			contextRow(c, i18n.T(c, "meter_basis_observed"), value, 0, i18n.T(c, "composer_cache_hit"))
		}
	})
}

// contextTiming is the session's active time: a bar of its phases, their
// legend in pairs and the average speed where the connection shows an API
// response instead of it.
func contextTiming(c *ui.Context, d *ContextStats, read meterRead) {
	var phases []ContextPhase
	for _, phase := range d.Phases {
		if phase.Micros > 0 {
			phases = append(phases, phase)
		}
	}
	if len(phases) == 0 {
		return
	}
	p := theme.Of(c)
	aside, whole := "", 0.0
	if d.Active != nil {
		aside, whole = contextDuration(c, *d.Active), float64(*d.Active)
	} else {
		for _, phase := range phases {
			whole += float64(phase.Micros)
		}
	}
	contextSection(c, "timing", i18n.T(c, "meter_session_time"), aside, false, func() {
		parts := make([]barPart, len(phases))
		for i, phase := range phases {
			parts[i] = barPart{float64(phase.Micros), chartColor(p, phase.Chart)}
		}
		contextBar(c, i18n.T(c, "meter_session_time"), whole, parts)
		ui.Column().Key("legend").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			item := func(c *ui.Context, phase ContextPhase) {
				ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Size(7), style.Shrink(0), style.Radius(2), style.Background(chartColor(p, phase.Chart)))
					ui.Text(i18n.T(c, phase.Key)).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground),
						style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					ui.Text(contextDuration(c, phase.Micros)).Style(style.FontSize(kit.CaptionFont), style.FontFeatures("tnum"), style.SingleLine(true))
				})
			}
			for i := 0; i < len(phases); i += 2 {
				ui.Row().Key(fmt.Sprint("pair/", i)).Style(style.Width(style.Fill), style.Gap(16)).Children(func() {
					item(c, phases[i])
					if i+1 < len(phases) {
						item(c, phases[i+1])
					} else {
						ui.Box().Key("b").Style(style.Grow(1), style.Basis(0))
					}
				})
			}
		})
		speed := ui.NewMemo(func() string {
			d := read()
			if d.Speed == nil || d.Response == nil {
				return ""
			}
			return fmt.Sprintf("%s %.1f %s", contextTPSLabel, *d.Speed, i18n.T(c, "meter_speed_unit"))
		})
		ui.Show(func() bool { return speed.Get() != "" }, func() {
			ui.Text(speed.Get).Key("speed").Style(style.FontSize(kit.RowFont),
				style.TextColor(p.MutedForeground), style.SingleLine(true))
		})
	})
}

func latencyColor(p *theme.Palette, us, slow, verySlow uint64) style.Color {
	switch {
	case us >= verySlow:
		return p.Danger
	case us > slow:
		return p.Warning
	}
	return p.Success
}

// contextConnection is the requests' averages: the API response, or the
// speed where none is measured, the first token and the request time.
func contextConnection(c *ui.Context, d *ContextStats) {
	p := theme.Of(c)
	var figures []contextFigure
	switch {
	case d.Response != nil:
		figures = append(figures, contextFigure{label: i18n.T(c, "meter_api_response"), value: contextDuration(c, *d.Response),
			note: i18n.T(c, "meter_headers_note"), color: latencyColor(p, *d.Response, responseSlow, responseVerySlow)})
	case d.Speed != nil:
		figures = append(figures, contextFigure{label: contextTPSLabel,
			value: fmt.Sprintf("%.1f %s", *d.Speed, i18n.T(c, "meter_speed_unit"))})
	}
	if d.FirstToken != nil {
		figures = append(figures, contextFigure{label: i18n.T(c, "meter_first_response"), value: contextDuration(c, *d.FirstToken),
			note: i18n.T(c, "meter_first_note"), color: latencyColor(p, *d.FirstToken, firstSlow, firstVerySlow)})
	}
	if d.Elapsed != nil {
		figures = append(figures, contextFigure{label: i18n.T(c, "meter_request_time"), value: contextDuration(c, *d.Elapsed)})
	}
	paired := d.PairedResponse != nil && d.WaitingAfterResponse != nil
	if len(figures) == 0 && !paired {
		return
	}
	contextSection(c, "connection", i18n.T(c, "meter_connection"), "", false, func() {
		contextFigures(c, "connection", 16, figures)
		if paired {
			contextConnectionPath(c, *d.PairedResponse, *d.WaitingAfterResponse)
		}
	})
}

// contextConnectionPath draws the request path as stations joined by links:
// the execution host, the API response and the first output, each link
// labelled with its stage's average from the same requests. The links share
// the width equally, so a zero-length stage still has a readable label.
func contextConnectionPath(c *ui.Context, response, waiting uint64) {
	p := theme.Of(c)
	const station, linkLabel = 28, 16
	stops := []struct {
		icon *ui.SVG
		key  string
	}{{icons.Monitor, "meter_execution_node"}, {icons.Globe, "meter_api_response"}, {icons.Chat, "meter_first_output"}}
	ui.Column().Key("connection-path").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(6)).Children(func() {
		ui.Row().Key("stations").Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			for i, stop := range stops {
				ui.Row().Key(stop.key).Style(style.Size(station), style.Shrink(0), style.Align(style.Center),
					style.Justify(style.Center), style.Radius(station/2), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Muted)).Children(func() {
					ui.Icon(stop.icon).Style(style.FontSize(14), style.TextColor(p.MutedForeground))
				})
				if i == len(stops)-1 {
					break
				}
				value := []uint64{response, waiting}[i]
				color := p.Chart[i+1]
				// The duration sits above its link and an equal space below
				// keeps the link at the stations' centre; the link stops short
				// of both stations.
				ui.Column().Key(i).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(0, 8),
					style.Gap(3), style.Align(style.Center)).Children(func() {
					ui.Text(contextDuration(c, value)).Style(style.FontSize(kit.CaptionFont), style.FontFeatures("tnum"),
						style.Height(linkLabel), style.SingleLine(true))
					ui.Box().Style(style.Width(style.Fill), style.Height(1.5), style.Radius(1), style.Background(color))
					ui.Box().Style(style.Height(linkLabel))
				})
			}
		})
		// Each label lines up with its station: the first and last at the
		// edges, the middle one at the centre where the equal links put it.
		ui.Row().Key("labels").Style(style.Width(style.Fill)).Children(func() {
			for i, stop := range stops {
				align := style.Center
				switch i {
				case 0:
					align = style.Start
				case len(stops) - 1:
					align = style.End
				}
				ui.Text(i18n.T(c, stop.key)).Key(stop.key).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground),
					style.TextAlign(align), style.Grow(1), style.Basis(0), style.MinWidth(0), style.SingleLine(true))
			}
		})
	})
}
