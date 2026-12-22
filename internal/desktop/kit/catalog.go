package kit

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// CatalogBanner keeps the artwork behind the trailing side of the page
// heading. Its decoded image belongs to this section and theme only.
func CatalogBanner(c *ui.Context, scene, title string, content func()) ui.Element {
	h := float32(172)
	switch scene {
	case "market", "plugins", "skills", "media", "memory":
		h = 124
	}
	box := ui.Column().Key("coast").Style(s.Width(s.Fill), s.MinHeight(h), s.Radius(func() float32 { return theme.Of(c).RadiusLg }), s.Padding(20, 28), s.Gap(10), s.Justify(s.Center))
	palette := ui.NewMemo(func() theme.Coast { return theme.Of(c).CatalogCoast(scene) })
	artwork := ui.NewMemo(func() *ui.SVG { return palette.Get().Artwork() })
	box.Style(s.Background(func() s.Color { return s.Hex(palette.Get().Base) }))
	// Capture the current artwork and motion policy for retained paints. Changing
	// motion alone must not decode another SVG or remount the banner's children.
	ui.Effect(func() {
		art, base, animate, radius := artwork.Get(), s.Hex(palette.Get().Base), moving(c), theme.Of(c).RadiusLg
		box.Draw(func(pt *ui.Painter, r ui.Rect) {
			if art == nil || r.W < 300 {
				return
			}
			scale := r.H / 172
			width := scale * 780
			// Keep the lighthouse inside the right edge on narrow screens.
			crop := min(72*scale, max(0, width-r.W*.76)*.55)
			artRect := ui.Rect{X: r.X + r.W - width + crop, Y: r.Y, W: width, H: r.H}
			pt.Clip(r, radius, func() {
				pt.Image(art, artRect, ui.FillBox)
				coastLights(pt, artRect, animate)
				// Shade the cropped landscape behind the labels on narrower windows.
				end := min(1, max(.65, 590/r.W))
				start := max(end*.40, (artRect.X-r.X+1)/r.W)
				end = max(end, min(1, start+.2))
				pt.FillGradient(r, ui.LinearGradient{From: base, To: base.Alpha(0), Angle: 90, Start: start, End: end}, 0)
			})
		})
	})
	return box.Children(func() {
		ui.Text(title).Style(s.FontSize(26), s.TextColor(func() s.Color { return theme.Of(c).SurfaceTitle }), s.SingleLine(true), s.Ellipsis("…"))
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
	return CardSurface(c, el.Style(s.MinWidth(0), s.BorderWidth(1), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		active := s.BorderColor(p.Foreground.Alpha(.18))
		return s.Of(s.Radius(p.RadiusLg), s.BorderColor(p.Separator()), s.Hover(active), s.FocusWithin(active))
	})))
}

// CatalogResource keeps management actions independent from opening details.
func CatalogResource(c *ui.Context, key, title, description, meta string, tile, open, actions func()) {
	SettingsCard(c, ui.Column().Key(key).Style(s.Padding(16), s.Gap(12))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.ButtonBase().Key("summary").Label(title).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(12), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer)).OnClick(open).Children(func() {
				ui.Row().Style(s.Shrink(0)).Children(tile)
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text(title).Style(s.FontSize(16), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(func() s.Color { return theme.Of(c).SurfaceTitle }))
					if meta != "" {
						ui.Text(meta).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
					}
				})
			})
			ui.Row().Style(s.Shrink(0), s.Gap(6), s.Align(s.Center)).Children(actions)
		})
		ui.Text(description).Style(s.Width(s.Fill), s.Height(42), s.FontSize(RowFont), s.LineHeight(1.45), s.MaxLines(2), s.Ellipsis("…"), s.TextColor(func() s.Color { return theme.Of(c).Description() }), s.Cursor(s.CursorPointer)).OnClick(open)
	})
}

// CatalogView swaps presentation without changing the current query or selection.
func CatalogView(c *ui.Context, grid *ui.Signal[bool]) {
	ui.Row().Key("view").Style(s.Shrink(0), s.Align(s.Center), s.Gap(2), s.Radius(func() float32 { return theme.Of(c).Radius }), s.Background(func() s.Color { return theme.Of(c).Muted })).Children(func() {
		ui.Dynamic(func() {
			IconButton(c, icons.List, i18n.T(c, "directory_list"), 32, !grid.Get()).Key("list").OnClick(func() { grid.Set(false) })
			IconButton(c, icons.Grid, i18n.T(c, "directory_grid"), 32, grid.Get()).Key("grid").OnClick(func() { grid.Set(true) })
		})
	})
}

func CatalogWidth(c *ui.Context, el ui.Element) float32 {
	if w := el.Size().Get().Width; w > 0 {
		return w
	}
	return min(1024, c.Size().Get().Width-48)
}

func catalogColumns(width float32) int { return max(1, min(3, int((width+16)/308))) }

func CatalogGrid(c *ui.Context, width float32, cards func()) {
	catalogGrid(c, catalogColumns(width), cards)
}

