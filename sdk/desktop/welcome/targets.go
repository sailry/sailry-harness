package welcome

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop"
	"github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
	"github.com/sailry/sailry-harness/sdk/desktop/theme"
)

func destinationsFor(targets []desktop.WelcomeTarget, pinned *desktop.WelcomeTarget) []desktop.WelcomeTarget {
	seen := make(map[string]bool, len(targets))
	if pinned != nil {
		seen[pinned.ID] = true
	}
	valid := make([]desktop.WelcomeTarget, 0, len(targets))
	for _, t := range targets {
		if t.ID == "" || t.Label == "" || t.Open == nil || seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		valid = append(valid, t)
	}
	return valid
}

func destinations(c *ui.Context, width float32, w desktop.WelcomeContext, pinned *desktop.WelcomeTarget) {
	p := theme.Of(c)
	tile, gap := float32(108), float32(8)
	if width < 710 {
		tile, gap = 82, 4
	}
	available := width
	if pinned != nil {
		available -= tile + 36
	}
	slots := min(4, len(w.Targets), max(1, int((available-gap)/(tile+gap))))
	viewport := float32(slots)*(tile+gap) - gap
	ui.Row(c.Key("destinations")).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Gap(gap).Margin(22, 0, 0, 0).Children(func() {
		if pinned != nil {
			target(c.Key("pinned"), *pinned, min(91, tile), w.TargetID == pinned.ID)
			ui.Box(c).Size(1, 42).MarginX(gap).Background(p.Separator())
		}
		scroll := ui.ScrollHorizontal(c.Key("contacts")).Size(viewport, 90).Scrollbars(false)
		pos := ui.Local(scroll, "position", func() ui.ScrollState { return ui.ScrollState{} })
		if slots < len(w.Targets) {
			fade := min(float32(.15), 22/viewport)
			scroll.MaskLinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
				{At: 0}, {At: fade, Color: p.Foreground}, {At: 1 - fade, Color: p.Foreground}, {At: 1},
			}})
		}
		// Reveal a destination selected from the sidebar, without pinning it
		// in view when the user scrolls away to find another contact.
		type reveal struct {
			index int
			width float32
		}
		previous := ui.Local(scroll, "active", func() reveal { return reveal{index: -1} })
		active := -1
		for i, t := range w.Targets {
			if t.ID == w.TargetID {
				active = i
				break
			}
		}
		current := reveal{active, viewport}
		if active >= 0 && *previous != current {
			x := float32(active) * (tile + gap)
			pos.X = min(x, max(pos.X, x+tile-viewport))
		}
		*previous = current
		scroll.TrackScroll(pos).HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputScroll || ev.DX != 0 || ev.DY == 0 || pos.MaxX <= 0 {
				return false
			}
			pos.X = min(pos.MaxX, max(0, pos.X+ev.DY))
			return true
		}).Children(func() {
			ui.Row(c).Gap(gap).Children(func() {
				for _, t := range w.Targets {
					target(c.Key(t.ID), t, tile, t.ID == w.TargetID)
				}
			})
		})
	})
}

func target(c *ui.Context, t desktop.WelcomeTarget, width float32, selected bool) {
	p := theme.Of(c)
	button := ui.Column(c).Size(width, 90).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).Gap(9).Radius(15).
		Role(ui.RoleButton).Label(t.Label).Selected(selected).Cursor(ui.CursorPointer)
	if !selected {
		button.OnClick(t.Open)
	}
	color := p.MutedForeground
	if button.Hovered() || selected {
		color = p.Foreground
	}
	bg := ui.Transparent
	if selected {
		bg = p.Tokens.FillTertiary.Over(p.Background)
	} else if button.Hovered() {
		bg = p.Hover
	}
	progress := hoverProgress(button, 210*time.Millisecond)
	button.Background(bg).Children(func() {
		ui.Box(c).Size(38, 40).Translate(0, -4*progress).Rotate(-6 * progress).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			if t.Avatar != nil {
				t.Avatar(c, 38)
			} else {
				ui.Text(c, string([]rune(t.Label)[0])).FontSize(controls.RowFont).TextColor(color)
			}
			if selected {
				// Paint an opaque halo so the avatar cannot bleed through the check.
				ui.Box(c).Absolute().Right(-6).Bottom(-2).Size(18, 18).Radius(9).Background(bg).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Box(c).Size(14, 14).Radius(7).Background(p.Primary).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						ui.Icon(c, icons.Check).FontSize(controls.BadgeFont).TextColor(p.PrimaryForeground)
					})
				})
			}
		})
		ui.Text(c, t.Label).FontSize(controls.RowFont).TextColor(color).FillWidth().TextAlign(ui.Center).SingleLine().Ellipsis("…")
	})
}
