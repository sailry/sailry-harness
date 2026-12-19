//go:build !mygo1

package welcome

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop"
	"github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/theme"
)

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
