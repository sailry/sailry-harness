package viewapi

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// CardTone colors status dots and labels on structured data cards and rows.
type CardTone string

const (
	CardToneNeutral CardTone = ""
	CardToneInfo    CardTone = "info"
	CardToneSuccess CardTone = "success"
	CardToneWarning CardTone = "warning"
	CardToneDanger  CardTone = "danger"
)

// CardRow is one compact horizontal item inside an ActionCard's Rows list.
type CardRow struct {
	ID         string
	Code       string
	Title      string
	Badge      string
	Status     string
	StatusTone CardTone
	Avatar     func(*ui.Context, float32)
	Open       func()
}

// CardButton is an inline action button rendered in an ActionCard's footer.
type CardButton struct {
	Label    string
	Primary  bool
	Disabled bool
	Run      func()
}

// ActionCard projects a tool's structured result or a custom data card.
// Products resolve and authorize any preview and Open actions; the renderer
// never reads a path.
type ActionCard struct {
	// Body optionally renders the owning module's current projection in place
	// of the static fields. It runs on the UI thread only while the turn is drawn.
	Body          func(*ui.Context)
	Code          string
	Badge         string
	Status        string
	StatusTone    CardTone
	Title, Detail string
	Meta          []string
	Image         ui.ImageSource
	ImageAlt      string
	ImageOpen     func()
	Open          func()
	Rows          []CardRow
	Buttons       []CardButton
	Chips         ChipStrip
	Media         MediaGrid
	// GeneratedMedia groups consecutive "image" or "video" results of the
	// same kind within a turn. Leave it empty for an ordinary card.
	GeneratedMedia string
	// Icon, when set, leads the card in a tile tinted by the title: what
	// kind of product it is, as a document, a table or a web page.
	Icon *ui.SVG
	// ID names the card among the window's, for its menu; it is needed
	// only with Actions.
	ID string
	// Actions, when given, fill a "more" menu at the card's end, in order:
	// what the product's module offers on it, such as export or showing it
	// in the asset library.
	Actions []CardAction
}

// CardAction is an item of an ActionCard's menu.
type CardAction struct {
	Label    string
	Icon     *ui.SVG
	Disabled bool
	Run      func()
}

type ChipStrip []string
type MediaGrid []MediaTile
type MediaTile struct {
	Title   string
	Preview ui.ImageSource
	Open    func()
}

func (card ActionCard) structured() bool {
	if card.Code != "" || card.Badge != "" || card.Status != "" || len(card.Meta) > 0 ||
		card.Image != nil || len(card.Rows) > 0 || len(card.Buttons) > 0 {
		return true
	}
	for _, chip := range card.Chips {
		if strings.TrimSpace(chip) != "" {
			return true
		}
	}
	return false
}

func cardToneColor(p *theme.Palette, tone CardTone) ui.Color {
	switch tone {
	case CardToneInfo:
		return p.Primary
	case CardToneSuccess:
		return p.Success
	case CardToneWarning:
		return p.Warning
	case CardToneDanger:
		return p.Danger
	default:
		return p.MutedForeground
	}
}

func renderToneDot(c *ui.Context, p *theme.Palette, tone CardTone) {
	ui.Box(c.Key("dot")).Size(7, 7).Shrink(0).Radius(999).Background(cardToneColor(p, tone))
}

