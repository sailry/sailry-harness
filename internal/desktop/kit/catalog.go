//go:build !mygo1

package kit

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// CatalogBanner keeps the artwork behind the trailing side of the page
// heading. Its decoded image belongs to this section and theme only.
func CatalogBanner(c *ui.Context, scene, title string, content func()) ui.Element {
	p := theme.Of(c)
	palette := p.CatalogCoast(scene)
	base := ui.Hex(palette.Base)
	h := float32(172)
	switch scene {
	case "market", "plugins", "skills", "media", "memory":
		h = 124
	}
	box := ui.Column(c.Key("coast")).FillWidth().MinHeight(h).Radius(p.RadiusLg).Padding(20, 28).Gap(10).Justify(ui.Center).Background(base)
	animate := moving(c)
	art := *ui.Local(box, palette, palette.Artwork)
	return box.Draw(func(pt *ui.Painter, r ui.Rect) {
		if art == nil || r.W < 300 {
			return
		}
		scale := r.H / 172
		width := scale * 780
		// Keep the lighthouse inside the right edge on narrow screens.
		crop := min(72*scale, max(0, width-r.W*.76)*.55)
		artRect := ui.Rect{X: r.X + r.W - width + crop, Y: r.Y, W: width, H: r.H}
		pt.Clip(r, p.RadiusLg, func() {
			pt.Image(art, artRect, ui.FillBox)
			coastLights(pt, artRect, animate)
			// Shade the cropped landscape behind the labels on narrower windows.
			end := min(1, max(.65, 590/r.W))
			start := max(end*.40, (artRect.X-r.X+1)/r.W)
			end = max(end, min(1, start+.2))
			pt.FillGradient(r, ui.LinearGradient{From: base, To: base.Alpha(0), Angle: 90, Start: start, End: end}, 0)
		})
	}).Children(func() {
		ui.Text(c, title).FontSize(26).TextColor(p.SurfaceTitle).SingleLine().Ellipsis("…")
		if content != nil {
			content()
		}
	})
}

// The light and reflections use the artwork's coordinates, including when
// the banner crops the sides. Only visible artwork schedules another paint.
func coastLights(pt *ui.Painter, r ui.Rect, animate bool) {
	if v := visibleMotionRect(pt, r); v.W <= 0 || v.H <= 0 {
		return
	}
	phase := float64(0)
	if animate {
		pt.AnimationFrameRate(15)
		now := pt.Now()
		const loop = 12 * time.Second
		phase = float64(now.Sub(now.Truncate(loop))) / float64(loop) * 2 * math.Pi
	}
	scale := r.W / 780
	x := func(a float32) float32 { return r.X + a*scale }
	y := func(a float32) float32 { return r.Y + a*scale }
	light := theme.OnTint
	sweep := float32(math.Sin(phase))
	var beam ui.Path
	beam.MoveTo(x(653), y(61)).LineTo(x(468), y(44+27*sweep)).LineTo(x(468), y(80+27*sweep)).LineTo(x(653), y(65)).Close()
	warm := light.Mix(theme.Tints[3][0], .32)
	pt.FillPathGradient(&beam, ui.LinearGradient{From: warm.Alpha(0), To: warm.Alpha(.44), Angle: 90})
	pt.Fill(ui.Rect{X: x(653), Y: y(60), W: 7 * scale, H: 6 * scale}, light.Alpha(.52+.38*sweep), 1)
	moon := float32(555)
	for i := range 23 {
		a := phase*2 + float64(i)*2.4
		depth := float32(i) * 2.4
		dx := float32(math.Sin(a))*6 + float32(math.Cos(float64(i)*3.7))*(6+depth*.48)
		opacity := float32(.5 + .48*math.Cos(a+phase))
		pt.Fill(ui.Rect{X: x(moon + dx - 5), Y: y(113 + depth), W: (4 + opacity*11) * scale, H: scale}, light.Alpha(.76*opacity), 0)
	}
	for i := range 9 {
		starX, starY := x(float32(262+(i*193)%494)), y(float32(8+(i*71)%42))
		alpha := float32(math.Pow((1+math.Sin(phase*3+float64(i)*3.8))*.5, 5))
		if alpha < .04 {
			continue
		}
		pt.Fill(ui.Rect{X: starX - 2*scale, Y: starY, W: 5 * scale, H: scale}, light.Alpha(alpha), 0)
		pt.Fill(ui.Rect{X: starX, Y: starY - 2*scale, W: scale, H: 5 * scale}, light.Alpha(alpha), 0)
	}
}

// SettingsCard uses the same surface and border for settings grids.
func SettingsCard(c *ui.Context, el ui.Element) ui.Element {
	p := theme.Of(c)
	card := CardSurface(c, el.MinWidth(0).Radius(p.RadiusLg).Border(1, p.Separator()).Clip())
	if card.Hovered() || card.FocusWithin() {
		card.Border(1, p.Foreground.Alpha(.18))
	}
	return card
}

// CatalogResource keeps management actions independent from opening details.
func CatalogResource(c *ui.Context, key, title, description, meta string, tile, open, actions func()) {
	p := theme.Of(c)
	SettingsCard(c, ui.Column(c.Key(key)).Padding(16).Gap(12)).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.ButtonBase(c.Key("summary")).Label(title).Grow(1).Shrink(1).MinWidth(0).Gap(12).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).OnClick(open).Children(func() {
				ui.Row(c).Shrink(0).Children(tile)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, title).FontSize(16).SingleLine().Ellipsis("…").TextColor(p.SurfaceTitle)
					if meta != "" {
						ui.Text(c, meta).FontSize(RowFont).SingleLine().Ellipsis("…").TextColor(p.MutedForeground)
					}
				})
			})
			ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(actions)
		})
		ui.Text(c, description).FillWidth().Height(42).FontSize(RowFont).LineHeight(1.45).MaxLines(2).Ellipsis("…").TextColor(p.Description()).
			Cursor(ui.CursorPointer).OnClick(open)
	})
}

