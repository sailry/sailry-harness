package welcome

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop"
	"github.com/sailry/sailry-harness/sdk/desktop/theme"
)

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
		Empty:  func(c *ui.Context) { ui.Text("Empty") },
	}
	compact := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		w.RenderWithStarters = func(h float32, draw func(*ui.Context)) {
			height = h
			if draw != nil {
				draw(c)
			}
		}
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			ui.DynamicOn(compact.Get, func(on bool) {
				w.Compact = on
				Render(c, w, cfg)
			})
		})
	}, 360, 600)
	t.Cleanup(tt.Close)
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
	tt.ClickAt(b.Center())
	tt.Frame()
	if opened != 1 {
		t.Fatalf("opened %d destinations", opened)
	}
	cfg.Targets = []desktop.WelcomeTarget{}
	compact.Set(true)
	tt.Frame()
	if height != 0 || tt.HasText("Action") || tt.HasText("Alpha") || !tt.HasText("Empty") {
		t.Fatalf("unexpected compact page %v, strip %g", tt.Texts(), height)
	}
}

func TestRetainedComposerAndStarterInteractions(t *testing.T) {
	var mounted, runs int
	visible := ui.NewSignal(true)
	cfg := Config{Cards: []Card{
		{ID: "one", Label: "First", Run: func() { runs++ }},
		{ID: "two", Label: "Second", Visible: visible.Get, Run: func() { runs++ }},
	}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		w := desktop.WelcomeContext{RenderWithStarters: func(height float32, draw func(*ui.Context)) {
			mounted++
			draw(c)
			ui.TextInput(ui.NewSignal("")).Label("Draft")
		}}
		ui.Column().Style(s.Size(s.Fill)).Children(func() { Render(c, w, cfg) })
	}, 720, 420)
	t.Cleanup(tt.Close)
	tt.Frame()
	if err := tt.Focus("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Type("kept")
	tt.Resize(320, 380)
	visible.Set(false)
	tt.Frame()
	field, ok := tt.AccessByRole(ui.RoleTextField, "Draft")
	if !ok || !field.Focused || field.Value != "kept" || tt.HasText("Second") || mounted != 1 {
		t.Fatalf("resizing or changing starters replaced the draft: mounts=%d field=%+v texts=%q", mounted, field, tt.Texts())
	}
	first, ok := tt.AccessByRole(ui.RoleButton, "First")
	if !ok || first.Offscreen {
		t.Fatal("missing starter")
	}
	tt.MoveTo(first.Bounds.Center())
	tt.Advance(350 * time.Millisecond)
	raised, _ := tt.AccessByRole(ui.RoleButton, "First")
	if raised.Bounds.Y >= first.Bounds.Y {
		t.Fatalf("starter did not rise on hover: %v -> %v", first.Bounds, raised.Bounds)
	}
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.Advance(350 * time.Millisecond)
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Advance(350 * time.Millisecond)
	focused, _ := tt.AccessByRole(ui.RoleButton, "First")
	if !focused.Focused || focused.Bounds.Y >= first.Bounds.Y {
		t.Fatalf("keyboard focus did not raise the starter: %+v", focused)
	}
	tt.Key(0, ui.KeyEnter)
	if runs != 1 {
		t.Fatalf("keyboard activation ran %d actions", runs)
	}
}

