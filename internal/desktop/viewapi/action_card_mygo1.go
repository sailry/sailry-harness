//go:build mygo1

package viewapi

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (card ActionCard) Render(c *ui.Context) {
	if card.Body != nil {
		card.Body(c)
		return
	}
	// CardSurface chooses its material from the current palette at mount.
	// Only the built-in card needs to remount when that palette changes.
	ui.Dynamic(func() {
		if card.structured() {
			card.renderDataCard(c)
		} else {
			card.renderResourceCard(c)
		}
	})
}

func (card ActionCard) renderResourceCard(c *ui.Context) {
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(6)).Children(func() {
		var tile func()
		if card.Icon != nil {
			tile = func() { kit.Tile(c, card.Title, card.Icon) }
		}
		var actions func(ui.Reader[bool])
		if len(card.Actions) > 0 {
			actions = func(ui.Reader[bool]) { card.renderMenu(c, 28) }
		}
		kit.ResourceCard(c, "result", card.Title, card.Detail, tile, card.Open, actions)
		card.renderMedia(c)
	})
}

func (card ActionCard) renderMenu(c *ui.Context, size float32) {
	kit.MenuButton(c, "action-card-"+card.ID, func(b ui.Element) {
		kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", size, false)
	}, func(m *kit.Menu) {
		for _, a := range card.Actions {
			if m.Item(a.Label).Icon(a.Icon).Disabled(a.Disabled || a.Run == nil).Chosen() {
				a.Run()
			}
		}
	})
}

func (card ActionCard) renderMedia(c *ui.Context) {
	if len(card.Media) == 0 {
		return
	}
	kit.Grid(c, func() {
		for i, media := range card.Media {
			ui.Column().Key(i).Style(s.MinWidth(0), s.Gap(4)).Children(func() {
				if media.Preview != nil {
					kit.Image(c, media.Preview, kit.ImageProps{Width: 96, Height: 72, Alt: media.Title, OnOpen: media.Open})
				}
				if media.Open != nil {
					kit.Secondary(c, media.Title).Key("open").OnClick(media.Open)
				} else {
					ui.Text(media.Title).Style(s.SingleLine(true))
				}
			})
		}
	}).Key("media")
}

func cardParts(items []string) []string {
	var parts []string
	for _, item := range items {
		if text := strings.TrimSpace(item); text != "" {
			parts = append(parts, text)
		}
	}
	return parts
}

func (card ActionCard) renderDataCard(c *ui.Context) {
	header := card.Title != "" || card.Code != "" || card.Badge != "" || card.Status != "" || len(card.Actions) > 0
	// A rows-only card sits flush against the outline, without an outer inset.
	if len(card.Rows) > 0 && !header && card.Detail == "" && len(card.Meta) == 0 && card.Image == nil &&
		len(card.Buttons) == 0 && len(card.Chips) == 0 && len(card.Media) == 0 {
		card.renderRows(c, true)
		return
	}
	box := kit.CardSurface(c, ui.Column().Key("data-card").Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(12), s.Gap(8), s.Radius(10),
		s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Of(c).Border })))
	box.Children(func() {
		if card.Image != nil {
			ui.Box().Key("hero").Style(s.Width(s.Fill), s.MaxHeight(180), s.Radius(8), s.Overflow(s.Clip),
				s.Background(func() s.Color { return theme.Of(c).Muted })).Children(func() {
				kit.Image(c, card.Image, kit.ImageProps{Fill: true, Variant: kit.ImageBorderless, Alt: card.ImageAlt, OnOpen: card.ImageOpen})
			})
		}
		if header {
			ui.Row().Key("header").Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
				renderCardLead(c, card.Status != "", card.StatusTone, card.Code)
				if card.Badge != "" {
					kit.Badge(c, card.Badge, kit.Neutral).Key("badge")
				}
				switch {
				case card.Title == "":
					ui.Box().Style(s.Grow(1))
				case card.Open != nil:
					ui.ButtonBase().Key("title").Label(card.Title).OnClick(card.Open).Style(s.Grow(1), s.MinWidth(0), s.Cursor(s.CursorPointer)).Children(func() {
						renderCardTitle(card.Title)
					})
				default:
					renderCardTitle(card.Title)
				}
				renderCardStatus(c, card.Status, card.StatusTone)
				if len(card.Actions) > 0 {
					card.renderMenu(c, 26)
				}
			})
		}
		if card.Detail != "" {
			ui.Text(card.Detail).Key("detail").Style(s.FontSize(kit.RowFont), s.TextColor(func() s.Color { return theme.Of(c).Description() }))
		}
		if parts := cardParts(card.Meta); len(parts) > 0 {
			ui.Text(strings.Join(parts, " · ")).Key("meta").Style(s.FontSize(kit.RowFont), s.SingleLine(true), s.Ellipsis("…"),
				s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
		}
		if len(card.Rows) > 0 {
			card.renderRows(c, false)
		}
		if chips := cardParts(card.Chips); len(chips) > 0 {
			ui.Row().Key("chips").Style(s.Wrap(true), s.Gap(4)).Children(func() {
				for i, chip := range chips {
					kit.Tag(c, chip).Key(i)
				}
			})
		}
		card.renderMedia(c)
		if len(card.Buttons) > 0 {
			ui.Row().Key("buttons").Style(s.Wrap(true), s.Gap(6)).Children(func() {
				for i, btn := range card.Buttons {
					if btn.Label == "" {
						continue
					}
					disabled := btn.Disabled || btn.Run == nil
					var b ui.Element
					if btn.Primary {
						b = kit.PrimaryBusy(c, btn.Label, disabled, false)
					} else {
						b = kit.Secondary(c, btn.Label).Disabled(disabled)
					}
					b.Key(i).Style(s.Shrink(0))
					if !disabled {
						b.OnClick(btn.Run)
					}
				}
			})
		}
	})
}

