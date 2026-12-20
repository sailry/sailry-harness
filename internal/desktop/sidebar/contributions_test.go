package sidebar

import (
	"slices"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestParentStatusAlignsWithAndWithoutSessions(t *testing.T) {
	s := New(&viewmodel.Data{}, "")
	var marks [2]ui.Element
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.Column().Style(st.Width(st.Fill), st.Height(st.Fill)).Children(func() {
			for i, key := range []string{"empty", "expandable"} {
				row := SectionRow{Key: key, Title: key, Collapsible: true, Trailing: func(c *ui.Context) {
					marks[i] = ui.Box().Key("status").Style(st.Size(6))
				}}
				if i == 1 {
					row.Children = []SectionRow{{Key: "child", Title: "Session"}}
				}
				s.sectionRow(c, "contacts", row, false, func() SectionRow { return row })
			}
		})
	}, 240, 160)
	tt.Frame()
	tt.Frame()
	dots := [2]ui.Rect{marks[0].Bounds(), marks[1].Bounds()}
	if dots[0].W == 0 || dots[0].X != dots[1].X {
		t.Fatalf("status columns do not align: %+v", dots)
	}
}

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
	more := i18n.In("en", "conversation")
	countNamed := func(name string) int {
		n := 0
		for _, info := range tt.AccessAll() {
			if info.Name == name {
				n++
			}
		}
		return n
	}
	if countNamed(more) != 1 {
		t.Fatalf("without entries New session is not a single button: %d", countNamed(more))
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
	s.Refresh()
	tt.Frame()

	var lastY float32
	for _, name := range []string{"Summary", "Assistant", "Frontend lead"} {
		info, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || info.Bounds.H != kit.SidebarParentHeight {
			t.Fatalf("sidebar row %q: found=%t bounds=%+v", name, ok, info.Bounds)
		}
		if name == "Frontend lead" && info.Bounds.Y-lastY != kit.SidebarParentHeight+kit.SidebarRowGap {
			t.Fatalf("unexpected Bot row spacing: %v", info.Bounds.Y-lastY)
		}
		lastY = info.Bounds.Y
	}

	var order []string
	for _, info := range tt.AccessAll() {
		switch info.Name {
		case "Suppressed title", "Summary", "Example host", i18n.In("en", "sidebar_pinned"), "Bots", i18n.In("en", "projects"), i18n.In("en", "sessions_unassigned"):
			if !slices.Contains(order, info.Name) {
				order = append(order, info.Name)
			}
		}
	}
	if want := []string{"Summary", i18n.In("en", "sidebar_pinned"), "Bots", i18n.In("en", "projects"), "Example host"}; !slices.Equal(order, want) {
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

	if countNamed(more) != 1 || countNamed(i18n.In("en", "more")) != 1 {
		t.Fatalf("with entries New session is not split: %d, %d", countNamed(more), countNamed(i18n.In("en", "more")))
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
		return []Section{{Key: "catalog", Title: "Catalog", Rows: rows, Empty: func(c *ui.Context) { ui.Text("Add an entry") }}}
	}
	tt := selectionTester(s)
	tt.Frame()
	if !tt.HasText("Add an entry") {
		t.Fatal("empty section missing its content")
	}
	rows = []SectionRow{{Key: "one", Title: "Entry one"}}
	s.Refresh()
	tt.Frame()
	if tt.HasText("Add an entry") || !tt.HasText("Entry one") {
		t.Fatal("populated section retained its empty state")
	}
}

func TestNativeSectionHeaderMenu(t *testing.T) {
	s := New(&viewmodel.Data{}, "")
	version, called := 1, 0
	s.Sections = func(*ui.Context) []Section {
		v := version
		return []Section{{Key: "things", Title: "Things", AddLabel: "Add item", AddMenu: []SessionMenuEntry{
			{Label: "Blank", Run: func() {}}, {Label: "From template", Run: func() { called = v }},
		}}}
	}
	tt := selectionTester(s)
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	if err := tt.Click("Add item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	version++
	s.Refresh()
	tt.Frame()
	if err := tt.Click("From template"); err != nil || called != version {
		t.Fatalf("header menu selection = %v, %v", called, err)
	}
}

func TestContactAndProjectSessionTreeLayout(t *testing.T) {
	s := New(&viewmodel.Data{Projects: []*viewmodel.Project{
		{ID: "project", Name: "Project A", Conversations: []*viewmodel.Conversation{
			{ID: "review", Title: "Review changes"},
		}},
	}}, "review")
	s.Sections = func(*ui.Context) []Section {
		return []Section{{Key: "bots", Title: "Bots", Rows: []SectionRow{
			{Key: "bot", Title: "Assistant", Collapsible: true, DefaultOpen: true,
				Children: []SectionRow{{Key: "draft", Title: "Draft release notes", Selected: true}, {Key: "review-bot", Title: "Review release notes"}}},
		}}}
	}
	tt := selectionTester(s)
	bounds := func(name string) ui.Rect {
		t.Helper()
		item, ok := tt.AccessNamed(name)
		if !ok {
			t.Fatalf("missing %q in %v", name, tt.Texts())
		}
		return item.Bounds
	}
	if first, next := bounds("Draft release notes"), bounds("Review release notes"); next.Y < first.Y+first.H+1 {
		t.Errorf("adjacent session backgrounds touch: %+v and %+v", first, next)
	}
	for _, pair := range [][2]string{{"Assistant", "Draft release notes"}, {"Project A", "Review changes"}} {
		parent, child := bounds(pair[0]), bounds(pair[1])
		if parent.H != 37 || child.H != 32 || child.X-parent.X != 23 || child.X+child.W != parent.X+parent.W {
			t.Errorf("%q tree bounds = parent %+v, child %+v", pair[0], parent, child)
		}
		if child.Y < parent.Y+parent.H+1 {
			t.Errorf("%q has no gap between parent %+v and child %+v", pair[0], parent, child)
		}
		if err := tt.Click(pair[0]); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if _, ok := tt.AccessNamed(pair[1]); ok || bounds(pair[0]) != parent {
			t.Errorf("%q moved when folded: %v -> %v", pair[0], parent, bounds(pair[0]))
		}
		if err := tt.Click(pair[0]); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if bounds(pair[0]) != parent || bounds(pair[1]) != child {
			t.Errorf("%q changed geometry after reopening: %v, %v", pair[0], bounds(pair[0]), bounds(pair[1]))
		}
	}
}

func TestSingleHostRemainsBelowSessionList(t *testing.T) {
	s := New(&viewmodel.Data{Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{
		{ID: "device", Name: "My device"},
	}}}, "")
	var opened string
	s.Sample.OpenHost = func(id string) { opened = id }
	tt := selectionTester(s)
	tt.Resize(220, 250)
	tt.Frame()
	footer, ok := tt.AccessByRole(ui.RoleButton, "My device")
	if !ok || footer.Description != "" || footer.Bounds.Y+footer.Bounds.H > 250 {
		t.Fatalf("expected a visible footer with unknown connection status: %+v", footer)
	}
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		s.Data.Projects = append(s.Data.Projects, &viewmodel.Project{ID: id, Name: id})
	}
	s.Refresh()
	tt.Frame()
	after, ok := tt.AccessByRole(ui.RoleButton, "My device")
	if !ok || after.Bounds != footer.Bounds {
		t.Fatalf("overflow moved the host footer from %+v to %+v", footer.Bounds, after.Bounds)
	}
	if err := tt.Click("My device"); err != nil || opened != "device" {
		t.Fatalf("single-host action opened %q, error %v", opened, err)
	}
}
