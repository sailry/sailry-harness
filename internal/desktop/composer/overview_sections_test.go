package composer_test

import (
	"fmt"
	"image"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func overviewSectionTester(s *composer.OverviewState, o *composer.Overview) *ui.Tester {
	return uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Padding(24), style.Align(style.End), style.Background(func() style.Color { return theme.Of(c).Background })).Children(func() {
			if s.Docked {
				composer.OverviewPanel(c, s, o)
			} else {
				composer.OverviewButton(c, s, o, 32)
			}
		})
	}, 420, 870, "en")
}

func TestOverviewSectionDisclosure(t *testing.T) {
	uitest.Parallel(t)
	const step, child, first, last = "Check the overview", "Review agent", "First artifact", "Last artifact"
	en := func(key string) string { return i18n.In("en", key) }
	status := en("chat_running")
	summary := i18n.In("en", "subagent_count", "completed", 1, "total", 1)

	sections := []struct{ heading, row string }{
		{en("chat_assets_progress"), step},
		{en("chat_assets_activity"), summary},
		{en("chat_assets_changes"), "fixture.go"},
		{en("chat_assets_output"), first},
		{en("chat_assets_sources"), "Example source"},
	}
	for _, tc := range []struct {
		name   string
		docked bool
	}{{"card", true}, {"popover", false}} {
		t.Run(tc.name, func(t *testing.T) {
			uitest.Parallel(t)
			s := &composer.OverviewState{Docked: tc.docked}
			popover := !tc.docked
			sections := slices.Clone(sections)
			all := en("chat_assets_all") + " 5"
			if tc.docked {
				all = en("chat_assets_view_more")
				sections[1].row = child
				for i, n := range []int{0, 1, 1, 5, 1} {
					if n > 0 {
						sections[i].heading += fmt.Sprintf(" %d", n)
					}
				}
			}
			role := ui.RoleDisclosure
			if popover {
				role = ui.RoleButton
			}
			var opened []bool
			var asset string
			o := &composer.Overview{
				Session: true, Turn: true, Status: conversation.Running, Elapsed: 5 * time.Second,
				Steps:    []conversation.Step{{Text: step, State: conversation.StepCompleted}, {Text: "Apply changes"}},
				Children: []composer.OverviewChild{{ID: "child", Name: child, Completed: true, Status: "turn_completed"}},
				Changes:  []composer.OverviewChange{{Path: "fixture.go", Added: 7, Removed: 3}},
				Output: []composer.OverviewAsset{
					{ID: "first", Name: first, Icon: icons.File},
					{ID: "second", Name: "Second artifact", Icon: icons.File},
					{ID: "third", Name: "Third artifact", Icon: icons.File},
					{ID: "fourth", Name: "Fourth artifact", Icon: icons.File},
					{ID: "last", Name: last, Icon: icons.File},
				},
				Citations: []conversation.Citation{{Title: "Example source", URI: "https://example.com"}},
				Opened:    func(open bool) { opened = append(opened, open) },
				OpenAsset: func(id string) { asset = id },
			}
			tt := overviewSectionTester(s, o)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			if popover {
				click(en("chat_assets_title"))
				tt.Advance(200 * time.Millisecond)
			} else {
				click(sections[4].heading)
			}
			check := func(folded string) {
				t.Helper()
				for _, section := range sections {
					want := section.heading != folded
					h, ok := tt.AccessByRole(role, section.heading)
					_, row := tt.AccessNamed(section.row)
					if !ok || !h.Focusable || h.Expanded != want || row != want {
						t.Fatalf("folded %q: heading %+v (found %v), row %q present %v", folded, h, ok, section.row, row)
					}
				}
				for _, text := range []string{status, "5s"} {
					if _, ok := tt.AccessNamed(text); ok != popover {
						t.Errorf("folded %q: unexpected status visibility for %q: %v", folded, text, ok)
					}
				}
				for _, text := range []string{"1/2", "+7", "−3"} {
					if !popover && text == "1/2" {
						h, _ := tt.AccessByRole(role, sections[0].heading)
						if h.Description != text {
							t.Errorf("progress description = %q, want %q", h.Description, text)
						}
					}
					if _, ok := tt.Find(text); !ok {
						t.Errorf("folded %q: lost status or tally %q", folded, text)
					}
				}
				if _, ok := tt.AccessByRole(ui.RoleButton, status); ok {
					t.Error("the current run status became a disclosure")
				}
				if s.Open() != popover || !slices.Equal(opened, []bool{true}) {
					t.Fatalf("folded %q: visibility changed: open=%v, notifications=%v", folded, s.Open(), opened)
				}
			}
			check("")
			for _, section := range sections {
				click(section.heading)
				check(section.heading)
				click(section.heading)
				check("")
			}

			hasRow := func(name string) bool {
				_, ok := tt.AccessNamed(name)
				return ok
			}
			if hasRow(last) != tc.docked || tt.HasText(child) != tc.docked {
				t.Fatalf("the cap or subagent summary was bypassed: %q", tt.Texts())
			}
			if popover {
				click(all)
				click(summary)
			}
			for _, item := range []struct{ heading, row, other string }{
				{sections[3].heading, last, child},
				{sections[1].heading, child, last},
			} {
				click(item.heading)
				if hasRow(item.row) || !hasRow(item.other) {
					t.Fatalf("folding %q did not hide only its rows: %q", item.heading, tt.Texts())
				}
				click(item.heading)
				_, hasAll := tt.AccessByRole(ui.RoleButton, all)
				_, hasSummary := tt.AccessByRole(ui.RoleButton, summary)
				if !hasRow(item.row) || hasAll || hasSummary {
					t.Fatalf("reopening %q lost its list expansion: %q", item.heading, tt.Texts())
				}
			}

			output, preceding := sections[3].heading, sections[4].heading
			if tc.docked {
				preceding = sections[1].heading
			}
			click(preceding)
			tt.Key(0, ui.KeyTab)
			if !tt.Focused(output) {
				t.Fatal("Tab did not skip the folded rows")
			}
			tt.Key(ui.Shift, ui.KeyTab)
			if !tt.Focused(preceding) {
				t.Fatal("Shift-Tab did not return to the folded heading")
			}
			click(output)
			for _, key := range []ui.Key{ui.KeyEnter, ui.KeySpace, ui.KeyEnter} {
				before, _ := tt.AccessByRole(role, output)
				tt.Key(0, key)
				after, _ := tt.AccessByRole(role, output)
				if !after.Focused || after.Expanded == before.Expanded || hasRow(last) != after.Expanded || s.Open() != popover {
					t.Fatalf("keyboard disclosure lost focus, rows or visibility: %+v -> %+v", before, after)
				}
			}
			click(first)
			want := []bool{true}
			if popover {
				want = append(want, false)
			}
			if asset != "first" || s.Open() || !slices.Equal(opened, want) {
				t.Fatalf("opening an asset: id=%q, open=%v, notifications=%v", asset, s.Open(), opened)
			}
		})
	}
}

