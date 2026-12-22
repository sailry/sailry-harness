package sidebar

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestProjectActivityKeepsSessionButtons(t *testing.T) {
	for _, change := range []string{"status", "badge", "preview"} {
		t.Run(change, func(t *testing.T) {
			pr := &viewmodel.Project{ID: "p", Name: "Project"}
			for i := range 22 {
				id := fmt.Sprintf("Session %02d", i)
				pr.Conversations = append(pr.Conversations, &viewmodel.Conversation{ID: id, Title: id})
			}
			cv := pr.Conversations[0]
			cv.Turns = []conversation.Turn{{ID: "turn", Reply: conversation.Reply{Blocks: []conversation.Block{{Text: "Initial"}}}}}
			s := New(&viewmodel.Data{Projects: []*viewmodel.Project{pr}}, pr.Conversations[1].ID)
			*s.Sort = int(SortName)
			s.more["/p"] = true
			s.TwoLine = change == "preview"
			badge := ""
			s.ProjectRowBadge = func(*ui.Context, *viewmodel.Project) string { return badge }
			tt := selectionTester(s)
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			title := pr.Conversations[1].Title
			if change == "preview" {
				title = cv.Title
			}
			target, ok := tt.AccessByRole(ui.RoleButton, title)
			if !ok {
				t.Fatalf("missing target %q: %v", title, tt.Texts())
			}
			at := target.Bounds.Center()
			tt.Press(at, 0)
			tt.Frame()
			start := len(tt.Remakes())
			for i := 1; i <= 4; i++ {
				switch change {
				case "status":
					cv.Status = viewmodel.Running
					if i%2 == 0 {
						cv.Status = viewmodel.Waiting
					}
				case "badge":
					badge = fmt.Sprintf("Count %d", i)
				case "preview":
					cv.Turns[0].Reply.Blocks[0].Text = fmt.Sprintf("Streaming %d", i)
				}
				s.Refresh()
				tt.Frame()
			}
			for _, r := range tt.Remakes()[start:] {
				if r.Remade() && r.Made > 16 {
					t.Errorf("activity remounted project children: %+v", r)
					break
				}
			}
			tt.Release(at)
			tt.Frame()
			if !s.TakeShown() || s.Current() == nil || s.Current().Title != title {
				t.Fatal("activity discarded a session press")
			}
			project, ok := tt.AccessNamed(pr.Name)
			if !ok {
				t.Fatalf("missing project: %v", tt.Texts())
			}
			if change == "status" && project.Description != i18n.In("en", "activity_waiting") || change == "badge" && project.Description != badge {
				t.Fatalf("stale description %q", project.Description)
			}
			if change == "preview" && !tt.HasText("Streaming 4") {
				t.Fatalf("stale preview %q", tt.Texts())
			}
		})
	}
}

func TestActivityPreservesNestedButtonPress(t *testing.T) {
	for _, kind := range []string{"terminal", "section", "session"} {
		t.Run(kind, func(t *testing.T) {
			cv := &viewmodel.Conversation{ID: "other", Title: "Other", Status: viewmodel.Waiting}
			target := &viewmodel.Conversation{ID: "target", Title: "Session"}
			pr := &viewmodel.Project{ID: "p", Name: "Project", Conversations: []*viewmodel.Conversation{cv, target}}
			s := New(&viewmodel.Data{Projects: []*viewmodel.Project{pr}}, cv.ID)
			*s.Sort = int(SortName)
			version, opened := 0, -1
			s.Actions = &Actions{Terminals: func(*viewmodel.Project) []Terminal {
				return []Terminal{{ID: "term", Title: "Terminal row", Updated: time.Unix(int64(version), 0), Status: target.Status}}
			}, OpenTerminal: func(string) { opened = version }}
			s.Sections = func(*ui.Context) []Section {
				v := version
				return []Section{{Key: "bots", Title: "Bots", Rows: []SectionRow{{Key: "parent", Title: "Parent", DefaultOpen: true, Collapsible: true, Children: []SectionRow{{Key: "nested", Title: "Child row", Running: target.Status == viewmodel.Running, Open: func() { opened = v }}}}}}}
			}
			tt := selectionTester(s)
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			name := map[string]string{"terminal": "Terminal row", "section": "Child row", "session": "Session"}[kind]
			item, ok := tt.AccessByRole(ui.RoleButton, name)
			if !ok {
				t.Fatalf("missing %q: %v", name, tt.Texts())
			}
			pt := item.Bounds.Center()
			tt.Press(pt, 0)
			version++
			target.Status = viewmodel.Running
			s.Refresh()
			tt.Frame()
			tt.Release(pt)
			tt.Frame()
			if kind == "session" && s.Current() != target || kind != "session" && opened != version {
				t.Fatal("lost activation or stale callback")
			}
		})
	}
}

func TestSessionAgeAdvancesWithoutExternalDeliveries(t *testing.T) {
	s := New(&viewmodel.Data{}, "")
	s.Actions = &Actions{}
	cv := &viewmodel.Conversation{ID: "a", Title: "Session"}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		cv.Updated = c.Now().Add(-58 * time.Second)
		s.conversation(c, func() *viewmodel.Conversation { return cv }, nil, rowTree)
	}, 320, 100, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	start := len(tt.Remakes())
	for _, label := range []string{"59s", "1m"} {
		tt.Advance(time.Second)
		if !tt.HasText(label) {
			t.Fatalf("missing age %q: %v", label, tt.Texts())
		}
	}
	tt.Advance(time.Minute)
	if !tt.HasText("2m") {
		t.Fatalf("age did not advance: %v", tt.Texts())
	}
	for _, r := range tt.Remakes()[start:] {
		if r.Remade() {
			t.Fatalf("clock remounted controls: %+v", r)
		}
	}
}