// ResponsiveCatalogGrid retains its tiles as long as the column count is unchanged.
func ResponsiveCatalogGrid(c *ui.Context, body ui.Element, cards func()) {
	cols := ui.NewMemo(func() int { return catalogColumns(CatalogWidth(c, body)) })
	ui.Dynamic(func() { catalogGrid(c, cols.Get(), cards) })
}

func catalogGrid(c *ui.Context, cols int, cards func()) {
	ui.Box().Key("tiles").Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(16), s.Width(s.Fill)).Children(cards)
}

// CatalogTint matches an assistant's accent to its actual portrait.
func CatalogTint(id, avatar string) s.Color {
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
func CatalogPanel(c *ui.Context, panel ui.Element, tint s.Color) ui.Element {
	return panel.Style(s.MinWidth(0), s.BorderWidth(1), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		active := s.Of(s.Background(p.Hover), s.BorderColor(p.Foreground.Alpha(.18)))
		return s.Of(s.Radius(p.RadiusLg), s.Background(p.Surface), s.BorderColor(p.Separator()), s.Hover(active), s.FocusWithin(active))
	}), ui.GradientFill(ui.LinearGradient{From: tint.Alpha(.15), To: tint.Alpha(0), Angle: 140, End: .89, Oklab: true}))
}

// CatalogEditor keeps the form first in focus order and on narrow screens.
// Reverse only the wide layout so the fields sit to the right of related items.
func CatalogEditor(c *ui.Context, open *ui.Signal[bool], title, name string, mark, primary, secondary, footer func()) {
	size := c.Size()
	width := func() float32 {
		w := min(size.Get().Width-48, 1000)
		if secondary == nil {
			return min(w, 760)
		}
		return w
	}
	Dialog(c, open, func(panel ui.Element) {
		panel.Style(s.Width(width), s.MaxHeight(func() float32 { return size.Get().Height - 48 })).Label(title)
		DialogHeaderRow(c, func() {
			ui.Dynamic(mark)
			heading := name
			ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Shrink(1), s.Gap(4)).Children(func() {
				if name != "" {
					ui.Text(title).Style(s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }), s.SingleLine(true), s.Ellipsis("…"))
				} else {
					heading = title
				}
				ui.Text(heading).Style(s.FontSize(DialogTitleFont), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(func() s.Color { return theme.Of(c).PopoverForeground }))
			})
		}).Style(s.Padding(14, 52, 14, 24), s.Gap(12))
		rule := func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Shrink(0), s.Background(func() s.Color { return theme.Of(c).Separator() }))
		}
		rule()
		// DynamicOn tracks the layout breakpoint, not the contents of a pane.
		panes := func(narrow bool) {
			if narrow {
				ui.ScrollView().Key("main").Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(20, 24), s.Gap(18)).Children(func() {
					ui.Dynamic(primary)
					if secondary != nil {
						rule()
						ui.Dynamic(secondary)
					}
				})
			} else {
				ui.Row().Key("panes").Style(s.Reverse(true), s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
					ui.ScrollView().Key("primary").Style(s.Basis(0), s.Grow(5), s.MinWidth(0), s.Padding(22, 24), s.Gap(16)).Children(func() { ui.Dynamic(primary) })
					ui.Box().Style(s.Width(1), s.Shrink(0), s.Background(func() s.Color { return theme.Of(c).Separator() }))
					ui.ScrollView().Key("secondary").Style(s.Basis(0), s.Grow(6), s.MinWidth(0), s.Padding(22, 24), s.Gap(16), s.Background(func() s.Color { return theme.Of(c).Muted.Alpha(.25) })).Children(func() { ui.Dynamic(secondary) })
				})
			}
		}
		if secondary == nil {
			panes(true)
		} else {
			ui.DynamicOn(func() bool { return width() < 820 }, panes)
		}
		if footer == nil {
			return
		}
		rule()
		ui.Column().Key("actions").Style(s.Width(s.Fill), s.Shrink(0), s.Padding(0, 24, 14, 24)).Children(func() { ui.Dynamic(footer) })
	}, DialogOptions{Bleed: true})
}

// CatalogChoice is a full keyboard target shared by the two setup pickers.
func CatalogChoice(c *ui.Context, label, description string, mark func(), disabled bool, choose func()) {
	b := ui.ButtonBase().Label(label).Disabled(disabled).Style(s.Padding(14), s.MinHeight(68), s.Align(s.Center), s.Justify(s.Start), s.Gap(12)).OnClick(choose)
	if !disabled {
		b.Style(s.Cursor(s.CursorPointer))
	}
	SettingsCard(c, b).Children(func() {
		mark()
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(label).Style(s.FontSize(15), s.SingleLine(true), s.Ellipsis("…"))
			if description != "" {
				ui.Text(description).Style(s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }), s.SingleLine(true), s.Ellipsis("…"))
			}
		})
		ui.Icon(icons.ChevronRight).Style(s.FontSize(16), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }), s.Shrink(0))
	})
}