func TestWelcomeCatalogKeepsDraftAndUsesCurrentAction(t *testing.T) {
	version := ui.NewSignal(0)
	var mounted, opened int
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		w := desktop.WelcomeContext{ReadTargets: func() []desktop.WelcomeTarget {
			v := version.Get()
			if v == 0 {
				return nil
			}
			icon := "first"
			if v >= 3 {
				icon = "second"
			}
			return []desktop.WelcomeTarget{{ID: "a", Label: "Alpha", AvatarKey: icon,
				Avatar: func(*ui.Context, float32) { ui.Text(icon) }, Open: func() { opened = v }}}
		}, RenderWithStarters: func(float32, func(*ui.Context)) {
			mounted++
			ui.TextInput(ui.NewSignal("")).Label("Draft")
		}}
		ui.Column().Style(s.Size(s.Fill)).Children(func() { Render(c, w, Config{}) })
	}, 720, 420)
	t.Cleanup(tt.Close)
	tt.Frame()
	if err := tt.Focus("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Type("kept")
	for v := 1; v <= 3; v++ {
		version.Set(v)
		tt.Frame()
		field, ok := tt.AccessByRole(ui.RoleTextField, "Draft")
		if !ok || !field.Focused || field.Value != "kept" || mounted != 1 || !tt.HasText("Alpha") || tt.HasText("second") != (v == 3) {
			t.Fatalf("catalog %d: mounts=%d draft=%+v texts=%q", v, mounted, field, tt.Texts())
		}
		if v == 2 {
			if err := tt.Click("Alpha"); err != nil || opened != v {
				t.Fatalf("obsolete destination action: version=%d err=%v", opened, err)
			}
			if err := tt.Focus("Draft"); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestWelcomeTargetStarterTracksLiveCatalog(t *testing.T) {
	version := ui.NewSignal(0)
	var opened, mounts int
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		w := desktop.WelcomeContext{
			ReadTargets: func() []desktop.WelcomeTarget {
				v := version.Get()
				if v == 0 || v == 3 {
					return nil
				}
				return []desktop.WelcomeTarget{{ID: "bot", Label: "Bot", Open: func() { opened = v }}}
			},
			RenderWithStarters: func(_ float32, draw func(*ui.Context)) {
				mounts++
				draw(c)
				ui.TextInput(ui.NewSignal("")).Label("Draft")
			},
		}
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			Render(c, w, Config{Cards: []Card{
				{ID: "always", Label: "Always", Run: func() {}},
				{ID: "starter", Label: "Ask bot", TargetID: "bot"},
			}})
		})
	}, 720, 480)
	t.Cleanup(tt.Close)
	tt.Frame()
	if err := tt.Focus("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Type("kept")
	for v := 0; v <= 3; v++ {
		version.Set(v)
		tt.Frame()
		show := v == 1 || v == 2
		field, ok := tt.AccessByRole(ui.RoleTextField, "Draft")
		if !ok || !field.Focused || field.Value != "kept" || mounts != 1 || tt.HasText("Ask bot") != show || tt.HasText("Bot") != show {
			t.Fatalf("catalog %d: mounts=%d draft=%+v texts=%q", v, mounts, field, tt.Texts())
		}
		if show {
			if err := tt.Click("Ask bot"); err != nil || opened != v {
				t.Fatalf("catalog %d: action=%d err=%v", v, opened, err)
			}
			if err := tt.Focus("Draft"); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestWelcomeOnlyStarterCanAppearAndDisappearWithoutReplacingDraft(t *testing.T) {
	for _, card := range []Card{
		{ID: "target", Label: "Ask bot", TargetID: "bot"},
		{ID: "page", Label: "Open page", Page: "settings"},
	} {
		t.Run(card.ID, func(t *testing.T) { checkOnlyStarter(t, card) })
	}
}

func checkOnlyStarter(t *testing.T, card Card) {
	available := ui.NewSignal(false)
	mounts := 0
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		w := desktop.WelcomeContext{
			ReadTargets: func() []desktop.WelcomeTarget {
				if available.Get() {
					return []desktop.WelcomeTarget{{ID: "bot", Label: "Bot", Open: func() {}}}
				}
				return nil
			},
			PageAction: func(page string) func() {
				if available.Get() && page == "settings" {
					return func() {}
				}
				return nil
			},
			RenderWithStarters: func(height float32, draw func(*ui.Context)) {
				mounts++
				ui.Column().Style(s.MinHeight(height)).Children(func() {
					if draw != nil {
						draw(c)
					}
				})
				ui.TextInput(ui.NewSignal("")).Label("Draft")
			},
		}
		Render(c, w, Config{Cards: []Card{card}})
	}, 720, 480)
	defer tt.Close()
	if err := tt.Focus("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Type("kept")
	for _, show := range []bool{false, true, false} {
		available.Set(show)
		tt.Frame()
		field, ok := tt.AccessByRole(ui.RoleTextField, "Draft")
		if !ok || !field.Focused || field.Value != "kept" || mounts != 1 || tt.HasText(card.Label) != show {
			t.Fatalf("show=%t mounts=%d field=%+v texts=%q", show, mounts, field, tt.Texts())
		}
	}
}

func TestDestinationWheelBubblesAtHorizontalBoundary(t *testing.T) {
	var bubbled []float32
	w := desktop.WelcomeContext{}
	for _, label := range []string{"Alpha", "Beta", "Gamma", "Delta", "Epsilon"} {
		w.Targets = append(w.Targets, desktop.WelcomeTarget{ID: label, Label: label, Open: func() {}})
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Size(s.Fill)).OnScroll(func(ev ui.ScrollEvent) bool {
			bubbled = append(bubbled, ev.DY)
			return true
		}).Children(func() { destinations(c, func() float32 { return 320 }, w, nil) })
	}, 320, 200)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	for _, dy := range []float32{-20, 800, 20, -800, -20} {
		tt.Scroll(ui.Point{X: 160, Y: 60}, 0, dy)
		tt.Frame()
		tt.Frame()
	}
	if len(bubbled) != 3 || bubbled[0] != -20 || bubbled[1] != 20 || bubbled[2] != -20 {
		t.Fatalf("wheel deltas passed to parent: %v", bubbled)
	}
}

