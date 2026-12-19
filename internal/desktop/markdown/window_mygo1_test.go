//go:build mygo1

package markdown

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func testWindow(t *testing.T, build func(*ui.Context), w, h int) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func() { build(ui.Current()) }, float32(w), float32(h))
	t.Cleanup(tt.Close)
	return tt
}

func testView(_ *ui.Context, src string, o *Options) ui.Element { return View(src, o).Element }
func testMove(t *ui.Tester, x, y float32)                       { t.MoveTo(ui.Point{X: x, Y: y}) }
func testClick(t *ui.Tester, x, y float32)                      { t.ClickAt(ui.Point{X: x, Y: y}) }

func tableWindow(t *testing.T, src string, o *Options, w int) (*ui.Tester, func() ui.Rect) {
	t.Helper()
	var el ui.Element
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Percent(100)), s.Height(s.Percent(100))).Children(func() { el = View(src, o).Element })
	}, float32(w), 240)
	t.Cleanup(tt.Close)
	return tt, el.LayoutBounds
}

func effectWindow(t *testing.T, src string, o *Options) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func() {
		ui.Row().Style(s.Width(s.Percent(100)), s.Height(s.Percent(100))).Children(func() {
			ui.Box().Style(s.Width(200), s.Height(s.Percent(100)))
			ui.Column().Style(s.Grow(1), s.Height(s.Percent(100))).Children(func() {
				ui.Box().Style(s.Height(80), s.Width(s.Percent(100)))
				ui.List([]int{0}, func(i int) int { return i }, func(_ int, _ ui.ListRow) { View(src, o).Key("item") }).Style(s.Grow(1), s.Width(s.Percent(100))).Effect(identityEffect{}).Cache()
			})
		})
	}, 600, 300)
	t.Cleanup(tt.Close)
	return tt
}

func exitWindow(t *testing.T, src string, o *Options) (*ui.Tester, func()) {
	t.Helper()
	shown := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Percent(100)), s.Height(s.Percent(100))).Children(func() {
			ui.Show(shown, func() {
				ui.Column().Key("reply").Style(s.Width(s.Percent(100)), s.Exit(s.Opacity(.5)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond}})).Children(func() { View(src, o) })
			})
		})
	}, 420, 120)
	t.Cleanup(tt.Close)
	return tt, func() { shown.Set(false) }
}