func (card ActionCard) Render(c *ui.Context) {
	if card.Body != nil {
		card.Body(c)
		return
	}
	if card.structured() {
		card.renderDataCard(c)
		return
	}
	ui.Column(c).FillWidth().MinWidth(0).Gap(6).Children(func() {
		var tile func()
		if card.Icon != nil {
			tile = func() { kit.Tile(c, card.Title, card.Icon) }
		}
		var actions func(bool)
		if len(card.Actions) > 0 {
			actions = func(bool) {
				kit.MenuButton(c.Key("menu"), "action-card-"+card.ID, func(b ui.Element) {
					kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
				}, func(m *kit.Menu) {
					for _, a := range card.Actions {
						if m.Item(a.Label).Icon(a.Icon).Disabled(a.Disabled || a.Run == nil).Chosen() {
							a.Run()
						}
					}
				})
			}
		}
		kit.ResourceCard(c, "result", card.Title, card.Detail, tile, card.Open, actions)
		if len(card.Chips) > 0 {
			var chips []string
			for _, chip := range card.Chips {
				if trimmed := strings.TrimSpace(chip); trimmed != "" {
					chips = append(chips, trimmed)
				}
			}
			if len(chips) > 0 {
				ui.Row(c.Key("chips")).Wrap().Gap(4).Children(func() {
					for i, chip := range chips {
						kit.Tag(c.Key(i), chip)
					}
				})
			}
		}
		if len(card.Media) > 0 {
			kit.Grid(c.Key("media"), func() {
				for i, media := range card.Media {
					ui.Column(c.Key(i)).MinWidth(0).Gap(4).Children(func() {
						if media.Preview != nil {
							kit.Image(c, media.Preview, kit.ImageProps{Width: 96, Height: 72, Alt: media.Title, OnOpen: media.Open})
						}
						if media.Open != nil {
							kit.Secondary(c.Key("open"), media.Title).OnClick(media.Open)
						} else {
							ui.Text(c, media.Title).SingleLine()
						}
					})
				}
			})
		}
	})
}

func (card ActionCard) renderDataCard(c *ui.Context) {
	p := theme.Of(c)
	// Compact rows-only card omits outer padding around the list so rows sit flush.
	rowsOnly := len(card.Rows) > 0 && card.Title == "" && card.Code == "" && card.Badge == "" &&
		card.Status == "" && card.Detail == "" && len(card.Meta) == 0 && card.Image == nil &&
		len(card.Buttons) == 0 && len(card.Chips) == 0 && len(card.Media) == 0 && len(card.Actions) == 0
	if rowsOnly {
		card.renderRows(c.Key("rows-only"), p, true)
		return
	}
	box := kit.CardSurface(c, ui.Column(c.Key("data-card")).FillWidth().MinWidth(0).Padding(12).Gap(8).Radius(10).
		Border(1, p.Border))
	box.Children(func() {
		if card.Image != nil {
			ui.Box(c.Key("hero")).FillWidth().MaxHeight(180).Radius(8).Clip().Background(p.Muted).Children(func() {
				kit.Image(c, card.Image, kit.ImageProps{Fill: true, Variant: kit.ImageBorderless, Alt: card.ImageAlt, OnOpen: card.ImageOpen})
			})
		}
		hasHeader := card.Title != "" || card.Code != "" || card.Badge != "" || card.Status != "" || len(card.Actions) > 0
		if hasHeader {
			ui.Row(c.Key("header")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				if card.Status != "" {
					renderToneDot(c, p, card.StatusTone)
				}
				if card.Code != "" {
					ui.Text(c.Key("code"), card.Code).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine().Shrink(0)
				}
				if card.Badge != "" {
					kit.Badge(c.Key("badge"), card.Badge, kit.Neutral)
				}
				if card.Title != "" {
					if card.Open != nil {
						titleBtn := ui.ButtonBase(c.Key("title")).Label(card.Title).Grow(1).MinWidth(0).
							Cursor(ui.CursorPointer).OnClick(card.Open)
						titleBtn.Children(func() {
							ui.Text(c, card.Title).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						})
					} else {
						ui.Text(c.Key("title"), card.Title).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					}
				} else {
					ui.Spacer(c)
				}
				if card.Status != "" {
					statusColor := cardToneColor(p, card.StatusTone)
					ui.Text(c.Key("status"), card.Status).FontSize(kit.RowFont).TextColor(statusColor).SingleLine().Shrink(0)
				}
				if len(card.Actions) > 0 {
					kit.MenuButton(c.Key("menu"), "action-card-"+card.ID, func(b ui.Element) {
						kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", 26, false)
					}, func(m *kit.Menu) {
						for _, a := range card.Actions {
							if m.Item(a.Label).Icon(a.Icon).Disabled(a.Disabled || a.Run == nil).Chosen() {
								a.Run()
							}
						}
					})
				}
			})
		}
		if card.Detail != "" {
			ui.Text(c.Key("detail"), card.Detail).FontSize(kit.RowFont).TextColor(p.Description())
		}
		if len(card.Meta) > 0 {
			var parts []string
			for _, item := range card.Meta {
				if s := strings.TrimSpace(item); s != "" {
					parts = append(parts, s)
				}
			}
			if len(parts) > 0 {
				ui.Text(c.Key("meta"), strings.Join(parts, " · ")).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine().Ellipsis("…")
			}
		}
		if len(card.Rows) > 0 {
			card.renderRows(c.Key("rows"), p, false)
		}
		if len(card.Chips) > 0 {
			var chips []string
			for _, chip := range card.Chips {
				if trimmed := strings.TrimSpace(chip); trimmed != "" {
					chips = append(chips, trimmed)
				}
			}
			if len(chips) > 0 {
				ui.Row(c.Key("chips")).Wrap().Gap(4).Children(func() {
					for i, chip := range chips {
						kit.Tag(c.Key(i), chip)
					}
				})
			}
		}
		if len(card.Media) > 0 {
			kit.Grid(c.Key("media"), func() {
				for i, media := range card.Media {
					ui.Column(c.Key(i)).MinWidth(0).Gap(4).Children(func() {
						if media.Preview != nil {
							kit.Image(c, media.Preview, kit.ImageProps{Width: 96, Height: 72, Alt: media.Title, OnOpen: media.Open})
						}
						if media.Open != nil {
							kit.Secondary(c.Key("open"), media.Title).OnClick(media.Open)
						} else {
							ui.Text(c, media.Title).SingleLine()
						}
					})
				}
			})
		}
		if len(card.Buttons) > 0 {
			ui.Row(c.Key("buttons")).Wrap().Gap(6).Children(func() {
				for i, btn := range card.Buttons {
					if btn.Label == "" {
						continue
					}
					disabled := btn.Disabled || btn.Run == nil
					if btn.Primary {
						kit.PrimaryBusy(c.Key(i), btn.Label, disabled, false).Shrink(0).OnClick(btn.Run)
					} else {
						kit.Secondary(c.Key(i), btn.Label).Disabled(disabled).Shrink(0).OnClick(btn.Run)
					}
				}
			})
		}
	})
}

