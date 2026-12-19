//go:build mygo1

package composer_test

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// A session's card keeps its place before there is anything to list.
func TestOverviewCardWithNothingToList(t *testing.T) {
	uitest.Parallel(t)
	o := &composer.Overview{Session: true}
	if !composer.OverviewCardShown(o) {
		t.Fatal("a session with nothing to list has no card")
	}
	state := &composer.OverviewState{}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Padding(24)).Children(func() {
			composer.OverviewPanel(c, state, o)
		})
	}, 400, 400, "en")
	if _, ok := tt.AccessByRole(ui.RoleComplementary, i18n.In("en", "chat_assets_title")); !ok {
		t.Fatalf("no card: %q", tt.Texts())
	}
	if !tt.HasText(i18n.In("en", "meter_state_unknown")) {
		t.Fatalf("missing usage state: %q", tt.Texts())
	}
	for _, key := range []string{"chat_assets_no_progress", "chat_assets_no_activity", "git_no_changes", "chat_assets_no_sources", "chat_assets_no_output"} {
		if tt.HasText(i18n.In("en", key)) {
			t.Errorf("unexpected placeholder %s: %q", key, tt.Texts())
		}
	}
	for _, inventory := range []composer.Overview{{Loading: true}, {Failed: true}, {More: true}} {
		inventory.Session = true
		*o = inventory
		state.Refresh()
		tt.Frame()
		if tt.HasText(i18n.In("en", "chat_assets_no_output")) || tt.HasText(i18n.In("en", "chat_assets_no_sources")) {
			t.Errorf("incomplete inventory reported as empty: %q", tt.Texts())
		}
	}
	o.More = false
	o.Output = []composer.OverviewAsset{{ID: "output", Name: "fixture.html"}}
	o.Changes = []composer.OverviewChange{{Path: "main.go", Added: 1}}
	state.Refresh()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "fixture.html"); !ok || !tt.HasText("main.go") || tt.HasText(i18n.In("en", "chat_assets_no_output")) || tt.HasText(i18n.In("en", "git_no_changes")) || tt.HasText(i18n.In("en", "chat_assets_sources")) {
		t.Fatalf("only populated sections should appear: %q", tt.Texts())
	}
}

// Only the compact popover repeats the run status and elapsed time.
func TestOverviewStatusOnlyInPopover(t *testing.T) {
	uitest.Parallel(t)
	const elapsed = "5s"
	state := i18n.In("en", "chat_running")
	progress := i18n.In("en", "chat_assets_progress")
	for _, view := range []struct {
		name   string
		docked bool
		width  int
	}{{"card", true, 400}, {"narrow popover", false, 360}} {
		t.Run(view.name, func(t *testing.T) {
			uitest.Parallel(t)
			o := &composer.Overview{
				Session: true, Turn: true, Status: conversation.Running, Elapsed: 5 * time.Second,
				Steps: []conversation.Step{{Text: "Check the head", State: conversation.StepInProgress}},
			}
			s := &composer.OverviewState{Docked: view.docked}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Dark)
				ui.Column().Style(style.Size(style.Fill), style.Padding(24), style.Align(style.End)).Children(func() {
					if s.Docked {
						composer.OverviewPanel(c, s, o)
					} else {
						composer.OverviewButton(c, s, o, 32)
					}
				})
			}, view.width, 600, "en")
			if !view.docked {
				if err := tt.Click(i18n.In("en", "chat_assets_title")); err != nil {
					t.Fatal(err)
				}
				tt.Advance(200 * time.Millisecond)
			}
			tt.Frame()
			find := func(text string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(text)
				if !ok {
					t.Fatalf("no %q: %q", text, tt.Texts())
				}
				return r
			}
			heading := find(progress)
			if view.docked {
				if tt.HasText(state) || tt.HasText(elapsed) {
					t.Fatalf("docked context repeats the run status: %q", tt.Texts())
				}
				return
			}
			title, clock := find(state), find(elapsed)
			if title.H > 24 || clock.H > 24 {
				t.Errorf("the head wraps: state %v, time %v", title, clock)
			}
			if title.X+title.W > clock.X {
				t.Errorf("the state %v overlaps the time %v", title, clock)
			}
			if heading.Y <= title.Y+title.H {
				t.Errorf("the progress heading %v is not below the head %v", heading, title)
			}
		})
	}
}

// A long step is one line of the card's progress, cut short, not a block.
func TestOverviewCardStepsOneLine(t *testing.T) {
	uitest.Parallel(t)
	long := strings.Repeat("Read the architecture, ownership and permission boundaries ", 4)
	o := &composer.Overview{Session: true, Steps: []conversation.Step{{Text: long, State: conversation.StepCompleted}}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Padding(24)).Children(func() {
			composer.OverviewPanel(c, &composer.OverviewState{}, o)
		})
	}, 400, 400, "en")
	found := false
	for _, e := range tt.AccessAll() {
		if strings.HasPrefix(e.Name, "Read the architecture") {
			found = true
			if e.Bounds.H > 24 {
				t.Errorf("the step wraps to %v", e.Bounds)
			}
		}
	}
	if !found {
		t.Fatalf("no step: %q", tt.Texts())
	}
}

