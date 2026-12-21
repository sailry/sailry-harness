package conversation

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type childRowActions struct {
	Actions
	opened string
}

func (a *childRowActions) OpenChild(id string) { a.opened = id }

func TestSingleChildUsesCompactClickableActivityRow(t *testing.T) {
	s := New()
	actions := &childRowActions{}
	child := Child{ID: "child-1", Title: "Inspect files", Status: ChildCompleted}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() { s.children(c, []Child{child}, actions) })
	}, 600, 300)
	tt.SetLocale("en")
	tt.Frame()
	row, ok := tt.AccessByRole(ui.RoleButton, child.Title+", Completed")
	if !ok || row.Bounds.H > rowHeight(14) {
		t.Fatalf("child should be a compact activity row with an accessible state, got %+v; text=%q", row, tt.Texts())
	}
	if err := tt.Click(child.Title); err != nil {
		t.Fatal(err)
	}
	if actions.opened != child.ID {
		t.Fatalf("opened child %q, want %q", actions.opened, child.ID)
	}
}

func TestChildRowFitsIdentityBeforeTruncation(t *testing.T) {
	for _, status := range []ChildStatus{ChildRunning, ChildCompleted} {
		s := New()
		k := Child{ID: "child", Model: "gpt-6.3-astra", Status: status}
		title := i18n.In("zh-CN", "chat_child")
		var titleWidth, modelWidth float32
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Dark)
			titleWidth = c.ShapeText(title, st.Of(st.FontSize(textSize(c))), 0).Width
			modelWidth = c.ShapeText(k.Model, st.Of(st.FontSize(textSize(c))), 0).Width
			ui.Dynamic(func() { s.children(c, []Child{k}, &childRowActions{}) })
		}, 444, 100)
		tt.SetLocale("zh-CN")
		tt.Frame()
		name, ok := tt.Find(title)
		model, found := tt.Find(k.Model)
		gap := model.X - name.X - titleWidth
		if !ok || !found || gap < 5 || gap > 7 || model.W+0.5 < modelWidth {
			t.Fatalf("status=%v name=%v gap=%.2f model=%v want width=%.2f", status, name, gap, model, modelWidth)
		}
		if status == ChildCompleted {
			state := i18n.In("zh-CN", "turn_completed")
			row, ok := tt.AccessByRole(ui.RoleButton, title+", "+k.Model+", "+state)
			if !ok || !strings.Contains(row.Description, state) || slices.Contains(tt.Texts(), state) {
				t.Fatalf("completed status belongs in the accessible label and tooltip: %+v %q", row, tt.Texts())
			}
		}
	}
}

func TestSingleChildLongTitleKeepsModelOnscreen(t *testing.T) {
	s := New()
	child := Child{ID: "child-long", Title: "Investigate the complete repository tree and report all findings", Model: "long-child-model-identifier", Status: ChildRunning}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() { s.children(c, []Child{child}, &childRowActions{}) })
	}, 240, 160)
	tt.SetLocale("en")
	tt.Frame()
	running := i18n.In("en", "chat_running")
	row, ok := tt.AccessByRole(ui.RoleButton, child.Title+", "+child.Model+", "+running)
	model, hasModel := tt.Find(child.Model)
	if !ok || !hasModel || model.W <= 0 || row.Bounds.X+row.Bounds.W > 240 || model.X+model.W > 240 || model.Y < row.Bounds.Y || model.Y+model.H > row.Bounds.Y+row.Bounds.H || slices.Contains(tt.Texts(), running) {
		t.Fatalf("long title displaced the single-line model: row=%v model=%v text=%q", row.Bounds, model, tt.Texts())
	}
}

func TestChildIdentityAndState(t *testing.T) {
	for _, tc := range []struct {
		child Child
		key   string
		want  string
	}{
		{Child{Model: "worker", Effort: "high"}, "chat_running", "worker"},
		{Child{Bot: "Reviewer", Model: "worker"}, "chat_running", "Reviewer"},
		{Child{Bot: "Reviewer", Status: ChildFailed, Error: "Permission denied"}, "turn_failed", "Reviewer"},
		{Child{Model: "worker", Unsynced: true}, "chat_status_unsynced", "worker"},
		{Child{Model: "  ", Effort: "high"}, "chat_running", ""},
	} {
		s := New()
		tc.child.ID, tc.child.Title = "child", "Inspect files"
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Light)
			ui.Dynamic(func() { s.children(c, []Child{tc.child}, &childRowActions{}) })
		}, 360, 160)
		tt.SetLocale("zh-CN")
		tt.Frame()
		state := i18n.In("zh-CN", tc.key)
		label := tc.child.Title
		if tc.want != "" {
			label += ", " + tc.want
			if !slices.Contains(tt.Texts(), tc.want) {
				t.Fatalf("missing child identity %q: %q", tc.want, tt.Texts())
			}
		}
		button, ok := tt.AccessByRole(ui.RoleButton, label+", "+state)
		if !ok || slices.Contains(tt.Texts(), state) != (tc.key != "chat_running") || tt.HasText("high") || !strings.Contains(button.Description, state) || !strings.Contains(button.Description, tc.child.Error) {
			t.Fatalf("incorrect child state or tooltip: %+v %q", button, tt.Texts())
		}
	}
}

