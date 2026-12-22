package crychic

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

type Connection uint8

const (
	Online Connection = iota
	Reconnecting
	Offline
)

// ConnectionStatus owns the pulse only while the link is reconnecting.
func ConnectionStatus(c *ui.Context, state func() Connection) {
	label := func() string {
		key := [...]string{"live_connected", "connection_connecting", "connections_offline"}[state()]
		return i18n.T(c, key)
	}
	ui.Row().Role(ui.RoleStatus).Label(label).Style(s.NoShrink(true), s.AlignSelf(s.Center), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.DynamicOn(state, func(current Connection) {
			dot := ui.Box().Style(s.Size(8), s.Radius(4))
			switch current {
			case Online:
				dot.Style(s.Background(s.Palette.Success))
			case Offline:
				dot.Style(s.Background(s.Palette.TextMuted))
			case Reconnecting:
				pulse := ui.Loop(time.Second, ui.Bounce(ui.EaseInOut))
				dot.Style(s.Background(s.Palette.Warning), s.Dynamic(func() s.Attr { return s.Opacity(0.35 + 0.65*pulse.Get()) }))
			}
		})
		ui.Text(label).Style(s.FontSize(14))
	})
}

// KeyCap is decorative: focus and activation stay on the enclosing recorder.
func KeyCap(c *ui.Context, label string, pressed bool) {
	cap := ui.Row().Style(s.NoShrink(true), s.Font("monospace"), s.FontSize(14),
		s.Padding(4, 8), s.Background(s.Palette.Surface), s.BorderColor(s.Palette.Border),
		s.BorderWidth(1, 1, 2, 1), s.Dynamic(func() s.Attr { return s.Radius(c.Theme().Radius) }))
	if pressed {
		press := ui.Keyframes([]ui.Keyframe{
			{}, {At: 60 * time.Millisecond, Value: 2, Ease: ui.EaseOut},
			{At: 160 * time.Millisecond, Ease: ui.EaseOut},
		})
		cap.Style(s.Dynamic(func() s.Attr { return s.Translate(0, press.Get()) }))
	}
	cap.Children(func() { ui.Text(label) })
}