func TestSessionOverviewUsesCurrentChoicesAndChanges(t *testing.T) {
	uitest.Parallel(t)
	s := composer.New("chosen")
	s.Project = "project"
	s.Permission = composer.SmartAccess
	ctx := &composer.Context{
		Projects: []composer.Project{{ID: "project", Name: "My project"}},
		Models:   []composer.Model{{ID: "other", Name: "Other model"}, {ID: "chosen", Name: "Selected model"}},
	}
	o := &composer.Overview{
		Session:    true,
		Changes:    []composer.OverviewChange{{Path: "file.go", Added: 19, Removed: 6}},
		GitChanges: &composer.Changes{Added: 63, Removed: 13},
		Sources:    []composer.OverviewAsset{{ID: "source", Name: "docs/report.md"}},
		Output:     []composer.OverviewAsset{{ID: "result", Name: "results/report.html"}},
	}
	state := &composer.OverviewState{}
	var bind func()
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		bind = func() { o.BindSession(c, s, ctx, "My project\uff1aSession") }
		bind()
		ui.Column().Style(style.Size(style.Fill)).Children(func() {
			composer.OverviewPanelButton(c, state, o, 28, true, func() {})
			composer.OverviewPanel(c, state, o)
		})
	}, 320, 780, "en")
	if !tt.HasText("Selected model") || !tt.HasText("Session") || !tt.HasText(i18n.In("en", "composer_permission_smart")) || !tt.HasText("+63") || !tt.HasText("+19") {
		t.Fatalf("wrong session details: %q", tt.Texts())
	}
	project, hasProject := tt.Find("My project")
	session, hasSession := tt.Find("Session")
	if !hasProject || !hasSession || project.Y >= session.Y || project.X != session.X || tt.HasText(i18n.In("en", "chat_assets_project")) {
		t.Fatalf("unexpected container metadata: %q", tt.Texts())
	}
	output, ok := tt.AccessByRole(ui.RoleButton, "results/report.html")
	if !ok {
		t.Fatal("missing output tile")
	}
	if tt.HasText("report.md") {
		t.Fatal("sources should start collapsed")
	}
	if err := tt.Click(i18n.In("en", "chat_assets_sources") + " 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	prev := output.Bounds.Y
	for _, name := range []string{"file.go", "report.md"} {
		row, ok := tt.Find(name)
		if !ok || row.Y <= prev {
			t.Fatalf("expected outputs, changes and sources in order: %q", tt.Texts())
		}
		prev = row.Y
	}
	s.Project, s.Model, ctx.HideDevelopment = "", "missing", true
	bind()
	state.Refresh()
	tt.Frame()
	if _, stale := tt.Find("My project"); stale || !tt.HasText("My project\uff1aSession") || !tt.HasText(i18n.In("en", "composer_no_model")) || tt.HasText("Selected model") || tt.HasText("Other model") || tt.HasText(i18n.In("en", "composer_permission_smart")) {
		t.Fatalf("stale session details: %q", tt.Texts())
	}
}

func TestOverviewHeaderTracksWorktreeAcrossSessions(t *testing.T) {
	uitest.Parallel(t)
	git := &composer.Changes{Added: 402, Removed: 115}
	withChanges := &composer.Overview{Session: true, GitChanges: git, Changes: []composer.OverviewChange{{Path: "test.go", Added: 7, Removed: 2}}}
	other := &composer.Overview{Session: true, GitChanges: git}
	o := ui.NewSignal(withChanges)
	state := &composer.OverviewState{}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Dynamic(func() { composer.OverviewPanelButton(c, state, o.Get(), 28, false, func() {}) })
	}, 360, 60, "en")
	for _, current := range []*composer.Overview{withChanges, other, withChanges} {
		o.Set(current)
		tt.Frame()
		if !tt.HasText("+402") || !tt.HasText("-115") || tt.HasText("+7") {
			t.Fatalf("different totals for the same worktree: %q", tt.Texts())
		}
	}
	*git = composer.Changes{}
	state.Refresh()
	tt.Frame()
	if tt.HasText("+402") || tt.HasText("+7") {
		t.Fatalf("clean worktree shows stale counts: %q", tt.Texts())
	}
}

func TestDockedContextMeterAndStoppedOutput(t *testing.T) {
	uitest.Parallel(t)
	usage := &conversation.ContextStats{Tokens: new(uint64(2000)), Limit: 10000}
	usage.Steps = []conversation.ContextStep{{Tokens: usage.Tokens, Parts: []conversation.ContextPart{{Key: "meter_user", Tokens: usage.Tokens}}}}
	o := &composer.Overview{Session: true, Usage: usage, Status: conversation.Cancelled,
		Steps:  []conversation.Step{{Text: "Verify report", State: conversation.StepInProgress}},
		Output: []composer.OverviewAsset{{ID: "result", Name: "report.md"}},
	}
	state := &composer.OverviewState{Docked: true}
	tt := overviewSectionTester(state, o)
	label := i18n.In("en", "chat_assets_usage")
	part := i18n.In("en", "meter_user")
	for _, expanded := range []bool{false, true, false} {
		meter, ok := tt.AccessByRole(ui.RoleDisclosure, label)
		if !ok || meter.Expanded != expanded || tt.HasText(part) != expanded || !tt.HasText("20%") || !tt.HasText(i18n.In("en", "chat_assets_generated")) || !tt.HasText(i18n.In("en", "turn_cancelled")) {
			t.Fatalf("expanded=%v, unexpected stopped session details: %q", expanded, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: meter.Bounds.X + 12, Y: meter.Bounds.Y + meter.Bounds.H/2})
		tt.Frame()
	}
	usage.Steps = nil
	state.Refresh()
	tt.Frame()
	if meter, ok := tt.AccessByRole(ui.RoleDisclosure, label); !ok || !meter.Expanded || tt.HasText(part) || !tt.HasText("20%") || !tt.HasText(i18n.In("en", "meter_left", "count", "8k")) {
		t.Fatalf("stale meter details: %q", tt.Texts())
	}
}
