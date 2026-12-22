package conversation

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type childMetadataFeed struct {
	publishedFeed
	opened string
}

func (a *childMetadataFeed) OpenChild(id string) { a.opened = id }

func TestPublishedChildCatalogChangesStayLocal(t *testing.T) {
	for _, status := range []RunStatus{Running, Completed} {
		t.Run(StatusKey(status), func(t *testing.T) {
			s, session, a := New(), &Session{}, &childMetadataFeed{}
			a.generation, a.revision = 1, 1
			s.setWork("chat", "work-main", true)
			s.setOpen("chat", "children-one", true)
			blocks := []Block{
				{Kind: ChildrenBlock, Children: []Child{{ID: "same-session", Turn: "one", Title: "First", Model: "Initial", Status: ChildCompleted}}},
				{Kind: ChildrenBlock, Children: []Child{{ID: "other", Turn: "two", Title: "Second", Model: "Another", Status: ChildCompleted}}},
				{Text: "Prior"},
				{Kind: ChildrenBlock, Children: []Child{{ID: "same-session", Turn: "three", Title: "Third", Model: "Original", Status: ChildCompleted}}},
				{Text: "Answer"},
			}
			turns := []Turn{{ID: "main", User: "Go", Reply: Reply{Status: status, Blocks: blocks}}}
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 960, 1010, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			done := i18n.In("en", "turn_completed")
			find := func(title, model, effort string) ui.Point {
				t.Helper()
				b, ok := tt.AccessByRole(ui.RoleButton, title+", "+model+", "+done)
				if !ok || !strings.Contains(b.Description, strings.TrimSpace(model+" "+effort)) {
					t.Fatalf("unexpected child %s: %+v %q", title, b, tt.Texts())
				}
				return b.Bounds.Center()
			}
			find("First", "Initial", "")
			find("Third", "Original", "")
			point := find("Second", "Another", "")
			tt.Press(point, 0)
			tt.Frame()
			update := func() { s.UpdateSession("chat", turns, session, a) }
			first, third := &blocks[0].Children[0], &blocks[3].Children[0]
			first.Model, first.Effort, first.Avatar = "Revised", "high", "cat"
			third.Model, third.Effort = "Current", "medium"
			checkRowRefresh(t, tt, false, update)
			find("First", "Revised", "high")
			find("Third", "Current", "medium")
			tt.Release(point)
			tt.Frame()
			if a.opened != "other" {
				t.Fatal("another child's update cancelled the press")
			}
			first.Effort = "low"
			checkRowRefresh(t, tt, false, update)
			find("First", "Revised", "low")
			for i := range 3 {
				if i == 1 {
					a.generation++
				}
				before := len(tt.Remakes())
				checkRowRefresh(t, tt, false, update)
				for _, rec := range tt.Remakes()[before:] {
					if rec.Remade() && strings.Contains(rec.At, "/conversation/") {
						t.Fatalf("unchanged child delivery rebuilt UI: %+v", rec)
					}
				}
			}
		})
	}
}
