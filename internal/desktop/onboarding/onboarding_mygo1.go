//go:build mygo1

// Package onboarding presents the first-launch welcome guide.
package onboarding

import (
	"cmp"
	_ "embed"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

const Width = 560

type Guide struct {
	Open, Seen bool
	open       *ui.Signal[bool]
}

// SetOpen updates the mounted dialog as well as the persisted window state.
func (g *Guide) SetOpen(open bool) {
	g.Open = open
	if g.open != nil {
		g.open.Set(open)
	}
}

//go:embed aurora.svg
var auroraSource []byte

var aurora = sync.OnceValue(func() *ui.SVG { return ui.MustParseSVG(auroraSource) })

func View(c *ui.Context, g *Guide, name string, mark *ui.SVG, hideBranding bool, picker func()) {
	open := ui.NewSignal(g.Open)
	g.open = open
	ui.OnCleanup(func() {
		if g.open == open {
			g.open = nil
		}
	})
	ui.Watch(open.Get, func(now, was bool) {
		g.Open = now
		if was && !now {
			g.Seen = true
		}
	})
	size := c.Size()
	title := func() string { return i18n.T(c, "onboarding_title", "app", cmp.Or(name, i18n.T(c, "app"))) }
	kit.BareDialog(c, open, func(panel ui.Element) {
		panel.Key("welcome").Label(title).Style(s.Padding(0), s.Gap(0), s.BorderWidth(1), s.Dynamic(func() s.Attr {
			p, room := theme.Of(c), size.Get()
			return s.Of(s.Width(min(Width, max(room.Width-48, 0))), s.MaxHeight(room.Height*.85), s.BorderColor(p.Border), s.Radius(p.RadiusLg))
		}))
		round := s.Dynamic(func() s.Attr {
			r := theme.Of(c).RadiusLg
			return s.Radius(r, r, 0, 0)
		})
		ui.ScrollView().Key("guide").Style(s.Grow(1), s.Shrink(1)).Children(func() {
			ui.Column().Key("banner").Style(s.Width(s.Fill), s.MinHeight(180), s.Justify(s.Center), s.Align(s.Center), s.Padding(24, 36), round, ui.GradientFill(theme.Welcome.Banner)).Children(func() {
				ui.Image(aurora()).Fit(ui.Cover).Key("aurora").PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0), round, s.ZIndex(-1))
				if !hideBranding {
					if mark != nil {
						ui.Image(mark).Fit(ui.Contain).Style(s.Size(50), s.MarginBottom(9))
					} else {
						ui.Icon(icons.SailryMark).Style(s.FontSize(50), s.MarginBottom(9), s.TextColor(theme.Welcome.Text))
					}
				}
				ui.Text(title).Style(s.FontSize(24), s.TextAlign(s.Center), s.TextColor(theme.Welcome.Text))
				ui.Text(func() string { return i18n.T(c, "onboarding_description") }).Style(s.FontSize(kit.RowFont), s.TextAlign(s.Center), s.MarginTop(6), s.TextColor(theme.Welcome.Description))
			})
			ui.Column().Key("picker").Style(s.Width(s.Fill), s.Padding(20, 28, 26, 28)).Children(picker)
		})
		kit.IconButton(c, icons.Close, i18n.T(c, "close"), 32, false).Key("close").Style(s.TextColor(theme.Welcome.Text), s.Position(s.Absolute), s.Top(12), s.Right(12)).OnClick(func() { open.Set(false) })
	})
}
