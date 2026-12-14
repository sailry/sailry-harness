package conversation

import (
	"fmt"
	"strings"
	"testing"
	"time"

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
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		s.children(c, []Child{child}, actions)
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

func TestSingleChildLongTitleKeepsStatusOnscreen(t *testing.T) {
	s := New()
	child := Child{ID: "child-long", Title: "Investigate the complete repository tree and report all findings", Status: ChildRunning}
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		s.children(c, []Child{child}, &childRowActions{})
	}, 240, 160)
	tt.SetLocale("en")
	tt.Frame()
	row, ok := tt.AccessByRole(ui.RoleButton, child.Title+", "+i18n.In("en", "chat_running"))
	status, hasStatus := tt.Find(i18n.In("en", "chat_running"))
	if !ok || !hasStatus || row.Bounds.W <= 0 || row.Bounds.X+row.Bounds.W > 240 || status.X+status.W > 240 || status.Y < row.Bounds.Y || status.Y+status.H > row.Bounds.Y+row.Bounds.H {
		t.Fatalf("long title displaced the single-line status offscreen: row=%v status=%v text=%q", row.Bounds, status, tt.Texts())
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
			tt := ui.NewTester(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				s.children(c, []Child{child}, &childRowActions{})
			}, 260, 160)
			tt.SetLocale("en")
			tt.Frame()
			state := i18n.In("en", tc.key)
			if !tt.HasText(state) {
				t.Fatalf("child row hid %q: %q", state, tt.Texts())
			}
			button, ok := tt.AccessByRole(ui.RoleButton, child.Title+", "+state)
			if !ok {
				t.Fatalf("accessible child row omitted status %q: %q", state, tt.Texts())
			}
			if tc.status == ChildFailed {
				tt.Move(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
				tt.Advance(time.Second)
				if !tt.HasText(child.Error) {
					t.Fatalf("hovering failed child did not show its tooltip detail: %q", tt.Texts())
				}
			}
		})
	}
}

func TestChildGroupSummaryShowsQueuedAndRunningCounts(t *testing.T) {
	s := New()
	kids := []Child{
		{ID: "run", Title: "Review files", Status: ChildRunning},
		{ID: "queue", Title: "Inspect tests", Status: ChildQueued},
		{ID: "failed", Title: "Check docs", Status: ChildFailed},
		{ID: "done", Title: "Check docs", Status: ChildCompleted},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		s.children(c, kids, &childRowActions{})
	}, 720, 240)
	tt.SetLocale("en")
	tt.Frame()
	visible := strings.Join(tt.Texts(), " ")
	for _, want := range []string{
		i18n.In("en", "subagent_count", "completed", 1, "total", 4),
		fmt.Sprintf("%s 1", i18n.In("en", "turn_failed")),
		fmt.Sprintf("%s 1", i18n.In("en", "chat_running")),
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
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		s.children(c, kids, &childRowActions{})
	}, 260, 160)
	tt.SetLocale("en")
	tt.Frame()
	full := strings.Join([]string{
		i18n.In("en", "subagent_count", "completed", 0, "total", 3),
		fmt.Sprintf("%s 1", i18n.In("en", "turn_failed")),
		fmt.Sprintf("%s 1", i18n.In("en", "chat_running")),
		fmt.Sprintf("%s 1", i18n.In("en", "turn_queued")),
	}, ", ")
	count, ok := tt.Find(full)
	if !ok || count.W <= 0 || count.X+count.W > 260 {
		t.Fatalf("group label is not constrained within the narrow window: %v; text=%q", count, tt.Texts())
	}
	beforeHover := strings.Count(strings.Join(tt.Texts(), " "), full)
	tt.Move(count.X+count.W/2, count.Y+count.H/2)
	tt.Advance(time.Second)
	afterHover := strings.Count(strings.Join(tt.Texts(), " "), full)
	if afterHover <= beforeHover {
		t.Fatalf("hover did not expose the full group state: before=%q after=%q", full, tt.Texts())
	}
}
