package welcome

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/sdk/desktop"
)

func TestCardsResolveLiveActionsWithoutChangingInputs(t *testing.T) {
	var actions []string
	action := func(name string) func() { return func() { actions = append(actions, name) } }
	w := desktop.WelcomeContext{
		FillPrompt: func(s string) { actions = append(actions, s) },
		PageAction: func(page string) func() {
			if page == "settings" {
				return action(page)
			}
			return nil
		},
		Targets: []desktop.WelcomeTarget{{ID: "bot", Label: "Bot", Open: action("bot")}},
	}
	cards := []Card{
		{ID: "custom", Label: "Custom", Order: 2, Run: action("run")},
		{ID: "target", Label: "Select", TargetID: "bot", Order: 1},
		{ID: "draft", Label: "Starter", Prompt: "draft"},
		{ID: "page", Label: "Settings", Page: "settings", Order: 1},
		{ID: "unknown", Label: "Absent page", Page: "unknown"},
		{ID: "hidden", Label: "Hidden", Run: action("hidden"), Visible: func() bool { return false }},
		{ID: "draft", Label: "Duplicate", Prompt: "duplicate"},
		{ID: "missing", Label: "Absent destination", TargetID: "other"},
	}
	visible := visibleCards(cards, w, nil)
	if len(actions) != 0 || cards[2].Run != nil || cards[0].ID != "custom" {
		t.Fatal("resolving starter cards changed the input or fired an action")
	}
	for _, card := range visible {
		card.Run()
	}
	if !slices.Equal(actions, []string{"draft", "bot", "settings", "run"}) {
		t.Fatalf("actions = %v", actions)
	}
}
