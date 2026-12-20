package welcome

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop"
	"github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
	"github.com/sailry/sailry-harness/sdk/desktop/theme"
)

type targetLayout struct {
	tile, gap, viewport float32
	slots               int
}

func destinations(c *ui.Context, width func() float32, w desktop.WelcomeContext, pinned *desktop.WelcomeTarget) {
	layout := ui.NewMemo(func() targetLayout {
		available := width()
		tile, gap := float32(108), float32(8)
		if available < 710 {
			tile, gap = 82, 4
		}
		if pinned != nil {
			available -= tile + 36
		}
		slots := min(4, len(w.Targets), max(1, int((available-gap)/(tile+gap))))
		return targetLayout{tile, gap, float32(slots)*(tile+gap) - gap, slots}
	})
	gap := func() float32 { return layout.Get().gap }
	tile := func() float32 { return layout.Get().tile }
	ui.Row().Key("destinations").Style(s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Gap(gap), s.Margin(22, 0, 0, 0)).Children(func() {
		if pinned != nil {
			target(c, "pinned", *pinned, func() float32 { return min(91, tile()) }, w.TargetID == pinned.ID)
			ui.Box().Style(s.Size(1, 42), s.MarginX(gap), s.Background(func() s.Color { return theme.Of(c).Separator() }))
		}
		pos := ui.NewScrollState()
		scroll := ui.Row().Key("contacts").Style(s.Overflow(s.ScrollX), s.Width(func() float32 { return layout.Get().viewport }), s.Height(90), s.Gap(gap)).Scrollbars(false).TrackScroll(pos)
		ui.Effect(func() {
			l := layout.Get()
			if l.slots == len(w.Targets) {
				scroll.Mask()
				return
			}
			fade := min(float32(.15), 22/l.viewport)
			ink := theme.Of(c).Foreground
			scroll.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
				{At: 0}, {At: fade, Color: ink}, {At: 1 - fade, Color: ink}, {At: 1},
			}}})
		})
		// The apply phase reads the offset untracked: reveal once on selection
		// or a viewport change, not every time the user scrolls away.
		active := slices.IndexFunc(w.Targets, func(t desktop.WelcomeTarget) bool { return t.ID == w.TargetID })
		if active >= 0 {
			ui.Watch(layout.Get, func(l, _ targetLayout) {
				x := float32(active) * (l.tile + l.gap)
				pos.ScrollTo(min(x, max(pos.X(), x+l.tile-l.viewport)), 0)
			})
		}
		scroll.OnScroll(func(ev ui.ScrollEvent) bool {
			if ev.DX != 0 || ev.DY == 0 || pos.MaxX() <= 0 {
				return false
			}
			x := pos.X()
			next := min(pos.MaxX(), max(0, x+ev.DY))
			if next == x {
				return false
			}
			pos.ScrollTo(next, 0)
			return true
		}).Children(func() {
			for _, t := range w.Targets {
				target(c, t.ID, t, tile, t.ID == w.TargetID)
			}
		})
	})
}

var avatarLift = ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 210 * time.Millisecond, Ease: liftEase}})

func target(c *ui.Context, key string, t desktop.WelcomeTarget, width func() float32, selected bool) {
	hover := ui.NewSignal(false)
	button := ui.Column().Key(key).Role(ui.RoleButton).Label(t.Label).AccessSelected(selected).OnHover(hover.Set)
	if !selected {
		button.Focusable().OnClick(t.Open)
	}
	ink := func() s.Color {
		p := theme.Of(c)
		if selected || hover.Get() {
			return p.Foreground
		}
		return p.MutedForeground
	}
	background := func() s.Color {
		p := theme.Of(c)
		if selected {
			return p.Tokens.FillTertiary.Over(p.Background)
		}
		if hover.Get() {
			return p.Hover
		}
		return s.Transparent
	}
	button.Style(s.Width(width), s.Height(90), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(9), s.Radius(15), s.Cursor(s.CursorPointer), s.Background(background)).Children(func() {
		ui.Box().Style(s.Size(38, 40), s.Align(s.Center), s.Justify(s.Center), avatarLift,
			s.When(func() bool { return hover.Get() || button.FocusVisible() }, s.Y(-4), s.Rotate(-6)),
		).Children(func() {
			if t.Avatar != nil {
				t.Avatar(c, 38)
			} else {
				ui.Text(string([]rune(t.Label)[0])).Style(s.FontSize(controls.RowFont), s.TextColor(ink))
			}
			if selected {
				// The opaque halo prevents the avatar showing through the check.
				ui.Box().Style(s.Position(s.Absolute), s.Right(-6), s.Bottom(-2), s.Size(18), s.Radius(9), s.Background(background), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Box().Style(s.Size(14), s.Radius(7), s.Background(func() s.Color { return theme.Of(c).Primary }), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Icon(icons.Check).Style(s.FontSize(controls.BadgeFont), s.TextColor(func() s.Color { return theme.Of(c).PrimaryForeground }))
					})
				})
			}
		})
		ui.Text(t.Label).Style(s.FontSize(controls.RowFont), s.TextColor(ink), s.Width(s.Fill), s.TextAlign(s.Center), s.SingleLine(true), s.Ellipsis("…"))
	})
}
