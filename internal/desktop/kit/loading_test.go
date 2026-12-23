package kit

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/loading"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestLoadingMarksRetainThemeBindings(t *testing.T) {
	var window *ui.Context
	tt := uitest.New(func(c *ui.Context) {
		window = c
		theme.Apply(c, "", theme.Light)
		ui.Row().Children(func() {
			Loader(c, 20)
			BusySized(c, 20)
			Busy(c)
			for _, phase := range []Thinking{Searching, Composing, Waiting, Working, Breathing} {
				Indicator(c, phase, 20)
			}
		})
	}, 168, 24, 1, "en", uitest.Quiet)
	defer tt.Close()
	tt.Frame()
	before := len(tt.Remakes())
	light := bytes.Clone(tt.Image().Pix)
	theme.Apply(window, "", theme.Dark)
	tt.Frame()
	if bytes.Equal(light, tt.Image().Pix) || len(tt.Remakes()) != before {
		t.Fatal("palette change did not repaint the retained marks in place")
	}
	if len(tt.Untracked())+len(tt.OwnedWrites())+len(tt.StoreWrites())+len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v owned=%v store=%v static=%v", tt.Untracked(), tt.OwnedWrites(), tt.StoreWrites(), tt.StaticEffects())
	}
}

// The loading marks have their sizes and the progress role, ask for frames
// while they show, and for none with Reduce Motion, out of view or not
// built; while they move nothing is rebuilt.
func testLoadingMarks(t *testing.T) {
	show, marks, scrolled, builds := ui.NewSignal(true), ui.NewSignal(1), ui.NewSignal(false), 0
	tt := uitest.New(func(c *ui.Context) {
		builds++
		theme.Apply(c, "", theme.Dark)

		ui.ScrollView().Key("page").Style(s.Size(s.Fill), s.Background(func() s.Color { return theme.Of(c).Background }), s.Padding(20), s.Gap(8)).Children(func() {
			ui.Show(scrolled.Get, func() {
				ui.Box().Style(s.Height(600), s.Shrink(0))
			})
			ui.Show(show.Get, func() {
				ui.Dynamic(func() {
					for i := range marks.Get() {
						Loader(c, 12).Key(i).Label(fmt.Sprintf("loader %d", i))
					}
				})
				Busy(c).Label("busy")
				ui.Dynamic(func() {
					for st, name := range []string{Breathing: "breathing", Working: "working", Searching: "searching", Composing: "composing", Waiting: "waiting"} {
						Indicator(c, Thinking(st), 16).Key(name).Label(name)
					}
				})
			})
		})
	}, 300, 300, 1, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	settle := func() {
		tt.Frame()
		tt.Advance(70 * time.Millisecond)
	}
	settle()
	for name, size := range map[string]float32{"loader 0": 12, "busy": BusySize, "searching": 16, "working": 16, "breathing": 16, "composing": 16, "waiting": 16} {
		info, ok := tt.AccessByRole(ui.RoleProgress, name)
		if !ok || info.Bounds.W != size || info.Bounds.H != size {
			t.Errorf("%s: %+v, want a progress mark %v across", name, info.Bounds, size)
		}
	}
	if !motionDue(tt) {
		t.Fatal("the marks ask for no frame")
	}
	// A second of twenty loaders, at 60 samples/s (Advance
	// includes a 16 ms frame): the frame changes at the activity rate, and nothing is
	// rebuilt.
	marks.Set(20)
	settle()
	builds = 0
	frames, last := 0, append([]byte(nil), tt.Image().Pix...)
	for range 60 {
		tt.Advance(time.Second/60 - 16*time.Millisecond)
		if now := tt.Image().Pix; string(now) != string(last) {
			frames++
			last = append(last[:0], now...)
		}
	}
	t.Logf("20 loaders and the other marks for 1 s: %d frames, %d builds", frames, builds)
	if builds != 0 || frames < 30 {
		t.Errorf("a second of marks: %d frames, %d builds; want frames that only paint", frames, builds)
	}
	marks.Set(1)
	scrolled.Set(true)
	settle()
	if motionDue(tt) {
		t.Error("marks out of view ask for frames")
	}
	scrolled.Set(false)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle()
	if motionDue(tt) {
		t.Error("the marks move with Reduce Motion")
	}
	still := append([]byte(nil), tt.Image().Pix...)
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	if string(still) != string(tt.Image().Pix) {
		t.Error("the marks' pose changes with Reduce Motion")
	}
	tt.SetPreferences(ui.Preferences{})
	settle()
	if !motionDue(tt) {
		t.Error("the marks do not resume")
	}
	show.Set(false)
	settle()
	if motionDue(tt) {
		t.Error("a view without marks asks for frames")
	}
}

// loadingSheet writes, when $SAILRY_SNAPSHOTS is set, the frames the
// review's contact sheet takes from Kit: the marks considered for a running
// turn beside 14 DIP text at four moments, and the marks chosen in a busy
// button, a code block's header and rows with and without Level.
func loadingSheet(t *testing.T) {
	dir := os.Getenv("SAILRY_SNAPSHOTS")
	if dir == "" {
		t.Skip("SAILRY_SNAPSHOTS is not set")
	}
	save := func(tt *ui.Tester, name string) {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	considered := map[string]bool{"Swirl": true, "Pulse": true, "Ripple": true, "Linear dots": true, "Bouncing dots": true,
		"Ring": true, "Arc": true, "Circular dots": true, "Classic": true}
	for _, mode := range []theme.Mode{theme.Dark, theme.Light} {
		name := map[theme.Mode]string{theme.Dark: "dark", theme.Light: "light"}[mode]
		sheet := func(draw func(*ui.Context, *theme.Palette), w, h float32) *ui.Tester {
			return ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", mode)
				ui.Dynamic(func() { draw(c, theme.Of(c)) })
			}, w, h)
		}
		tt := sheet(func(c *ui.Context, p *theme.Palette) {
			ui.Row().Style(s.Size(s.Fill), s.Background(p.Background), s.Padding(12), s.Gap(12), s.Wrap(true), s.Align(s.Start)).Children(func() {
				for _, spinner := range loading.All() {
					if !considered[spinner.Name] {
						continue
					}
					ui.Column().Key(spinner.Name).Style(s.Width(150), s.Gap(2)).Children(func() {
						ui.Text(spinner.Name).Style(s.FontSize(10), s.TextColor(p.MutedForeground.Alpha(0.6)))
						ui.Row().Style(s.Gap(8), s.Height(24)).Children(func() {
							spinner.New(loading.Options{Size: 16, Color: p.MutedForeground})
							Level(c, ui.Text("正在思考 Thinking").Style(s.FontSize(14), s.SingleLine(true), s.TextColor(p.MutedForeground)), 14, "正在思考 Thinking")
						})
					})
				}
			})
		}, 820, 170)
		t.Cleanup(tt.Close)
		tt.SetScale(2)
		tt.Frame()
		for i := range 4 {
			tt.Advance(140 * time.Millisecond)
			save(tt, fmt.Sprintf("loading-candidates-%s-%d", name, i))
		}

		tt = sheet(func(c *ui.Context, p *theme.Palette) {
			ui.Column().Style(s.Size(s.Fill), s.Background(p.Background), s.Padding(16), s.Gap(12)).Children(func() {
				ui.Row().Key("busy").Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					PrimaryBusy(c, "保存", false, true).Key("primary")
					SecondaryBusy(c, "检查更新", true).Key("secondary")
					DangerBusy(c, "删除", true).Key("danger")
					BusyAction(c, "刷新").Key("action")
					Loader(c, 20)
					Loader(c, 14)
					LoaderIn(c, 12, p.Foreground)
				})
				ui.Row().Key("phases").Style(s.Gap(24)).Children(func() {
					for _, phase := range []struct {
						st    Thinking
						label string
					}{{Searching, "正在思考"}, {Composing, "正在回复"}, {Working, "等待 2 个子智能体"}, {Waiting, "等待处理"}} {
						ui.Row().Key(phase.label).Style(s.Gap(8), s.Height(24)).Children(func() {
							Indicator(c, phase.st, 16)
							Level(c, ui.Text(phase.label).Style(s.FontSize(14), s.SingleLine(true), s.TextColor(p.MutedForeground)), 14, phase.label)
						})
					}
				})
				for _, level := range []bool{false, true} {
					ui.Row().Key(level).Style(s.Gap(8), s.Height(24)).Children(func() {
						ui.Icon(icons.Help).Style(s.FontSize(16), s.Shrink(0), s.TextColor(p.Foreground))
						label := ui.Text("命令 Command").Style(s.FontSize(14), s.SingleLine(true), s.Shrink(0), s.TextColor(p.Foreground))
						span := ui.Span{Text: "make migrate", Style: s.Of(s.Font("monospace"), s.FontSize(13), s.TextColor(p.MutedForeground))}
						detail := ui.Spans([]ui.Span{span}).Style(s.SingleLine(true))
						note := "MyGo's centring"
						if level {
							Level(c, label, 14, "命令 Command")
							LevelSpan(c, detail, span, 14)
							note = "kit.Level"
						}
						ui.Text(note).Style(s.FontSize(10), s.TextColor(p.MutedForeground.Alpha(0.6)))
					})
				}
				ui.Column().Key("code").Style(s.Width(420)).Children(func() {
					Markdown(c, "```go\nfunc main() {\n\tfmt.Println(\"hello\")\n}\n```", MarkdownProps{Variant: Chat})
				})
			})
		}, 560, 290)
		tt.SetLocale("zh-CN")
		t.Cleanup(tt.Close)
		tt.SetScale(2)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		save(tt, "loading-kit-"+name)
	}
}