// CatalogView swaps presentation without changing the current query or selection.
func CatalogView(c *ui.Context, grid *bool) {
	ui.Row(c.Key("view")).Shrink(0).AlignItems(ui.Center).Gap(2).Radius(theme.Of(c).Radius).Background(theme.Of(c).Muted).Children(func() {
		IconButton(c.Key("list"), icons.List, i18n.T(c, "directory_list"), 32, !*grid).OnClick(func() { *grid = false })
		IconButton(c.Key("grid"), icons.Grid, i18n.T(c, "directory_grid"), 32, *grid).OnClick(func() { *grid = true })
	})
}

func CatalogWidth(c *ui.Context, el ui.Element) float32 {
	if w := el.LayoutBounds().W; w > 0 {
		return w
	}
	w, _ := c.Size()
	return min(1024, w-48)
}

func CatalogGrid(c *ui.Context, width float32, cards func()) {
	cols := max(1, min(3, int((width+16)/308)))
	ui.Grid(c.Key("tiles")).Columns(cols).Gap(16).FillWidth().Children(cards)
}

// CatalogTint matches an assistant's accent to its actual portrait.
func CatalogTint(id, avatar string) ui.Color {
	if !protocol.ValidBotAvatar(avatar) {
		if seed, ok := protocol.RoleAvatarSeed(avatar); ok {
			id = seed
		} else if picture := icons.Avatar(avatar); picture != nil {
			return picture.Body
		}
		avatar = BotAvatarFor(id)
	}
	shape, color, _ := resolveBotAvatarSpec(avatar)
	return resolveRuneglowColor(shape, color)
}

// CatalogPanel puts a light wash of the record's color behind its lead icon.
func CatalogPanel(c *ui.Context, panel ui.Element, tint ui.Color) ui.Element {
	p := theme.Of(c)
	panel.MinWidth(0).Radius(p.RadiusLg).Border(1, p.Separator()).Clip()
	bg := p.Surface
	if panel.Hovered() || panel.FocusWithin() {
		bg = p.Hover
		panel.Border(1, p.Foreground.Alpha(.18))
	}
	return panel.Background(bg).LinearGradient(ui.LinearGradient{From: tint.Alpha(.15), To: tint.Alpha(0), Angle: 140, End: .89, Oklab: true})
}

// CatalogEditor keeps the form first in focus order and on narrow screens.
// Reverse only the wide layout so the fields sit to the right of related items.
func CatalogEditor(c *ui.Context, open *bool, title, name string, mark, primary, secondary, footer func()) {
	w, h := c.Size()
	width := min(w-48, 1000)
	if secondary == nil {
		width = min(width, 760)
	}
	Dialog(c, open, func() {
		p := theme.Of(c)
		DialogHeaderRow(c, func() {
			mark()
			ui.Column(c).MinWidth(0).Grow(1).Shrink(1).Gap(4).Children(func() {
				if name != "" {
					ui.Text(c, title).FontSize(RowFont).TextColor(p.MutedForeground).SingleLine().Ellipsis("…")
				} else {
					name = title
				}
				ui.Text(c, name).FontSize(DialogTitleFont).SingleLine().Ellipsis("…").TextColor(p.PopoverForeground)
			})
		}).Padding(14, 52, 14, 24).Gap(12)
		rule := func() { ui.Box(c).FillWidth().Height(1).Shrink(0).Background(p.Separator()) }
		rule()
		if secondary == nil || width < 820 {
			ui.Scroll(c.Key("main")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Padding(20, 24).Gap(18).Children(func() {
				primary()
				if secondary != nil {
					rule()
					secondary()
				}
			})
		} else {
			ui.Row(c.Key("panes")).Reverse().FillWidth().Grow(1).Shrink(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
				ui.Scroll(c.Key("primary")).Basis(0).Grow(5).MinWidth(0).Padding(22, 24).Gap(16).Children(primary)
				ui.Box(c).Width(1).Shrink(0).Background(p.Separator())
				ui.Scroll(c.Key("secondary")).Basis(0).Grow(6).MinWidth(0).Padding(22, 24).Gap(16).Background(p.Muted.Alpha(.25)).Children(secondary)
			})
		}
		if footer == nil {
			return
		}
		rule()
		ui.Column(c.Key("actions")).FillWidth().Shrink(0).Padding(0, 24, 14, 24).Children(footer)
	}, DialogOptions{Bleed: true}).Width(width).MaxHeight(h - 48).Label(title)
}

// CatalogChoice is a full keyboard target shared by the two setup pickers.
func CatalogChoice(c *ui.Context, label, description string, mark func(), disabled bool, choose func()) {
	p := theme.Of(c)
	b := ui.ButtonBase(c).Label(label).Disabled(disabled).Padding(14).MinHeight(68).AlignItems(ui.Center).Justify(ui.Start).Gap(12).OnClick(choose)
	if !disabled {
		b.Cursor(ui.CursorPointer)
	}
	SettingsCard(c, b).Children(func() {
		mark()
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, label).FontSize(15).SingleLine().Ellipsis("…")
			if description != "" {
				ui.Text(c, description).FontSize(RowFont).TextColor(p.MutedForeground).SingleLine().Ellipsis("…")
			}
		})
		ui.Icon(c, icons.ChevronRight).FontSize(16).TextColor(p.MutedForeground).Shrink(0)
	})
}
