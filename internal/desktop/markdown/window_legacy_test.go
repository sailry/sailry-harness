//go:build !mygo1

package markdown

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func testWindow(t *testing.T, build func(*ui.Context), w, h int) *ui.Tester {
	t.Helper()
	return ui.NewTester(build, w, h)
}

func testMove(t *ui.Tester, x, y float32)                     { t.Move(x, y) }
func testClick(t *ui.Tester, x, y float32)                    { t.ClickAt(x, y) }
func testView(c *ui.Context, s string, o *Options) ui.Element { return View(c, s, o) }

func effectWindow(t *testing.T, src string, o *Options) *ui.Tester {
	t.Helper()
	var listState ui.ListState
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(200).FillHeight()
			ui.Column(c).Grow(1).FillHeight().Children(func() {
				ui.Box(c).FillWidth().Height(80)
				ui.List(c, &listState, 1, func(_ int) {
					View(c.Key("item"), src, o)
				}).Fill().Effect(identityEffect{}).Cache()
			})
		})
	}, 600, 300)
	return tt
}

func exitWindow(t *testing.T, src string, o *Options) (*ui.Tester, func()) {
	t.Helper()
	shown := true
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			if shown {
				ui.Column(c.Key("reply")).FillWidth().Transition(ui.ElementTransition{
					Duration: 200 * time.Millisecond, Exit: &ui.Motion{Opacity: 0.5},
				}).Children(func() {
					View(c, src, o)
				})
			}
		})
	}, 420, 120)
	return tt, func() { shown = false }
}

func tableWindow(t *testing.T, src string, o *Options, w int) (*ui.Tester, func() ui.Rect) {
	t.Helper()
	var bounds ui.Rect
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { bounds = View(c, src, o).LayoutBounds() }) }, w, 240)
	return tt, func() ui.Rect { return bounds }
}
