package welcome

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop"
	"github.com/sailry/sailry-harness/sdk/desktop/theme"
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

func TestRenderWithoutPinnedDestination(t *testing.T) {
	if Render(nil, desktop.WelcomeContext{}, Config{}) {
		t.Fatal("claimed an unsupported composer")
	}
	var opened int
	var height float32
	w := desktop.WelcomeContext{Targets: []desktop.WelcomeTarget{
		{ID: "a", Label: "Alpha", Open: func() { opened++ }},
		{ID: "b", Label: "Broken"},
	}}
	cfg := Config{Title: "Title", Subtitle: "Subtitle",
		Pinned: &desktop.WelcomeTarget{Label: "Unavailable"},
		Cards:  []Card{{ID: "action", Label: "Action", Run: func() { opened++ }}},
		Empty:  func(c *ui.Context) { ui.Text(c, "Empty") },
	}
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		w.RenderWithStarters = func(h float32, draw func(*ui.Context)) {
			height = h
			if draw != nil {
				draw(c)
			}
		}
		ui.Column(c).Fill().Children(func() { Render(c, w, cfg) })
	}, 360, 600)
	tt.Frame()
	tt.Frame()
	if height != fanHeight || !tt.HasText("Title") || !tt.HasText("Subtitle") || tt.HasText("Broken") || tt.HasText("Unavailable") || tt.HasText("Empty") {
		t.Fatalf("unexpected welcome page %v, strip %g", tt.Texts(), height)
	}
	hit, ok := tt.AccessByRole(ui.RoleButton, "Alpha")
	if !ok || hit.Offscreen {
		t.Fatal("standalone target was inaccessible")
	}
	b := hit.Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	tt.Frame()
	if opened != 1 {
		t.Fatalf("opened %d destinations", opened)
	}
	cfg.Targets = []desktop.WelcomeTarget{}
	w.Compact = true
	tt.Frame()
	if height != 0 || tt.HasText("Action") || tt.HasText("Alpha") || !tt.HasText("Empty") {
		t.Fatalf("unexpected compact page %v, strip %g", tt.Texts(), height)
	}
}

// The fan bounds are the shared clip while the deck resizes with the
// conversation. The overhanging parts of the cards must not take clicks
// intended for the editor below.
func TestCardHitBoundsDuringPanelResize(t *testing.T) {
	var clicks int
	cards := make([]Card, 5)
	for i, id := range []string{"one", "two", "three", "four", "five"} {
		cards[i] = Card{ID: id, Label: id, Run: func() { clicks++ }}
	}
	width := float32(752)
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column(c).Fill().Children(func() { fan(c, width, cards) })
	}, 752, 160)
	for _, widthNext := range []float32{752, 544, 410, 752} {
		width = widthNext
		tt.Frame()
		tt.ClickAt(width/2, fanHeight+5)
		tt.Frame()
		if clicks != 0 {
			t.Fatalf("hidden card captured an editor click at width %g", width)
		}
		tt.ClickAt(width/2, fanHeight-24)
		tt.Frame()
		if clicks != 1 {
			t.Fatalf("visible card missed click at width %g", width)
		}
		clicks = 0
	}
}
