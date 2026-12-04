package sidebar

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// TestNativeSectionsAndNewSessionMenu checks a native page's additions: its
// group sits after Pinned and before the projects with rows that open, and
// New session gains a menu only while entries exist.
func TestNativeSectionsAndNewSessionMenu(t *testing.T) {
	pin := &viewmodel.Conversation{ID: "pin", Title: "Pinned session", Pinned: true}
	s := New(&viewmodel.Data{Projects: []*viewmodel.Project{
		{ID: "p", Name: "Project", Conversations: []*viewmodel.Conversation{pin}},
	}}, "")
	s.Data.Workspace = &viewmodel.Workspace{Hosts: []viewmodel.Host{{ID: "node", Name: "Example host"}}}
	tt := selectionTester(s)
	more := i18n.In("en", "project_add")
	countNamed := func(name string) int {
		n := 0
		for _, info := range tt.AccessAll() {
			if info.Name == name {
				n++
			}
		}
		return n
	}
	if countNamed(more) != 2 {
		// One header Add project button and one Projects section + button.
		t.Fatalf("without entries Add project buttons = %d, want 2", countNamed(more))
	}

	var opened, added, ran string
	s.Sections = func(*ui.Context) []Section {
		return []Section{{Key: "top", Top: true, Title: "Suppressed title", Rows: []SectionRow{{Key: "summary", Title: "Summary"}}}, {Key: "bots", Title: "Bots", AddLabel: "New Bot", Add: func() { added = "bot" }, Rows: []SectionRow{
			{Key: "default", Title: "Assistant", Open: func() { opened = "default" }},
			{Key: "frontend", Title: "Frontend lead", Open: func() { opened = "frontend" }},
		}}}
	}
	s.NewSessionEntries = func(*ui.Context) []NewSessionEntry {
		return []NewSessionEntry{{Key: "task", Icon: icons.Plus, Label: "New task", Run: func() { ran = "task" }}}
	}
	tt.Frame()

	var order []string
	for _, info := range tt.AccessAll() {
		switch info.Name {
		case "Suppressed title", "Summary", "Example host", i18n.In("en", "sidebar_pinned"), "Bots", i18n.In("en", "projects"), i18n.In("en", "sessions_unassigned"):
			if !slices.Contains(order, info.Name) {
				order = append(order, info.Name)
			}
		}
	}
	if slices.Contains(order, "Example host") {
		host := slices.Index(order, "Example host")
		if host <= slices.Index(order, "Summary") || host >= slices.Index(order, i18n.In("en", "sidebar_pinned")) {
			t.Fatalf("top rows should precede Hosts, followed by pinned sessions: %v", order)
		}
		order = slices.DeleteFunc(order, func(label string) bool { return label == "Example host" })
	}
	if want := []string{"Summary", i18n.In("en", "sidebar_pinned"), "Bots", i18n.In("en", "projects")}; !slices.Equal(order, want) {
		t.Fatalf("groups are %q, want %q", order, want)
	}
	if err := tt.Click("Frontend lead"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("New Bot"); err != nil {
		t.Fatal(err)
	}
	if opened != "frontend" || added != "bot" {
		t.Fatalf("row opened %q, add ran %q", opened, added)
	}

	if countNamed(more) != 2 || countNamed(i18n.In("en", "more")) != 1 {
		t.Fatalf("with entries Add project is not split: %d, %d", countNamed(more), countNamed(i18n.In("en", "more")))
	}
	if err := tt.Click(i18n.In("en", "more")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("New task"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	if ran != "task" {
		t.Fatalf("the entry ran %q", ran)
	}
}

func TestNativeSectionEmptyContentFollowsItsRows(t *testing.T) {
	s := New(&viewmodel.Data{}, "")
	var rows []SectionRow
	s.Sections = func(*ui.Context) []Section {
		return []Section{{Key: "catalog", Title: "Catalog", Rows: rows, Empty: func(c *ui.Context) { ui.Text(c, "Add an entry") }}}
	}
	tt := selectionTester(s)
	tt.Frame()
	if !tt.HasText("Add an entry") {
		t.Fatal("empty section missing its content")
	}
	rows = []SectionRow{{Key: "one", Title: "Entry one"}}
	tt.Frame()
	if tt.HasText("Add an entry") || !tt.HasText("Entry one") {
		t.Fatal("populated section retained its empty state")
	}
}

func TestNativeSectionHeaderMenu(t *testing.T) {
	s := New(&viewmodel.Data{}, "")
	called := false
	s.Sections = func(*ui.Context) []Section {
		return []Section{{Key: "things", Title: "Things", AddLabel: "Add item", AddMenu: []SessionMenuEntry{
			{Label: "Blank", Run: func() {}}, {Label: "From template", Run: func() { called = true }},
		}}}
	}
	tt := selectionTester(s)
	if err := tt.Click("Add item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("From template"); err != nil || !called {
		t.Fatalf("header menu selection = %v, %v", called, err)
	}
}
