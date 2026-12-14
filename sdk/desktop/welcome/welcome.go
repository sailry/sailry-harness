// Package welcome renders an optional new-session page around the host's
// composer. Products supply localized content and artwork on each render.
package welcome

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop"
	"github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/theme"
)

// Config describes one frame. Heading replaces the default logo and text.
// A nil Targets slice uses the current window's destinations. A non-nil empty
// slice suppresses them. Pinned stays outside the scroller when choices exist.
type Config struct {
	Logo            *ui.SVG
	Title, Subtitle string
	Heading         func(c *ui.Context, width float32, effects bool)
	Cards           []Card
	Targets         []desktop.WelcomeTarget
	Pinned          *desktop.WelcomeTarget
	// Empty renders below the composer when there are no destinations.
	Empty func(*ui.Context)
}

// Card needs a stable ID, an accessible label and one action. Run is a custom
// callback, Prompt fills the draft, Page opens a registered page, and TargetID
// selects a destination. Unavailable actions are omitted.
type Card struct {
	ID, Label              string
	Order                  int
	Artwork                *ui.SVG
	Visible                func() bool
	Run                    func()
	Prompt, Page, TargetID string
}

// Render can be called from a desktop.WithWelcome callback. It declines
// contexts that do not offer the native draft composer.
func Render(c *ui.Context, w desktop.WelcomeContext, cfg Config) bool {
	if w.RenderWithStarters == nil {
		return false
	}
	targets := cfg.Targets
	if targets == nil {
		targets = w.Targets
	}
	pinned := cfg.Pinned
	if pinned != nil && (pinned.Open == nil || pinned.Label == "") {
		pinned = nil
	}
	w.Targets = destinationsFor(targets, pinned)
	scroll := ui.Scroll(c.Key("welcome")).Grow(1)
	bounds := scroll.LayoutBounds()
	width := min(bounds.W, 800)
	scroll.Children(func() {
		page := ui.Column(c).FillWidth().MaxWidth(800).MinHeight(bounds.H).Margin(0, ui.Auto)
		if bounds.H <= 0 || width <= 0 {
			page.Opacity(0)
			c.Invalidate()
			width = 800
		}
		page.Padding(30, 0).Justify(ui.Center).Children(func() {
			if cfg.Heading != nil {
				cfg.Heading(c, width, w.Effects)
			} else {
				heading(c, width, cfg)
			}
			var draw func(*ui.Context)
			var height float32
			if !w.Compact {
				if cards := visibleCards(cfg.Cards, w, pinned); len(cards) > 0 {
					draw = func(c *ui.Context) { fan(c, width-48, cards) }
					height = fanHeight
				}
			}
			w.RenderWithStarters(height, draw)
			if len(w.Targets) > 0 {
				destinations(c, width, w, pinned)
			} else if cfg.Empty != nil {
				cfg.Empty(c)
			}
		})
	})
	return true
}

func heading(c *ui.Context, width float32, cfg Config) {
	if cfg.Logo == nil && cfg.Title == "" && cfg.Subtitle == "" {
		return
	}
	p := theme.Of(c)
	ui.Column(c.Key("heading")).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		if cfg.Logo != nil {
			ui.Icon(c, cfg.Logo).Size(48, 48).TextColor(p.Primary)
		}
		if cfg.Title != "" {
			ui.Text(c, cfg.Title).FillWidth().TextAlign(ui.Center).FontSize(max(controls.RowFont, min(34, width/13))).TextColor(p.Foreground)
		}
		if cfg.Subtitle != "" {
			ui.Text(c, cfg.Subtitle).FillWidth().TextAlign(ui.Center).FontSize(controls.RowFont).TextColor(p.SecondaryInk())
		}
	})
}

func visibleCards(cards []Card, w desktop.WelcomeContext, pinned *desktop.WelcomeTarget) []Card {
	result := make([]Card, 0, len(cards))
	for _, card := range cards {
		if card.ID == "" || card.Label == "" || card.Visible != nil && !card.Visible() {
			continue
		}
		switch {
		case card.Run != nil:
		case card.Prompt != "" && w.FillPrompt != nil:
			card.Run = func() { w.FillPrompt(card.Prompt) }
		case card.Page != "" && w.PageAction != nil:
			card.Run = w.PageAction(card.Page)
		case card.TargetID != "":
			if pinned != nil && pinned.ID == card.TargetID {
				card.Run = pinned.Open
			} else {
				for _, t := range w.Targets {
					if t.ID == card.TargetID {
						card.Run = t.Open
						break
					}
				}
			}
		}
		if card.Run != nil && !slices.ContainsFunc(result, func(other Card) bool { return other.ID == card.ID }) {
			result = append(result, card)
		}
	}
	slices.SortStableFunc(result, func(a, b Card) int { return cmp.Compare(a.Order, b.Order) })
	return result
}
