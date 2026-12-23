package kit

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/loading"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func nextMotionPhase(tt *ui.Tester, c *ui.Context, period, phase time.Duration) {
	now := c.Now()
	tt.Advance(now.Truncate(period).Add(period+phase).Sub(now) - testerFrame)
}

func TestAgentRestsUntilNextRevolution(t *testing.T) {
	uitest.Parallel(t)
	turning := ui.NewSignal(true)
	var clock *ui.Context
	tt := uitest.New(func(c *ui.Context) {
		clock = c
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			ui.Dynamic(func() { Agent(c, "agent-7", s.RGB(89, 127, 251), turning.Get(), 32) })
		})
	}, 80, 60, 1, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	nextMotionPhase(tt, clock, time.Second, 500*time.Millisecond)
	still := bytes.Clone(tt.Image().Pix)
	paints := motionPaints(tt, 499*time.Millisecond)
	if paints != 0 || tt.FrameRequested() {
		t.Fatalf("resting agent: %d paints, refresh pending: %v", paints, tt.FrameRequested())
	}
	paints = motionPaints(tt, 101*time.Millisecond)
	if paints == 0 || !motionDue(tt) || bytes.Equal(still, tt.Image().Pix) {
		t.Fatal("agent did not wake and rotate")
	}
	nextMotionPhase(tt, clock, time.Second, 500*time.Millisecond)
	if !bytes.Equal(still, tt.Image().Pix) {
		t.Fatal("the revolution did not end in its resting pose")
	}
	turning.Set(false)
	tt.Frame()
	paints = motionPaints(tt, 2*time.Second)
	if paints != 0 || motionDue(tt) {
		t.Fatal("completed agent retained its wake")
	}
}

func TestSweepSleepsBetweenPasses(t *testing.T) {
	uitest.Parallel(t)
	var clock *ui.Context
	tt := uitest.New(func(c *ui.Context) {
		clock = c
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() {
			ui.Column().Style(s.Size(s.Fill)).Children(func() {
				var sw Sweep
				row := ui.Row().Style(s.Width(400))
				row.Children(func() {
					span := ui.Span{Text: "Working", Style: s.Of(s.FontSize(14), s.TextColor(theme.Of(c).Foreground))}
					sw.Text(c, ui.Spans([]ui.Span{span}).Style(s.SingleLine(true)), span)
				})
				sw.Frame(row)
			})
		})
	}, 400, 32, uitest.Scale, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	nextMotionPhase(tt, clock, sweepPeriod, sweepPeriod*7/8)
	paints := motionPaints(tt, sweepPeriod/4)
	if paints != 0 || tt.FrameRequested() {
		t.Fatal("sweep repainting after it has left the label")
	}
	paints = motionPaints(tt, sweepPeriod/4)
	if paints == 0 || !motionDue(tt) {
		t.Fatal("sweep did not wake on re-entering the label")
	}
}