func (card ActionCard) renderRows(c *ui.Context, p *theme.Palette, standalone bool) {
	var box ui.Element
	if standalone {
		box = kit.CardSurface(c, ui.Column(c).FillWidth().MinWidth(0).Radius(10).Border(1, p.Border).Clip())
	} else {
		box = ui.Column(c).FillWidth().MinWidth(0).Radius(8).Border(1, p.Border).Background(p.Background.Alpha(0.45)).Clip()
	}
	box.Children(func() {
		for i, row := range card.Rows {
			if i > 0 {
				ui.Box(c.Key("div").Key(i)).FillWidth().Height(1).Background(p.Border)
			}
			key := row.ID
			if key == "" {
				key = row.Code
			}
			rowCtx := c.Key("row").Key(i).Key(key)
			drawContent := func() {
				if row.Status != "" || row.StatusTone != CardToneNeutral {
					renderToneDot(rowCtx, p, row.StatusTone)
				}
				if row.Code != "" {
					ui.Text(rowCtx.Key("code"), row.Code).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine().Shrink(0)
				}
				ui.Text(rowCtx.Key("title"), row.Title).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if row.Badge != "" {
					kit.Badge(rowCtx.Key("badge"), row.Badge, kit.Neutral)
				}
				if row.Avatar != nil {
					row.Avatar(rowCtx.Key("avatar"), 16)
				}
				if row.Status != "" {
					ui.Text(rowCtx.Key("status"), row.Status).FontSize(kit.RowFont).TextColor(cardToneColor(p, row.StatusTone)).SingleLine().Shrink(0)
				}
				if row.Open != nil {
					ui.Icon(rowCtx.Key("chevron"), icons.ChevronRight).FontSize(12).Shrink(0).TextColor(p.MutedForeground)
				}
			}
			if row.Open != nil {
				label := strings.TrimSpace(row.Code + " " + row.Title)
				b := ui.ButtonBase(rowCtx).Label(label).FillWidth().MinWidth(0).Height(40).PaddingX(10).Gap(8).
					AlignItems(ui.Center).Cursor(ui.CursorPointer).OnClick(row.Open)
				if b.Hovered() || b.Pressed() {
					b.Background(p.Hover)
				}
				b.Children(drawContent)
			} else {
				ui.Row(rowCtx).FillWidth().MinWidth(0).Height(40).PaddingX(10).Gap(8).AlignItems(ui.Center).Children(drawContent)
			}
		}
	})
}
