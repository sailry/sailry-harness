package welcome

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop"
	"github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/theme"
)

// Render mounts a welcome page around the host's composer. It declines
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
	scroll := ui.ScrollView().Key("welcome").Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0))
	size := scroll.Size()
	width := ui.NewMemo(func() float32 {
		if w := size.Get().Width; w > 0 {
			return min(800, w)
		}
		return 800
	})
	scroll.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(800), s.Margin(0, s.AutoMargin), s.Padding(30, 0), s.Justify(s.Center),
			s.MinHeight(func() float32 { return size.Get().Height }),
			s.When(func() bool { bounds := size.Get(); return bounds.Width <= 0 || bounds.Height <= 0 }, s.Opacity(0)),
		).Children(func() {
			if cfg.Heading != nil {
				// The public heading callback takes a concrete width. Keep its
				// resize boundary separate from the editor and the target scroller.
				ui.DynamicOn(width.Get, func(wide float32) { cfg.Heading(c, wide, w.Effects) })
			} else {
				heading(c, width.Get, cfg)
			}
			// Contacts can arrive after the editor mounts. Update the strip and
			// any starters that need them independently of the draft.
			catalog := ui.NewMemoFunc(func() []desktop.WelcomeTarget {
				if cfg.Targets == nil && w.ReadTargets != nil {
					return destinationsFor(w.ReadTargets(), pinned)
				}
				return w.Targets
			}, nil)
			choices := ui.NewMemoFunc(catalog.Get, func(a, b []desktop.WelcomeTarget) bool {
				return slices.EqualFunc(a, b, func(x, y desktop.WelcomeTarget) bool {
					return x.ID == y.ID && x.Label == y.Label && x.Group == y.Group &&
						x.AvatarKey == y.AvatarKey && (x.Avatar == nil) == (y.Avatar == nil)
				})
			})
			// The strip and target starters share availability and resolve the
			// latest action on click, even if only the callback changed.
			readTargets := func() []desktop.WelcomeTarget {
				current := slices.Clone(choices.Get())
				for i, target := range current {
					current[i].Open = func() {
						for _, latest := range catalog.Peek() {
							if latest.ID == target.ID {
								latest.Open()
								return
							}
						}
					}
				}
				return current
			}
			composer(width.Get, w, cfg.Cards, pinned, readTargets)
			ui.Dynamic(func() {
				current := w
				current.Targets = readTargets()
				if len(current.Targets) > 0 {
					destinations(c, width.Get, current, pinned)
				} else if cfg.Empty != nil {
					cfg.Empty(c)
				}
			})
		})
	})
	return true
}

func composer(width func() float32, w desktop.WelcomeContext, cards []Card, pinned *desktop.WelcomeTarget, readTargets func() []desktop.WelcomeTarget) {
	if w.Compact || len(cards) == 0 {
		w.RenderWithStarters(0, nil)
		return
	}
	hasTargets := slices.ContainsFunc(cards, func(card Card) bool { return card.TargetID != "" })
	visible := ui.NewMemoFunc(func() []Card {
		current := w
		if hasTargets {
			current.Targets = readTargets()
		}
		return visibleCards(cards, current, pinned)
	}, nil)
	// The fan has its own intrinsic height. Reserve a minimum only for a
	// fixed strip; a live strip can collapse without remounting the editor.
	var minimum float32
	if !hasTargets && !slices.ContainsFunc(cards, func(card Card) bool { return card.Visible != nil || card.Page != "" }) {
		if len(visible.Peek()) == 0 {
			w.RenderWithStarters(0, nil)
			return
		}
		minimum = fanHeight
	}
	w.RenderWithStarters(minimum, func(c *ui.Context) {
		ui.Dynamic(func() {
			if list := visible.Get(); len(list) != 0 {
				fan(c, func() float32 { return max(0, width()-48) }, list)
			}
		})
	})
}

func heading(c *ui.Context, width func() float32, cfg Config) {
	if cfg.Logo == nil && cfg.Title == "" && cfg.Subtitle == "" {
		return
	}
	ui.Column().Key("heading").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		if cfg.Logo != nil {
			ui.Icon(cfg.Logo).Style(s.Size(48), s.TextColor(func() s.Color { return theme.Of(c).Primary }))
		}
		if cfg.Title != "" {
			ui.Text(cfg.Title).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(func() float32 { return max(controls.RowFont, min(34, width()/13)) }), s.TextColor(func() s.Color { return theme.Of(c).Foreground }))
		}
		if cfg.Subtitle != "" {
			ui.Text(cfg.Subtitle).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(controls.RowFont), s.TextColor(func() s.Color { return theme.Of(c).SecondaryInk() }))
		}
	})
}
