package conversation

import (
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// jump is Kit MessageScroller's button: it shows while the transcript is
// scrolled off its end, with no threshold, as any scroll up stops the list
// following its end. It fades in over 200 ms with an ease-out cubic as it
// rises from 8 to 16 DIPs above the bottom of what shows of the transcript,
// above DIPs over the list's own where a dock floats there, and a click
// shows the end at once, which follows it again. It centers beside the
// transcript's aside, as the turns do.
//
// AtEnd is a native reactive read. Scrolling within the middle of the
// transcript never changes the button or remounts a row.
func jump(c *ui.Context, l *transcriptList, reserve *ui.Signal[float32]) {
	m := l.mount
	ready := ui.NewSignal(false)
	ui.AfterFrame(func() { ready.Set(true) })
	visible := func() bool { m.revision.Get(); return ready.Get() && len(m.turns) > 0 && !l.layout.AtEnd() }
	fade := ui.AnimateTo(func() float32 {
		if visible() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: kit.Fast, Ease: kit.EaseOutCubic})
	shown := ui.NewMemo(func() bool { return fade.Get() > 0 })
	ui.Dynamic(func() {
		if !shown.Get() {
			return
		}
		p := theme.Of(c)
		label := i18n.T(c, "turn_latest")
		ui.Row().Key("jump").Style(st.Position(st.Absolute), st.Left(0), st.Right(m.aside), st.Justify(st.Center), st.Bottom(func() float32 { return reserve.Get() + 8 + 8*fade.Get() }), st.Opacity(fade.Get)).Children(func() {
			b := ui.ButtonBase().Key("latest")
			kit.Tooltip(c, b, label)
			b.Label(label).Style(st.Size(32), st.Radius(16), st.BorderWidth(1), st.BorderColor(p.Border), st.Background(p.Background), st.TextColor(p.Foreground), st.Align(st.Center), st.Justify(st.Center), st.Cursor(st.CursorPointer), st.Hover(st.Background(p.Hover))).Disabled(func() bool { return !visible() }).Children(func() { ui.Icon(icons.ArrowDown).Style(st.FontSize(16)) }).OnClick(l.jumpToLatest)
		})
	})
}
