//go:build !mygo1

package picker

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// bench is a picker in a window of its own, and the host it browses.
type bench struct {
	t  *testing.T
	s  *State
	tt *ui.Tester
	// demo shows the frames as the demo's; palette is the frame's.
	demo    bool
	palette *theme.Palette
}

func newBench(t *testing.T, o Options) *bench {
	t.Helper()
	b := &bench{t: t, s: &State{}}
	b.tt = ui.NewTesterWith(func(c *ui.Context) {
		theme.Apply(c, theme.BuiltinID, theme.Light)
		kit.SetDemo(c, b.demo)
		b.palette = theme.Of(c)
		b.s.View(c)
		kit.ToastHost(c)
	}, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	b.tt.SetLocale("en")
	if o.Title == "" {
		o.Title, o.Confirm = "directory_title", "directory_title"
	}
	b.s.Open(o)
	b.tt.Frame()
	b.settle()
	return b
}

// control is the topmost control of a role named name.
func (b *bench) control(name string, roles ...ui.Role) (ui.AccessInfo, bool) {
	all := b.tt.AccessAll()
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Name == name && slices.Contains(roles, all[i].Role) {
			return all[i], true
		}
	}
	return ui.AccessInfo{}, false
}

type testInk = ui.Color

func (b *bench) idle() bool              { return !b.tt.FramePending() }
func (b *bench) windowSize(w, h int)     { b.tt.SetSize(w, h); b.settle() }
func (b *bench) scrollDown(r ui.Rect)    { b.tt.Wheel(r.X+r.W/2, r.Y+r.H/2, 0, 4000); b.settle() }
func (b *bench) scrollToRow(i int)       { b.s.list.ScrollTo(i, ui.Start); b.settle() }
func (b *bench) enterFilter(text string) { b.s.filter = text; b.tt.Frame() }
func (b *bench) toggleHidden()           { b.s.Hidden = !b.s.Hidden; b.tt.Frame() }
func (b *bench) markDemo()               { b.demo = true; b.settle() }
func (b *bench) addRow(name string) {
	b.t.Helper()
	if err := b.tt.ClickWith(ui.Cmd, name); err != nil {
		b.t.Fatal(err)
	}
}
func (b *bench) hover(x, y float32) { b.tt.Move(x, y) }
func (b *bench) tap(x, y float32)   { b.tt.ClickAt(x, y) }
func (b *bench) doubleTap(x, y float32) {
	b.tt.ClickAt(x, y)
	b.tt.ClickAt(x, y)
	b.settle()
}
func (b *bench) dragTitle(x, y, dx, dy float32) {
	b.tt.Press(x, y)
	b.tt.Move(x+dx, y+dy)
	b.tt.Frame()
	b.tt.Release(x+dx, y+dy)
	b.settle()
}