func TestShortSweepCrossesGlyphsOnWideRows(t *testing.T) {
	uitest.Parallel(t)
	for _, style := range []theme.Mode{theme.Light, theme.Dark} {
		var clock *ui.Context
		tt := uitest.New(func(c *ui.Context) {
			clock = c
			theme.Apply(c, "", style)
			ui.Dynamic(func() {
				p := theme.Of(c)
				row := ui.Row().Style(s.Width(800), s.Background(p.Background))
				var sw Sweep
				row.Children(func() {
					span := ui.Span{Text: "Run", Style: s.Of(s.FontSize(14), s.TextColor(p.Foreground))}
					sw.Text(c, ui.Spans([]ui.Span{span}).Style(s.SingleLine(true)), span)
				})
				sw.Frame(row)
			})
		}, 800, 32, 1, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		t.Cleanup(tt.Close)
		nextMotionPhase(tt, clock, sweepPeriod, 0)
		still := bytes.Clone(tt.Image().Pix)
		nextMotionPhase(tt, clock, sweepPeriod, sweepPeriod/2)
		if bytes.Equal(still, tt.Image().Pix) {
			t.Fatalf("%v: sweep did not change the short label at mid-pass", style)
		}
	}
}

func TestSweepSoftBandPreservesBase(t *testing.T) {
	uitest.Parallel(t)
	for _, style := range []theme.Mode{theme.Light, theme.Dark} {
		for _, width := range []int{180, 480} {
			t.Run(fmt.Sprintf("%v/%d", style, width), func(t *testing.T) {
				uitest.Parallel(t)
				animated, asMask := ui.NewSignal(false), ui.NewSignal(true)
				var label ui.Element
				var clock *ui.Context
				tt := uitest.New(func(c *ui.Context) {
					clock = c
					theme.Apply(c, "", style)
					ui.Dynamic(func() {
						p := theme.Of(c)
						color := p.MutedForeground
						if asMask.Get() {
							color = p.Foreground
						}
						ui.Column().Style(s.Size(s.Fill), s.Background(p.Background)).Children(func() {
							span := ui.Span{Text: strings.Repeat("m", 80), Style: s.Of(s.Font("monospace"), s.FontSize(14), s.TextColor(color))}
							e := ui.Spans([]ui.Span{span}).Style(s.SingleLine(true), s.Width(s.Fill))
							label = e
							if animated.Get() {
								var sw Sweep
								sw.Text(c, e, span)
							}
						})
					})
				}, width, 32, 1, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
				t.Cleanup(tt.Close)
				tt.Frame()
				mask := bytes.Clone(tt.Image().Pix)
				asMask.Set(false)
				tt.Frame()
				base := bytes.Clone(tt.Image().Pix)
				animated.Set(true)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.Frame()
				if !bytes.Equal(base, tt.Image().Pix) || motionDue(tt) {
					t.Fatal("reduced motion changed the base text or requested animation")
				}
				tt.SetPreferences(ui.Preferences{})
				tt.Frame()
				nextMotionPhase(tt, clock, sweepPeriod, 0)
				tt.Frame()
				if !bytes.Equal(base, tt.Image().Pix) {
					t.Fatal("resting sweep changed the theme's base text")
				}
				nextMotionPhase(tt, clock, sweepPeriod, sweepPeriod/2)
				label.Repaint()
				tt.Frame()
				image := tt.Image()
				lit := bytes.Clone(image.Pix)
				left, right, centerPeak, edgePeak := width, -1, 0, 0
				for y := 0; y < image.Bounds().Dy(); y++ {
					for x := 0; x < width; x++ {
						o := y*image.Stride + x*4
						delta := 0
						for channel := range 3 {
							delta = max(delta, int(math.Abs(float64(int(lit[o+channel])-int(base[o+channel])))))
						}
						if delta == 0 {
							continue
						}
						if bytes.Equal(mask[o:o+3], mask[:3]) {
							t.Fatal("highlight escaped the visible glyphs")
						}
						left, right = min(left, x), max(right, x)
						distance := math.Abs(float64(x)+0.5-float64(width)/2) / float64(width)
						if distance < 0.05 {
							centerPeak = max(centerPeak, delta)
						} else if distance > 0.2 && distance < 0.3 {
							edgePeak = max(edgePeak, delta)
						}
					}
				}
				if band := float64(right-left+1) / float64(width); band < 0.4 || band > 0.65 {
					t.Fatalf("highlight width = %.2f of the label; want a broad, bounded band", band)
				}
				if edgePeak == 0 || float64(edgePeak) >= float64(centerPeak)*0.65 {
					t.Fatalf("highlight edge = %d, center = %d; want soft edges", edgePeak, centerPeak)
				}
				nextMotionPhase(tt, clock, sweepPeriod, sweepPeriod/2)
				label.Repaint()
				tt.Frame()
				if !bytes.Equal(lit, tt.Image().Pix) {
					t.Fatal("sweep did not repeat after 1.5 seconds")
				}
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.Frame()
				tt.Advance(2 * sweepPeriod)
				if !bytes.Equal(base, tt.Image().Pix) || motionDue(tt) {
					t.Fatal("reduced motion retained the highlight or its animation")
				}
			})
		}
	}
}

func TestSweepRetainedLabelMatchesRichText(t *testing.T) {
	uitest.Parallel(t)
	label := ui.NewSignal("")
	clocks := map[*ui.Tester]*ui.Context{}
	build := func(explicitWeight bool) *ui.Tester {
		var clock *ui.Context
		tt := uitest.New(func(c *ui.Context) {
			clock = c
			theme.Apply(c, "", theme.Light)
			ui.Dynamic(func() {
				span := ui.Span{Text: label.Get(), Style: s.Of(s.FontSize(14), s.TextColor(theme.Of(c).Foreground))}
				e := ui.Spans([]ui.Span{span}).Style(s.SingleLine(true))
				if explicitWeight {
					span.Style = s.Of(span.Style, s.FontWeight(400)) // the default, painted by the styled-span path
				}
				var sw Sweep
				sw.Text(c, e, span)
			})
		}, 160, 32, 1, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		t.Cleanup(tt.Close)
		clocks[tt] = clock
		return tt
	}
	plain, rich := build(false), build(true)
	for _, text := range []string{"Checking references", "Neue Datei", "中文と emoji 🌊", "تقرير 42"} {
		label.Set(text)
		for _, tt := range []*ui.Tester{plain, rich} {
			tt.Frame()
			nextMotionPhase(tt, clocks[tt], sweepPeriod, sweepPeriod/2)
			tt.Frame()
		}
		if !bytes.Equal(plain.Image().Pix, rich.Image().Pix) {
			t.Fatalf("retained glyphs differ from RichText after setting %q", text)
		}
	}
}

func TestMotionAtViewportEdge(t *testing.T) {
	uitest.Parallel(t)
	for _, item := range []struct {
		name string
		draw func(*ui.Context) ui.Element
	}{
		{"sweep", func(c *ui.Context) ui.Element { return Shimmer(c, "Working", 14, s.RGB(89, 127, 251)) }},
		{"agent", func(c *ui.Context) ui.Element { return Identicon(c, "agent-7", true, 20) }},
		{"working", func(c *ui.Context) ui.Element { return Indicator(c, Working, 20) }},
		{"searching", func(c *ui.Context) ui.Element { return Indicator(c, Searching, 20) }},
		{"composing", func(c *ui.Context) ui.Element { return Indicator(c, Composing, 20) }},
		{"waiting", func(c *ui.Context) ui.Element { return Indicator(c, Waiting, 20) }},
	} {
		t.Run(item.name, func(t *testing.T) {
			uitest.Parallel(t)
			y, mounted := ui.NewSignal(float32(1)), ui.NewSignal(true)
			tt := uitest.New(func(c *ui.Context) {
				ui.Column().Style(s.Size(s.Fill)).Children(func() {
					ui.Box().Style(s.Size(100, 30), s.Overflow(s.Clip)).Children(func() {
						ui.Show(mounted.Get, func() {
							ui.Dynamic(func() { item.draw(c).Style(s.Position(s.Absolute), s.Top(y), s.Left(0)) })
						})
					})
				})
			}, 120, 80, uitest.Scale, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
			t.Cleanup(tt.Close)
			check := func(wantMotion bool) {
				t.Helper()
				tt.Frame()
				// Drain a prior pace or delayed wake before sampling idle frames.
				tt.Advance(sweepPeriod - testerFrame)
				paints := motionPaints(tt, 2*time.Second)
				if (paints > 0) != wantMotion {
					t.Fatalf("offset %v, mounted %v: %d paints, want motion %v", y.Get(), mounted.Get(), paints, wantMotion)
				}
			}
			check(true)
			y.Set(30) // touching the viewport, within MyGo's 4-DIP paint margin
			check(false)
			y.Set(28)
			check(true)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			check(false)
			tt.SetPreferences(ui.Preferences{})
			y.Set(1)
			check(true)
			mounted.Set(false)
			check(false)
		})
	}
}

// A Kit-level replay, not a whole workspace. All four controls retain the
// same labels, sizes and glyphs. Turn 500 of a 1000-row virtual transcript
// contains a running group and its two child rows; a fold keeps its summary.
// One operation advances six simulated seconds (whole sweep, spin and swirl
// periods), without forced frames or an observer in the timed interval.
func BenchmarkMotionReplay(b *testing.B) {
	for _, state := range []string{"visible", "scrolled", "folded", "switched", "panel-open", "panel-closed"} {
		for _, group := range []struct {
			name         string
			sweep, icons bool
		}{
			{"both", true, true}, {"no-sweep", false, true},
			{"no-icons", true, false}, {"neither", false, false},
		} {
			b.Run(state+"/"+group.name, func(b *testing.B) {
				const active, turns = 500, 1000
				const window = 6 * time.Second
				var list *ui.ListElement[string, string]
				var clock *ui.Context
				mounted, selected := ui.NewSignal(false), ui.NewSignal("running")
				panel := state == "panel-open" || state == "panel-closed"
				sidebarOpen := ui.NewSignal(panel)
				var texts [turns]string
				for i := range texts {
					texts[i] = fmt.Sprintf("Turn %d: checked the workspace.", i)
				}
				tt := ui.NewTester(func() {
					c := ui.Current()
					clock = c
					theme.Apply(c, "", theme.Light)
					p := theme.Of(c)
					activity := func() {
						for i, label := range []string{"Waiting for 2 agents", "Checking references", "Reading the results"} {
							if state == "folded" && i > 0 {
								break
							}
							var sw Sweep
							row := ui.Row().Key(i).Style(s.Height(24), s.Gap(6))
							row.Children(func() {
								if i != 0 {
									Agent(c, label, AgentColor(c, label), group.icons, 16)
								} else if group.icons {
									Indicator(c, Working, 16)
								} else {
									loading.Swirl(loading.Options{Size: 16, Color: p.MutedForeground, Paused: func() bool { return true }}).Style(s.ClipInset(s.Inset{}))
								}
								span := ui.Span{Text: label, Style: s.Of(s.FontSize(14), s.TextColor(p.MutedForeground))}
								e := ui.Spans([]ui.Span{span}).Style(s.SingleLine(true))
								if group.sweep {
									sw.Text(c, e, span)
								}
							})
							sw.Frame(row)
						}
					}
					ui.Row().Style(s.Size(s.Fill)).Children(func() {
						list = ui.List(texts[:], func(text string) string { return text }, func(text string, row ui.ListRow) {
							ui.Column().Children(func() {
								ui.Text(text).Style(s.FontSize(14), s.SingleLine(true))
								if row.Index() == active && !panel {
									ui.Show(func() bool { return mounted.Get() && selected.Get() == "running" }, activity)
								}
							})
						}).Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill))
						ui.Show(func() bool { return mounted.Get() && sidebarOpen.Get() }, func() { ui.Column().Key("sidebar").Style(s.Width(180)).Children(activity) })
					})
				}, 480, 160)
				b.Cleanup(tt.Close)
				nextMotionPhase(tt, clock, window, 0)
				mounted.Set(true)
				list.ScrollTo(active, s.Center)
				tt.Frame()
				if !tt.HasText("Waiting for 2 agents") {
					b.Fatal("active turn not mounted at the initial cut")
				}
				cut := active
				switch state {
				case "scrolled":
					cut = active - 100
				case "switched":
					selected.Set("completed")
				case "panel-closed":
					sidebarOpen.Set(false)
				}
				list.ScrollTo(cut, s.Center)
				tt.Frame()
				first, last := list.Visible()
				if cut < first || cut > last || state == "scrolled" && first <= active && active <= last {
					b.Fatalf("cut %d with active turn %d: viewport %d..%d", cut, active, first, last)
				}
				visible := state == "visible" || state == "panel-open" || state == "folded"
				inView := func(label string) bool {
					r, ok := tt.Find(label) // Find also reports clipped boxes.
					return ok && r.X < 480 && r.Y < 160 && r.X+r.W > 0 && r.Y+r.H > 0
				}
				if inView("Waiting for 2 agents") != visible || inView("Checking references") != (visible && state != "folded") {
					b.Fatalf("unexpected visible activity at cut %d (viewport %d..%d)", cut, first, last)
				}
				tt.Advance(sweepPeriod - testerFrame)
				paints := motionPaints(tt, window)
				if (paints != 0) != (visible && (group.icons || group.sweep)) {
					b.Fatalf("unexpected paint count at replay cut: %d", paints)
				}
				rate := float64(paints) / window.Seconds()
				b.ReportAllocs()
				for b.Loop() {
					tt.Advance(window - testerFrame)
				}
				b.ReportMetric(rate, "paints/sim-s")
			})
		}
	}
}

// A visible activity mark keeps moving when focus passes to another window.
// Minimizing and restoring the window must work without regaining focus.
func TestActivityMotionVisibility(t *testing.T) {
	uitest.Parallel(t)
	for _, sample := range []struct {
		name string
		draw func(*ui.Context)
	}{
		{"avatar", func(c *ui.Context) { BotAvatarCustom(c, BotAvatarOptions{Size: 16, State: BotStateWorking}) }},
		{"loader", func(c *ui.Context) { Loader(c, 16) }},
		{"busy", func(c *ui.Context) { Busy(c) }},
		{"busy-sized", func(c *ui.Context) { BusySized(c, 16) }},
		{"working", func(c *ui.Context) { Indicator(c, Working, 16) }},
		{"thinking", func(c *ui.Context) { Indicator(c, Searching, 16) }},
		{"composing", func(c *ui.Context) { Indicator(c, Composing, 16) }},
		{"waiting", func(c *ui.Context) { Indicator(c, Waiting, 16) }},
		{"sweep", func(c *ui.Context) { Shimmer(c, "Working", 14, theme.Of(c).Foreground) }},
		{"agent", func(c *ui.Context) { Identicon(c, "agent-7", true, 16) }},
		{"ring", func(c *ui.Context) { Ring(c, 0, true, 0, "loading") }},
		{"spectrum", func(c *ui.Context) { SpectrumRing(c, "reply", 20, 1.5, 4*time.Second, true) }},
		{"beam", func(c *ui.Context) {
			box := ui.Box().Style(s.Size(80, 18))
			rate := BindActivityRate(c, box)
			box.Draw(func(p *ui.Painter, r ui.Rect) {
				BorderBeamAtRate(p, r, 8, 1, true, rate())
			})
		}},
		{"skeleton", func(c *ui.Context) { Skeleton(c, SkeletonProps{Width: 60, Height: 16}) }},
	} {
		t.Run(sample.name, func(t *testing.T) {
			clipped := ui.NewSignal(false)
			tt := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", theme.Dark)
				ui.Column().Style(s.Size(s.Fill), s.Overflow(s.Clip)).Children(func() {
					ui.Show(clipped.Get, func() {
						// Touch the viewport edge, within MyGo's paint margin.
						ui.Box().Style(s.Height(36), s.Shrink(0))
					})
					ui.Row().Style(s.Shrink(0)).Children(func() { ui.Dynamic(func() { sample.draw(c) }) })
				})
			}, 140, 36, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
			t.Cleanup(tt.Close)
			check := func(state string, wantMotion bool) {
				t.Helper()
				// Drain a prior pace or delayed wake before sampling idle frames.
				tt.Advance(sweepPeriod - testerFrame)
				paints := motionPaints(tt, 2*time.Second)
				if (paints > 0) != wantMotion || !wantMotion && motionDue(tt) {
					t.Errorf("%s: paints=%d pending=%t, want motion=%t", state, paints, motionDue(tt), wantMotion)
				}
			}
			check("active", true)
			tt.SetWindowActive(false)
			check("inactive", true)
			tt.SetWindowHidden(true)
			check("hidden", false)
			tt.SetWindowHidden(false)
			check("shown while inactive", true)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true, ReduceTransparency: true})
			check("reduced motion", false)
			tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
			check("motion restored", true)
			clipped.Set(true)
			tt.Frame()
			check("clipped", false)
			clipped.Set(false)
			tt.Frame()
			check("back in view", true)
			tt.SetWindowActive(true)
			check("reactivated", true)
		})
	}
}