// Sample matching instants, independent of how often each version paints.
// Allow small differences at the antialiased edges of the trimmed strokes.
func TestActivityMarkShapes(t *testing.T) {
	for _, mark := range []struct {
		name      string
		draw      func(*ui.Context, float32, s.Color) ui.Element
		reference func(...loading.Options) ui.Element
	}{
		{"working", swirl, loading.Swirl},
		{"busy", busyRing, loading.Ring},
		{"waiting", waitingTrace, loading.Trace},
	} {
		t.Run(mark.name, func(t *testing.T) {
			const size = 16
			ink := s.RGB(255, 255, 255)
			var actualMark, referenceMark ui.Element
			tt := ui.NewTesterWith(func() {
				c := ui.Current()
				ui.Row().Style(s.Background(s.RGB(0, 0, 0))).Children(func() {
					actualMark = mark.draw(c, size, ink).Key("kit")
					referenceMark = mark.reference(loading.Options{Size: size, Color: ink}).Key("reference")
				})
			}, 2*size, size, ui.TesterOptions{Now: time.Unix(1, 0)})
			t.Cleanup(tt.Close)
			tt.SetScale(2)
			for i := range 25 {
				if i == 24 {
					tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				}
				// Both renderers must sample exactly this timestamp even though
				// their normal repaint cadences differ.
				actualMark.Repaint()
				referenceMark.Repaint()
				tt.Frame()
				img := tt.Image()
				total, diff := 0, 0
				for y := range size * 2 {
					for x := range size * 2 {
						actual, expected := int(img.RGBAAt(x, y).R), int(img.RGBAAt(x+size*2, y).R)
						total += expected
						diff += max(actual, expected) - min(actual, expected)
					}
				}
				if total == 0 || diff > total/25 {
					t.Fatalf("phase %d: difference %d on %d reference intensity", i, diff, total)
				}
				tt.Advance(68 * time.Millisecond)
			}
		})
	}
}
