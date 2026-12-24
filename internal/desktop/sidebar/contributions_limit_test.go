package sidebar

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestNativeSectionLimitTogglesShowMoreAndLess(t *testing.T) {
	s := New(&viewmodel.Data{}, "")
	var rows []SectionRow
	for i := 1; i <= 7; i++ {
		rows = append(rows, SectionRow{Key: fmt.Sprintf("bot-%d", i), Title: fmt.Sprintf("Bot %d", i)})
	}
	s.Sections = func(*ui.Context) []Section {
		return []Section{{Key: "bots", Title: "Bots", Limit: 5, Rows: rows}}
	}
	tt := selectionTester(s)
	tt.Frame()

	moreLabel := i18n.In("en", "sidebar_sessions_more")
	lessLabel := i18n.In("en", "sidebar_sessions_less")
	if _, ok := tt.Find("Bot 5"); !ok {
		t.Fatalf("expected Bot 5 visible initially: %q", tt.Texts())
	}
	if _, ok := tt.Find("Bot 6"); ok {
		t.Fatalf("expected Bot 6 hidden behind Show more: %q", tt.Texts())
	}
	if _, ok := tt.Find(moreLabel); !ok {
		t.Fatalf("expected Show more toggle: %q", tt.Texts())
	}

	if err := tt.Click(moreLabel); err != nil {
		t.Fatalf("click Show more: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("Bot 7"); !ok {
		t.Fatalf("expected Bot 7 visible after Show more: %q", tt.Texts())
	}
	if _, ok := tt.Find(lessLabel); !ok {
		t.Fatalf("expected Show less toggle after expanding: %q", tt.Texts())
	}

	if err := tt.Click(lessLabel); err != nil {
		t.Fatalf("click Show less: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("Bot 6"); ok {
		t.Fatalf("expected Bot 6 hidden after Show less: %q", tt.Texts())
	}
}

func TestWorkspaceGroupsScrollIndependently(t *testing.T) {
	data := &viewmodel.Data{Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{{ID: "local", Name: "Device"}}}}
	var rows []SectionRow
	for i := range 20 {
		id := fmt.Sprint(i)
		rows = append(rows, SectionRow{Key: id, Title: "Bot " + id, Collapsible: true})
		data.Projects = append(data.Projects, &viewmodel.Project{ID: id, Name: "Project " + id})
	}
	s := New(data, "")
	s.Sections = func(*ui.Context) []Section {
		return []Section{{Key: "bots", Title: "Bots", Rows: rows}}
	}
	tt := selectionTester(s)
	bounds := func(label string) ui.Rect {
		t.Helper()
		node, ok := tt.AccessNamed(label)
		if !ok || node.Offscreen || node.Bounds.H <= 0 {
			t.Fatalf("missing visible %q: %v", label, node.Bounds)
		}
		return node.Bounds
	}
	scroll := func(row ui.Rect) {
		tt.Wheel(row.Center(), 0, 40, false, 0)
		tt.Frame()
	}
	bots, projects, footer := bounds("Bots"), bounds(i18n.In("en", "projects")), bounds("Device")
	bot, project := bounds("Bot 3"), bounds("Project 16")
	scroll(bot)
	moved := bounds("Bot 3")
	if moved.Y >= bot.Y || bounds("Project 16") != project {
		t.Fatal("scrolling Bots must only move its rows")
	}
	scroll(project)
	if bounds("Project 16").Y >= project.Y || bounds("Bot 3") != moved {
		t.Fatal("scrolling projects must only move its rows")
	}
	if bounds("Bots") != bots || bounds(i18n.In("en", "projects")) != projects || bounds("Device") != footer {
		t.Fatal("scrolling moved the group headers or host footer")
	}
	rows = rows[:1]
	s.Refresh()
	tt.Frame()
	short := bounds(i18n.In("en", "projects"))
	if short.Y >= projects.Y || short.Y < bounds("Bot 0").Y+bounds("Bot 0").H {
		t.Fatalf("short group did not release space: %v to %v", projects, short)
	}
	rows = rows[:20]
	data.Projects[0].Conversations = []*viewmodel.Conversation{{ID: "pin", Title: "Pinned session", Pinned: true}}
	s.Refresh()
	tt.Frame()
	pinned := bounds(i18n.In("en", "sidebar_pinned"))
	if pin := bounds("Pinned session"); pin.H < rowHeight || pinned.Y < bots.Y+bots.H || pin.Y < pinned.Y+pinned.H || pin.Y+pin.H > bounds(i18n.In("en", "projects")).Y {
		t.Fatalf("long Bot list crowded out pinned session: %v", pin)
	}
}