func TestActivityFrameRateFollowsFocus(t *testing.T) {
	var fps float32
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.Effect(func() { fps = ActivityFrameRate(c) })
	}, 60, 60)
	t.Cleanup(tt.Close)
	check := func(want float32) {
		t.Helper()
		if fps != want {
			t.Fatalf("activity frame rate = %g, want %g", fps, want)
		}
	}
	tt.SetWindowActive(true)
	tt.Frame()
	check(30)
	tt.SetWindowActive(false)
	check(10)
	tt.SetWindowHidden(true)
	check(0)
	tt.SetWindowHidden(false)
	check(10)
	tt.SetWindowActive(true)
	check(30)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	check(0)
}

// The expanded Bot sidebar uses 40 DIP contacts. Count the whole window,
// including the case where a conversation is running alongside the contacts.
func TestContactWindowPaints(t *testing.T) {
	for _, running := range []bool{false, true} {
		t.Run(fmt.Sprintf("running=%t", running), func(t *testing.T) {
			tt := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", theme.Dark)
				ui.Column().Style(s.Size(s.Fill)).Children(func() {
					for i := range 8 {
						motion := BotIdle
						if running && i == 0 {
							motion = BotWorking
						}
						BotAvatarMoving(c, BotAvatarFor(fmt.Sprint(i)), 40, motion)
					}
					if running {
						Indicator(c, Working, 16)
						Shimmer(c, "Working", 14, theme.Of(c).Foreground)
					}
				})
			}, 240, 400, 1, "", ui.TesterOptions{})
			t.Cleanup(tt.Close)
			tt.MoveTo(ui.Point{X: 200, Y: 370})
			sample := func() int {
				tt.Advance(time.Second)
				return motionPaints(tt, 2*time.Second)
			}
			active := sample()
			tt.SetWindowActive(false)
			background := sample()
			tt.SetWindowHidden(true)
			hidden := sample()
			t.Logf("paints in 2s: focused=%d unfocused=%d hidden=%d", active, background, hidden)
			if hidden != 0 || !running && (active != 0 || background != 0) {
				t.Error("idle contacts or hidden window kept painting")
			}
			if running && (background < 19 || background > 21 || active < 59 || active > 61) {
				t.Error("activity lost its foreground or background pace")
			}
		})
	}
}