func TestOverviewChildRowsAndChangesFold(t *testing.T) {
	uitest.Parallel(t)
	en := func(key string) string { return i18n.In("en", key) }
	working := en("chat_running")
	var child, change string
	o := &composer.Overview{
		Session: true,
		Children: []composer.OverviewChild{
			{ID: "planner", Name: "Planner", Status: "chat_running", Running: true},
			{ID: "reviewer", Name: "Reviewer", Status: "turn_completed", Completed: true},
		},
		Output: []composer.OverviewAsset{
			{ID: "1", Name: "First artifact", Icon: icons.File},
			{ID: "2", Name: "Second artifact", Icon: icons.File},
			{ID: "3", Name: "Third artifact", Icon: icons.File},
			{ID: "4", Name: "Fourth artifact", Icon: icons.File},
			{ID: "5", Name: "Last artifact", Icon: icons.File},
		},
		OpenChild:  func(id string) { child = id },
		OpenAsset:  func(string) {},
		OpenChange: func(_, path string) { change = path },
	}
	const files = 40
	for i := range files {
		o.Changes = append(o.Changes, composer.OverviewChange{Turn: "turn", Path: fmt.Sprintf("pkg/file%02d.go", i), Added: 1})
	}
	s := &composer.OverviewState{Docked: true}
	tt := overviewSectionTester(s, o)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	press := func(r ui.Rect) {
		tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		tt.Frame()
	}

	// Docked assistants expose their active status without a second disclosure.
	if !tt.HasText("Planner") || !tt.HasText("Reviewer") || !tt.HasText(working) {
		t.Fatalf("subagent rows lost status or names: %q", tt.Texts())
	}
	planner, ok := tt.AccessByRole(ui.RoleButton, "Planner")
	if !ok || planner.Description != working {
		t.Fatalf("the running subagent lost its accessible status: %+v (found %v)", planner, ok)
	}
	if reviewer, ok := tt.AccessByRole(ui.RoleButton, "Reviewer"); !ok || reviewer.Description != en("turn_completed") {
		t.Fatalf("the finished subagent lost its accessible status: %+v (found %v)", reviewer, ok)
	}
	press(planner.Bounds)
	if child != "planner" {
		t.Fatalf("a subagent row did not open its session: %q", child)
	}

	// Expanding changes leaves the five recent outputs visible.
	fold, all, outputAll := en("chat_assets_fold"), en("chat_assets_show_more")+fmt.Sprintf(" %d", files), en("chat_assets_view_more")
	if _, ok := tt.AccessByRole(ui.RoleButton, fold); ok {
		t.Fatal("a capped list shows a fold row")
	}
	click(all)
	last := fmt.Sprintf("pkg/file%02d.go", files-1)
	hasButton := func(label string) bool {
		_, ok := tt.AccessByRole(ui.RoleButton, label)
		return ok
	}
	if hasButton(all) || hasButton(outputAll) || !hasButton("Last artifact") {
		t.Fatalf("showing the changes whole changed another section: %q", tt.Texts())
	}
	tt.Scroll(ui.Point{X: 200, Y: 400}, 0, 1000000)
	tt.Frame()
	end, ok := tt.AccessByRole(ui.RoleButton, last)
	b, folds := tt.AccessByRole(ui.RoleButton, fold)
	if !ok || !folds || b.Bounds.H <= 0 || b.Bounds.Y < end.Bounds.Y+end.Bounds.H {
		t.Fatalf("no fold row after the last change at the scrolled end: last %+v, fold %+v (found %v)", end, b, folds)
	}
	press(b.Bounds)
	if tt.HasText("file39.go") || !tt.HasText("file00.go") || hasButton(outputAll) || !hasButton("Last artifact") {
		t.Fatalf("folding did not return the changes to their first rows: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, fold); ok {
		t.Fatal("the fold row stays on a capped list")
	}
	shown, ok := tt.AccessByRole(ui.RoleButton, all)
	if !ok || !shown.Focused || shown.Bounds.H <= 0 || shown.Bounds.Y < 24 || shown.Bounds.Y+shown.Bounds.H > 24+740 {
		t.Fatalf("the row showing the changes whole is not focused in view after folding: %+v (found %v)", shown, ok)
	}

	// The keyboard shows the list whole again from the focused row.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("file39.go") || hasButton(all) {
		t.Fatalf("Enter did not show the changes whole: %q", tt.Texts())
	}
	if change != "" || s.Open() {
		t.Fatalf("folding opened a change or the popover: %q, %v", change, s.Open())
	}
}