func TestDestinationRevealAndWheel(t *testing.T) {
	var opened string
	w := desktop.WelcomeContext{TargetID: "Zeta", RenderWithStarters: func(float32, func(*ui.Context)) {}}
	for _, name := range []string{"Alpha", "Beta", "Gamma", "Delta", "Epsilon", "Zeta"} {
		w.Targets = append(w.Targets, desktop.WelcomeTarget{ID: name, Label: name, Open: func() { opened = name }})
	}
	cfg := Config{Pinned: &desktop.WelcomeTarget{Label: "Project", Open: func() { opened = "Project" }}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Size(s.Fill)).Children(func() { Render(c, w, cfg) })
	}, 360, 400)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	button := func(name string) ui.AccessInfo {
		t.Helper()
		b, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || b.Offscreen {
			t.Fatalf("%s not visible: %+v", name, b)
		}
		return b
	}
	fixed := button("Project").Bounds
	last := button("Zeta")
	if !last.Selected {
		t.Fatal("active destination lost its selected state")
	}
	tt.ClickAt(last.Bounds.Center())
	if opened != "" {
		t.Fatalf("selected destination opened again: %s", opened)
	}
	tt.Scroll(last.Bounds.Center(), 0, -800)
	tt.Frame()
	tt.Frame()
	first := button("Alpha")
	if button("Project").Bounds != fixed {
		t.Fatal("pinned destination scrolled with the contacts")
	}
	tt.ClickAt(first.Bounds.Center())
	if opened != "Alpha" {
		t.Fatalf("wheel did not reveal a clickable contact: %s", opened)
	}
	tt.Resize(800, 400)
	tt.Frame()
	button("Zeta")
	tt.ClickAt(button("Project").Bounds.Center())
	if opened != "Project" {
		t.Fatalf("pinned action did not run: %s", opened)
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
	width := ui.NewSignal(float32(752))
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(s.Size(s.Fill)).Children(func() { fan(c, width.Get, cards) })
	}, 752, 160)
	t.Cleanup(tt.Close)
	for _, widthNext := range []float32{752, 544, 410, 752} {
		width.Set(widthNext)
		tt.Frame()
		tt.ClickAt(ui.Point{X: widthNext / 2, Y: fanHeight + 5})
		tt.Frame()
		if clicks != 0 {
			t.Fatalf("hidden card captured an editor click at width %g", widthNext)
		}
		tt.ClickAt(ui.Point{X: widthNext / 2, Y: fanHeight - 24})
		tt.Frame()
		if clicks != 1 {
			t.Fatalf("visible card missed click at width %g", widthNext)
		}
		clicks = 0
	}
}