func renderCardLead(c *ui.Context, dot bool, tone CardTone, code string) {
	if dot {
		ui.Box().Key("dot").Style(s.Size(7), s.Shrink(0), s.Radius(999), s.Background(func() s.Color { return cardToneColor(theme.Of(c), tone) }))
	}
	if code != "" {
		ui.Text(code).Key("code").Style(s.FontSize(kit.RowFont), s.SingleLine(true), s.Shrink(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
	}
}

func renderCardTitle(title string) {
	ui.Text(title).Key("title").Style(s.FontSize(kit.RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0))
}

func renderCardStatus(c *ui.Context, status string, tone CardTone) {
	if status != "" {
		ui.Text(status).Key("status").Style(s.FontSize(kit.RowFont), s.SingleLine(true), s.Shrink(0), s.TextColor(func() s.Color { return cardToneColor(theme.Of(c), tone) }))
	}
}

func (card ActionCard) renderRows(c *ui.Context, standalone bool) {
	type rowKey struct {
		index int
		id    string
	}
	border := func() s.Color { return theme.Of(c).Border }
	box := ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.BorderWidth(1), s.BorderColor(border), s.Overflow(s.Clip))
	if standalone {
		kit.CardSurface(c, box.Key("rows-only").Style(s.Radius(10)))
	} else {
		box.Key("rows").Style(s.Radius(8), s.Background(func() s.Color { return theme.Of(c).Background.Alpha(.45) }))
	}
	box.Children(func() {
		for i, row := range card.Rows {
			if i > 0 {
				ui.Box().Key(-i).Style(s.Width(s.Fill), s.Height(1), s.Background(border))
			}
			key := row.ID
			if key == "" {
				key = row.Code
			}
			var item ui.Element
			if row.Open != nil {
				label := strings.TrimSpace(row.Code + " " + row.Title)
				item = ui.ButtonBase().Label(label).OnClick(row.Open).Style(s.Cursor(s.CursorPointer), s.Dynamic(func() s.Attr {
					fill := s.Background(theme.Of(c).Hover)
					return s.Of(s.Hover(fill), s.Pressed(fill))
				}))
			} else {
				item = ui.Row()
			}
			item.Key(rowKey{i, key}).Style(s.Width(s.Fill), s.MinWidth(0), s.Height(40), s.PaddingX(10), s.Gap(8), s.Align(s.Center)).Children(func() {
				renderCardLead(c, row.Status != "" || row.StatusTone != CardToneNeutral, row.StatusTone, row.Code)
				renderCardTitle(row.Title)
				if row.Badge != "" {
					kit.Badge(c, row.Badge, kit.Neutral).Key("badge")
				}
				if row.Avatar != nil {
					row.Avatar(c, 16)
				}
				renderCardStatus(c, row.Status, row.StatusTone)
				if row.Open != nil {
					ui.Icon(icons.ChevronRight).Key("chevron").Style(s.FontSize(12), s.Shrink(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
				}
			})
		}
	})
}