func TestOverviewSectionChevron(t *testing.T) {
	uitest.Parallel(t)
	o := &composer.Overview{Session: true, Steps: []conversation.Step{{Text: "Verify layout", State: conversation.StepCompleted}}}
	tt := overviewSectionTester(&composer.OverviewState{Docked: true}, o)
	const scale = 2
	tt.SetScale(scale)
	title := i18n.In("en", "chat_assets_progress")
	h, ok := tt.AccessByRole(ui.RoleDisclosure, title)
	tally, counted := tt.Find("1/1")
	if !ok || !counted {
		t.Fatalf("no progress heading or tally: %q", tt.Texts())
	}
	r := h.Bounds
	// The leading tree arrow stays visible without hover in both states.
	ink := func() image.Rectangle {
		t.Helper()
		current, _ := tt.AccessByRole(ui.RoleDisclosure, title)
		count, _ := tt.Find("1/1")
		if current.Bounds != r || count != tally {
			t.Fatalf("the title or tally moved: %v -> %v, %v -> %v", r, current.Bounds, tally, count)
		}
		img := tt.Image()
		const slot = 14
		x0, y0 := int(scale*r.X), int(scale*(r.Y+(r.H-slot)/2))
		bg := int(img.RGBAAt(x0, y0).R)
		var drawn image.Rectangle
		for y := y0; y < y0+scale*slot; y++ {
			for x := x0; x < x0+scale*slot; x++ {
				if int(img.RGBAAt(x, y).R)-bg > 24 {
					drawn = drawn.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		return drawn
	}
	if got := ink(); got.Dx() <= got.Dy() {
		t.Fatalf("missing expanded tree chevron: %v", got)
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	if got := ink(); got.Dx() <= got.Dy() {
		t.Fatalf("hovering the expanded heading did not show a down chevron: %v", got)
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	if got := ink(); got.Dy() <= got.Dx() {
		t.Fatalf("folding under hover did not show a right chevron: %v", got)
	}
	tt.MoveTo(ui.Point{X: 0, Y: 0})
	if got := ink(); got.Dy() <= got.Dx() {
		t.Fatalf("missing folded tree chevron: %v", got)
	}
}

func TestOverviewMoreRowMatchesExpandRow(t *testing.T) {
	uitest.Parallel(t)
	en := func(key string) string { return i18n.In("en", key) }
	var loaded []bool
	o := &composer.Overview{
		Session: true,
		Changes: []composer.OverviewChange{
			{Path: "a.go", Added: 1},
			{Path: "b.go", Added: 1},
			{Path: "c.go", Added: 1},
			{Path: "d.go", Added: 1},
		},
		Sources: []composer.OverviewAsset{
			{ID: "s1", Name: "first.md", Icon: icons.File},
			{ID: "s2", Name: "second.md", Icon: icons.File},
		},
		More: true,
		Load: func(more bool) { loaded = append(loaded, more) },
	}
	tt := overviewSectionTester(&composer.OverviewState{Docked: true}, o)
	allRow, ok := tt.AccessByRole(ui.RoleButton, en("chat_assets_show_more")+" 4")
	if !ok {
		t.Fatalf("no expand row: %q", tt.Texts())
	}
	moreLabel := en("chat_assets_view_more")
	moreRow, ok := tt.AccessByRole(ui.RoleButton, moreLabel)
	if !ok {
		t.Fatalf("no Show earlier row: %q", tt.Texts())
	}
	if moreRow.Bounds.X != allRow.Bounds.X || moreRow.Bounds.W != allRow.Bounds.W || moreRow.Bounds.H != allRow.Bounds.H {
		t.Fatalf("Show earlier bounds %+v do not match All row bounds %+v", moreRow.Bounds, allRow.Bounds)
	}
	if err := tt.Click(moreLabel); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(loaded) != 0 || !tt.HasText(en("chat_assets_back")) {
		t.Fatal("opening the history must not issue a cursorless read")
	}
	if err := tt.Click(en("chat_assets_more")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(loaded, []bool{true}) {
		t.Fatalf("Load calls = %v, want [true]", loaded)
	}
}

func TestOverviewChangeLineColumnsAligned(t *testing.T) {
	uitest.Parallel(t)
	o := &composer.Overview{
		Session: true,
		Changes: []composer.OverviewChange{
			{Path: "workshop.go", Added: 115, Removed: 49},
			{Path: "build_fig.py", Added: 43, Removed: 0},
			{Path: "workshop_catalog.go", Added: 53, Removed: 55},
		},
	}
	tt := overviewSectionTester(&composer.OverviewState{Docked: true}, o)
	rightEdge := func(text string) float32 {
		t.Helper()
		b, ok := tt.Find(text)
		if !ok {
			t.Fatalf("missing diff stat %q in %q", text, tt.Texts())
		}
		return b.X + b.W
	}
	// Align paired counts. A lone count uses the full trailing edge.
	wantAddRight := rightEdge("+211")
	for _, label := range []string{"+115", "+53"} {
		if got := rightEdge(label); got != wantAddRight {
			t.Fatalf("added column %q right edge = %.1f, want %.1f", label, got, wantAddRight)
		}
	}

	wantRemRight := rightEdge("−104")
	for _, label := range []string{"−49", "+43", "−55"} {
		if got := rightEdge(label); got != wantRemRight {
			t.Fatalf("trailing count %q right edge = %.1f, want %.1f", label, got, wantRemRight)
		}
	}
}

func TestOverviewDisclosureContrast(t *testing.T) {
	uitest.Parallel(t)
	for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
		state := &composer.OverviewState{Docked: true}
		o := &composer.Overview{Session: true, Steps: []conversation.Step{{Text: "Check layout", State: conversation.StepCompleted}}, Changes: []composer.OverviewChange{{Path: "README.md", Added: 1}}}
		tt := uitest.New(func(c *ui.Context) {
			theme.Apply(c, "", mode)
			ui.Column().Style(style.Size(style.Fill), style.Background(func() style.Color { return theme.Of(c).Background })).Children(func() { composer.OverviewPanel(c, state, o) })
		}, 400, 420, 1, "en", uitest.Quiet)
		tt.Frame()
		title := i18n.In("en", "chat_assets_progress")
		label, ok := tt.Find(title)
		if !ok {
			t.Fatalf("missing progress: %q", tt.Texts())
		}
		heading, ok := tt.AccessByRole(ui.RoleDisclosure, title)
		if !ok {
			t.Fatal("missing progress disclosure")
		}
		r := heading.Bounds
		x, y := int(r.X+r.W*0.62), int(r.Y+r.H/2)
		bg := tt.Image().RGBAAt(x, y)
		contrast := func() int {
			img := tt.Image()
			peak := 0
			for y := int(label.Y); y < int(label.Y+label.H); y++ {
				for x := int(label.X); x < int(label.X+label.W); x++ {
					d := int(img.RGBAAt(x, y).R) - int(bg.R)
					peak = max(peak, d, -d)
				}
			}
			return peak
		}
		label.X += 23
		tally, ok := tt.Find("1/1")
		if !ok {
			t.Fatal("missing progress tally")
		}
		label.W = tally.X - label.X - 5
		idle := contrast()
		tt.MoveTo(ui.Point{X: float32(x), Y: float32(y)})
		tt.Frame()
		if hover := contrast(); hover <= idle || tt.Image().RGBAAt(x, y) != bg {
			t.Fatalf("mode %d: hover should increase text contrast only (%d -> %d)", mode, idle, hover)
		}
	}
}

func TestOverviewChangeHoverPadding(t *testing.T) {
	uitest.Parallel(t)
	o := &composer.Overview{Session: true, Changes: []composer.OverviewChange{{Path: "demo.go", Added: 21, Removed: 4}}}
	state := &composer.OverviewState{Docked: true}
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Background(func() style.Color { return theme.Of(c).Background })).Children(func() { composer.OverviewPanel(c, state, o) })
	}, 360, 260, 1, "en", uitest.Quiet)
	tt.Frame()
	row, ok := tt.AccessByRole(ui.RoleButton, "demo.go")
	if !ok {
		t.Fatal("no change row")
	}
	b := row.Bounds
	y := int(b.Y + b.H/2)
	idle := tt.Image().RGBAAt(18, y)
	tt.MoveTo(ui.Point{X: 132, Y: float32(y)})
	tt.Frame()
	current, _ := tt.AccessByRole(ui.RoleButton, "demo.go")
	if current.Bounds != b || b.X != composer.OverviewInset-7 || b.W != 360-2*b.X {
		t.Fatalf("uneven padding or moving hit target: %v -> %v", b, current.Bounds)
	}
	for _, x := range []int{18, 341} {
		if tt.Image().RGBAAt(x, y) == idle {
			t.Fatalf("missing hover gutter at x=%d", x)
		}
	}
}
