// Package welcome renders an optional new-session page around the host's
// composer. Products supply localized content and artwork on each render.
package welcome

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop"
)

// Config describes one welcome page. Heading replaces the default logo and text.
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

const fanHeight = 106
