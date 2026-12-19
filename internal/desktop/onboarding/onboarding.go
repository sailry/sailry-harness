//go:build !mygo1

// Package onboarding is the welcome guide: the first launch's dialog with the
// brand banner and the providers' picker.
package onboarding

import (
	"cmp"
	_ "embed"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Width is the guide's width, less 48 in a narrower window.
const Width = 560

// Guide is the welcome guide's state.
type Guide struct {
	Open bool
	// Seen is whether the guide was dismissed once: it opens at launch while
	// false.
	Seen bool
}

//go:embed aurora.svg
var auroraSource []byte

var aurora = sync.OnceValue(func() *ui.SVG { return ui.MustParseSVG(auroraSource) })

// View keeps the localized product identity and picker independent of the
// artwork. The banner grows with wrapped text inside the scrollable guide.
func View(c *ui.Context, g *Guide, name string, mark *ui.SVG, hideBranding bool, picker func()) {
	if !g.Open {
		return
	}
	p := theme.Of(c)
	w, h := c.Size()
	title := i18n.T(c, "onboarding_title", "app", cmp.Or(name, i18n.T(c, "app")))
	panel := kit.BareDialog(c.Key("welcome"), &g.Open, func() {
		ui.Scroll(c.Key("guide")).Grow(1).Shrink(1).Children(func() {
			ui.Column(c.Key("banner")).FillWidth().MinHeight(180).Justify(ui.Center).AlignItems(ui.Center).
				Padding(24, 36).Radius(p.RadiusLg, p.RadiusLg, 0, 0).
				LinearGradient(theme.Welcome.Banner).Children(func() {
				ui.Image(c.Key("aurora"), aurora()).Absolute().Top(0).Right(0).Bottom(0).Left(0).
					Fit(ui.Cover).Radius(p.RadiusLg, p.RadiusLg, 0, 0).ZIndex(-1).PassThrough()
				if !hideBranding {
					if mark != nil {
						ui.Image(c, mark).Size(50, 50).Fit(ui.Contain).Margin(0, 0, 9, 0)
					} else {
						ui.Icon(c, icons.SailryMark).FontSize(50).Margin(0, 0, 9, 0).TextColor(theme.Welcome.Text)
					}
				}
				ui.Text(c, title).FontSize(24).TextAlign(ui.Center).TextColor(theme.Welcome.Text)
				ui.Text(c, i18n.T(c, "onboarding_description")).FontSize(kit.RowFont).TextAlign(ui.Center).Margin(6, 0, 0, 0).TextColor(theme.Welcome.Description)
			})
			ui.Column(c.Key("picker")).FillWidth().Padding(20, 28, 26, 28).Children(picker)
		})
		x := kit.IconButton(c.Key("close"), icons.Close, i18n.T(c, "close"), 32, false).TextColor(theme.Welcome.Text).OnClick(func() { g.Open = false })
		x.Absolute().Top(12).Right(12)
	})
	if panel != (ui.Element{}) {
		panel.Padding(0).Gap(0).Width(min(Width, max(w-48, 0))).MaxHeight(h*0.85).Border(1, p.Border).Radius(p.RadiusLg).Label(title)
	}
	if !g.Open {
		g.Seen = true
	}
}
