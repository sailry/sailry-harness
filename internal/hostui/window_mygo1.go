//go:build mygo1

package hostui

import (
	"sync/atomic"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/toast"
)

// Workers only post a wakeup. Read the latest snapshot on the UI thread so
// overlapping checks and latency probes can't deliver snapshots out of order.
type windowUpdates struct{ current atomic.Pointer[windowBinding] }
type windowBinding struct {
	c       *ui.Context
	refresh func()
	pending atomic.Bool
}

func (u *windowUpdates) notify(_ *mygo.Window) {
	if b := u.current.Load(); b != nil && b.pending.CompareAndSwap(false, true) {
		b.c.Post(func() {
			// Re-arm before taking the snapshot: a change during the read
			// must schedule another pass, not be lost to this one.
			b.pending.Store(false)
			if u.current.Load() == b {
				b.refresh()
			}
		})
	}
}

func bindWindow[T any](c *ui.Context, u *windowUpdates, snapshot func() T, render func(*ui.Context, *ui.Store[T])) {
	var model *ui.Store[T]
	b := &windowBinding{c: c, refresh: func() { model.Set(snapshot()) }}
	u.current.Store(b)
	ui.OnCleanup(func() { u.current.CompareAndSwap(b, nil) })
	model = ui.NewStore(snapshot())
	render(c, model)
}

type hostView struct{ *ui.Context }

func hostWindow(c *ui.Context, body func(hostView)) {
	theme.Apply(c, theme.BuiltinID, theme.System)
	BindLocale(c)
	v := hostView{c}
	ui.Column().Style(s.Size(s.Fill), s.Background(v.background), s.TextColor(v.foreground), s.FontSize(MinimumFontSize)).Children(func() {
		body(v)
		toast.Host(c)
	})
}

// Method values bind the shared theme tokens without remounting controls on
// appearance changes. Locale lookups are bindings for the same reason.
func (v hostView) palette() *theme.Palette { return theme.Of(v.Context) }
func (v hostView) background() s.Color     { return v.palette().Background }
func (v hostView) foreground() s.Color     { return v.palette().Foreground }
func (v hostView) surface() s.Color        { return v.palette().Surface }
func (v hostView) border() s.Color         { return v.palette().Border }
func (v hostView) primary() s.Color        { return v.palette().Primary }
func (v hostView) muted() s.Color          { return v.palette().MutedForeground }
func (v hostView) success() s.Color        { return v.palette().Success }
func (v hostView) warning() s.Color        { return v.palette().Warning }
func (v hostView) danger() s.Color         { return v.palette().Danger }
func (v hostView) radius() float32         { return v.palette().Radius }
func (v hostView) largeRadius() float32    { return v.palette().RadiusLg }
func (v hostView) text(key string, args ...any) func() string {
	return func() string { return Text(v.Context, key, args...) }
}
func (v hostView) graphic(svg *ui.SVG, size float32) {
	ui.Image(func() ui.ImageSource { return svg.WithDark(v.palette().Dark) }).Style(s.Size(size), s.NoShrink(true))
}
func (v hostView) card() s.Attr {
	return s.Of(s.Width(s.Fill), s.Radius(v.largeRadius), s.Background(v.surface), s.BorderWidth(1), s.BorderColor(v.border))
}
func tint(color func() s.Color, alpha float32) func() s.Color {
	return func() s.Color { return color().Alpha(alpha) }
}

func chooseColor(on func() bool, yes, no func() s.Color) func() s.Color {
	return func() s.Color {
		if on() {
			return yes()
		}
		return no()
	}
}

func (v hostView) button(key string, primary bool, icon func() *ui.SVG, label func() string, disabled func() bool, click func()) {
	b := ui.ButtonBase().Key(key).Label(label).OnClick(click).Style(s.Height(38), s.Radius(v.radius), s.Gap(8), s.Cursor(s.CursorPointer))
	if disabled != nil {
		b.Disabled(disabled).Style(s.Disabled(s.Cursor(s.CursorDefault)))
	}
	b.DimDisabled(!primary).Style(s.Dynamic(func() s.Attr {
		p := v.palette()
		if !primary {
			return s.Of(s.PaddingX(14), s.BorderWidth(1), s.BorderColor(p.Border),
				s.Background(p.ButtonSecondary), s.TextColor(p.ButtonSecondaryForeground),
				s.Hover(s.Background(p.ButtonSecondaryHover)), s.Pressed(s.Background(p.ButtonSecondaryActive)))
		}
		inactive := p.Active
		if p.Dark {
			inactive = p.ButtonPrimary.Alpha(.2)
		}
		return s.Of(s.PaddingX(16), s.Background(p.ButtonPrimary), s.TextColor(p.OnPrimary),
			s.Hover(s.Background(p.ButtonPrimaryHi)), s.Pressed(s.Background(p.ButtonPrimaryActive)),
			s.Disabled(s.TextColor(p.MutedForeground.Alpha(.6)), s.Background(inactive)))
	}))
	b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Size(16)).PassThrough(true)
		}
		ui.Text(label).Style(s.FontSize(16), s.SingleLine(true))
	})
}