func TestChildActivityRowsShowQueuedRunningAndFailureStates(t *testing.T) {
	for _, tc := range []struct {
		status ChildStatus
		key    string
	}{
		{ChildQueued, "turn_queued"},
		{ChildRunning, "chat_running"},
		{ChildFailed, "turn_failed"},
		{ChildCompleted, "turn_completed"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			s := New()
			child := Child{ID: "child", Title: "Review", Status: tc.status}
			if tc.status == ChildFailed {
				child.Error = "The child could not start."
			}
			tt := ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Light)
				ui.Dynamic(func() { s.children(c, []Child{child}, &childRowActions{}) })
			}, 260, 160)
			tt.SetLocale("en")
			tt.Frame()
			state := i18n.In("en", tc.key)
			if slices.Contains(tt.Texts(), state) != (tc.status != ChildRunning && tc.status != ChildCompleted) {
				t.Fatalf("unexpected inline state for child without identity: %q", tt.Texts())
			}
			button, ok := tt.AccessByRole(ui.RoleButton, child.Title+", "+state)
			if !ok {
				t.Fatalf("accessible child row omitted status %q: %q", state, tt.Texts())
			}
			if tc.status == ChildFailed {
				tt.MoveTo(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
				tt.Advance(time.Second)
				if !tt.HasText(child.Error) {
					t.Fatalf("hovering failed child did not show its tooltip detail: %q", tt.Texts())
				}
			}
		})
	}
}

func TestChildGroupSummaryOmitsRunningCount(t *testing.T) {
	s := New()
	kids := []Child{
		{ID: "run", Title: "Review files", Status: ChildRunning},
		{ID: "queue", Title: "Inspect tests", Status: ChildQueued},
		{ID: "failed", Title: "Check docs", Status: ChildFailed},
		{ID: "done", Title: "Check docs", Status: ChildCompleted},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() { s.children(c, kids, &childRowActions{}) })
	}, 720, 240)
	tt.SetLocale("en")
	tt.Frame()
	visible := strings.Join(tt.Texts(), " ")
	if strings.Contains(visible, i18n.In("en", "chat_running")) {
		t.Fatalf("group repeated the running count: %q", visible)
	}
	for _, want := range []string{
		i18n.In("en", "subagent_count", "completed", 1, "total", 4),
		fmt.Sprintf("%s 1", i18n.In("en", "turn_failed")),
		fmt.Sprintf("%s 1", i18n.In("en", "turn_queued")),
	} {
		if !strings.Contains(visible, want) {
			t.Errorf("group summary omitted %q: %q", want, visible)
		}
	}
}

func TestChildGroupSummaryTruncatesAndKeepsFullStateInTooltip(t *testing.T) {
	s := New()
	kids := []Child{
		{ID: "run", Title: "Review files", Status: ChildRunning},
		{ID: "queue", Title: "Inspect tests", Status: ChildQueued},
		{ID: "failed", Title: "Check docs", Status: ChildFailed},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() { s.children(c, kids, &childRowActions{}) })
	}, 260, 160)
	tt.SetLocale("en")
	tt.Frame()
	full := strings.Join([]string{
		i18n.In("en", "subagent_count", "completed", 0, "total", 3),
		fmt.Sprintf("%s 1", i18n.In("en", "turn_failed")),
		fmt.Sprintf("%s 1", i18n.In("en", "turn_queued")),
	}, ", ")
	count, ok := tt.Find(full)
	if !ok || count.W <= 0 || count.X+count.W > 260 {
		t.Fatalf("group label is not constrained within the narrow window: %v; text=%q", count, tt.Texts())
	}
	beforeHover := strings.Count(strings.Join(tt.Texts(), " "), full)
	tt.MoveTo(ui.Point{X: count.X + count.W/2, Y: count.Y + count.H/2})
	tt.Advance(time.Second)
	afterHover := strings.Count(strings.Join(tt.Texts(), " "), full)
	if afterHover <= beforeHover {
		t.Fatalf("hover did not expose the full group state: before=%q after=%q", full, tt.Texts())
	}
}
