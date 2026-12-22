package sidebar

import (
	"fmt"
	"slices"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestNavigationRefreshRetainsSectionRows(t *testing.T) {
	// Compare with the same shell without contributions: the workspace header
	// and footer have independent refresh boundaries. Fresh slices, drag values
	// and closures must not add remakes for either group or its rows.
	measure := func(contribute bool) [3]int {
		t.Helper()
		s := New(&viewmodel.Data{}, "")
		version, opened := 0, -1
		s.Sections = func(*ui.Context) []Section {
			if !contribute {
				return []Section{}
			}
			v := version
			var rows []SectionRow
			for i := range 12 {
				name := fmt.Sprintf("Contact %d", i)
				rows = append(rows, SectionRow{Key: name, Title: name, Selected: i == 0,
					LeadingKey: name, Leading: func(*ui.Context) { ui.Text("A") },
					TrailingKey: "pinned", Trailing: func(*ui.Context) { ui.Text("P") },
					Drag: &panes.Drag{Target: panes.Target{Kind: panes.Session, ID: name}},
					Open: func() { opened = v }})
			}
			return []Section{
				{Key: "shortcuts", Top: true,
					HeaderActionsKey: "inbox", HeaderActions: func(*ui.Context, st.Color) { ui.Text("I") },
					Rows: []SectionRow{{Key: "home", Title: "Home", LeadingKey: "home", Leading: func(*ui.Context) { ui.Text("H") }}}},
				{Key: "contacts", Title: "Contacts", Rows: rows,
					HeaderActionsKey: "sort", HeaderActions: func(*ui.Context, st.Color) { ui.Text("S") }},
			}
		}
		tt := selectionTester(s)
		defer tt.Close()
		tt.Frame()
		var point ui.Point
		if contribute {
			row, ok := tt.AccessByRole(ui.RoleButton, "Contact 0")
			if !ok || !row.Selected || !tt.HasText("Home") {
				t.Fatalf("missing navigation rows: %v", tt.Texts())
			}
			point = row.Bounds.Center()
			tt.Press(point, 0)
		}
		tt.Frame()
		var counts [3]int
		for i := range counts {
			before := len(tt.Remakes())
			version++
			s.Refresh()
			tt.Frame()
			counts[i] = len(tt.Remakes()) - before
		}
		if contribute {
			// Release must reach the original pointer target, but dispatch the
			// callback from the newest snapshot, not the one at press time.
			tt.Release(point)
			tt.Frame()
			if opened != version {
				t.Fatalf("lost press or stale handler: opened=%d, want %d", opened, version)
			}
			assertSelectedRows(t, tt, "Contact 0")
		}
		return counts
	}
	baseline := measure(false)
	if got := measure(true); got != baseline {
		t.Fatalf("three refresh remake deltas with sections = %v, shell alone = %v", got, baseline)
	}
}

func TestSectionLeadingKeyRetainsOnlyMatchingSnapshots(t *testing.T) {
	s := New(&viewmodel.Data{}, "")
	avatar := ui.NewSignal("idle")
	draws := 0
	s.Sections = func(*ui.Context) []Section {
		key := avatar.Get()
		return []Section{{Key: "bots", Title: "Bots", Rows: []SectionRow{{
			Key: "bot", Title: "Assistant", LeadingKey: key,
			Leading: func(c *ui.Context) {
				draws++
				ui.Text(fmt.Sprintf("%s:%t", key, theme.Of(c).Dark))
			},
		}}}}
	}
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.System)
		Navigation(c, s)
	}, 360, 800, 1, "en", uitest.Quiet)
	defer tt.Close()
	tt.SetDark(false)
	tt.Frame()
	before := draws
	s.Refresh()
	tt.Frame()
	if draws != before || !tt.HasText("idle:false") {
		t.Fatalf("unchanged avatar rebuilt or disappeared: draws=%d -> %d, texts=%v", before, draws, tt.Texts())
	}
	avatar.Set("running")
	tt.Frame()
	if !tt.HasText("running:false") || tt.HasText("idle:false") {
		t.Fatalf("changed avatar key did not update: %v", tt.Texts())
	}
	tt.SetDark(true)
	tt.Frame()
	if !tt.HasText("running:true") || tt.HasText("running:false") {
		t.Fatalf("retained avatar ignored the theme: %v", tt.Texts())
	}
	uitest.CheckSignals(t, tt)
}

func TestSectionRefreshUpdatesSlotsSelectionAndActions(t *testing.T) {
	s := New(&viewmodel.Data{}, "")
	version, added, opened := 0, -1, -1
	s.Sections = func(*ui.Context) []Section {
		v := version
		return []Section{{Key: "people", Title: "People", AddLabel: "Add person", Add: func() { added = v }, Rows: []SectionRow{
			{Key: "one", Title: "Someone", Selected: v > 0, Description: fmt.Sprintf("Status %d", v),
				Open:     func() { opened = v },
				Leading:  func(*ui.Context) { ui.Text(fmt.Sprintf("Icon %d", v)) },
				Trailing: func(*ui.Context) { ui.Text(fmt.Sprintf("Mark %d", v)) },
				Menu:     []SessionMenuEntry{{Label: fmt.Sprintf("Action %d", v), Run: func() {}}}},
			{Key: "two", Title: "Another", Selected: v == 0},
		}}}
	}
	tt := selectionTester(s)
	defer tt.Close()
	assertSelectedRows(t, tt, "Another")
	before, ok := tt.AccessByRole(ui.RoleButton, "Someone")
	if !ok {
		t.Fatal("missing contact")
	}
	tt.Press(before.Bounds.Center(), 0)
	version++
	s.Refresh()
	tt.Frame()
	assertSelectedRows(t, tt, "Someone")
	if row, ok := tt.AccessByRole(ui.RoleButton, "Someone"); !ok || row.Description != "Status 1" || !tt.HasText("Icon 1") || !tt.HasText("Mark 1") {
		t.Fatalf("stale row: %+v, %v", row, tt.Texts())
	}
	tt.Release(before.Bounds.Center())
	tt.Frame()
	if opened != version {
		t.Fatalf("status or selection change replaced the pressed row: opened=%d", opened)
	}
	if err := tt.RightClick("Someone"); err != nil || !slices.Contains(tt.Menu(), "Action 1") {
		t.Fatalf("stale context menu: %v, %v", err, tt.Menu())
	}
	tt.CloseMenu()
	clickSelectionRow(t, tt, "Add person", 0)
	if added != version {
		t.Fatalf("stale add action: %d", added)
	}
}

func TestSectionRefreshPreservesExpansionPagingAndRename(t *testing.T) {
	s := New(&viewmodel.Data{}, "")
	version, renamed := 0, -1
	title := "First child"
	s.Sections = func(*ui.Context) []Section {
		v := version
		return []Section{{Key: "groups", Title: "Groups", Rows: []SectionRow{
			{Key: "parent", Title: "Parent", Collapsible: true, ChildLimit: 1, Children: []SectionRow{
				{Key: "first", Title: title, Running: v > 0, Open: func() {}, OnRename: func(text string) { title, renamed = text, v }},
				{Key: "second", Title: "Second child"},
			}},
		}}}
	}
	tt := selectionTester(s)
	defer tt.Close()
	clickSelectionRow(t, tt, "Parent", 0)
	clickSelectionRow(t, tt, i18n.In("en", "sidebar_sessions_more"), 0)
	row, ok := tt.AccessByRole(ui.RoleButton, title)
	if !ok || !tt.HasText("Second child") {
		t.Fatalf("missing children: %v", tt.Texts())
	}
	point := row.Bounds.Center()
	tt.ClickAt(point)
	tt.ClickCount(point, 2)
	tt.Frame()
	rename := i18n.In("en", "workspace_rename")
	if !tt.Focused(rename) {
		t.Fatalf("double click did not focus rename: %v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Renamed child")
	version++
	s.Refresh()
	tt.Frame()
	if !tt.Focused(rename) || renamed != -1 || !tt.HasText("Second child") {
		t.Fatalf("refresh lost expansion, paging or input: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if renamed != version || title != "Renamed child" || !tt.HasText(title) {
		t.Fatalf("rename committed to version %d, title %q, rows %v", renamed, title, tt.Texts())
	}
}

func TestSectionActionAndStatusSnapshots(t *testing.T) {
	s := New(&viewmodel.Data{}, "")
	live := ui.NewSignal("A")
	version, status := 0, "idle"
	var draws [4]int
	s.Sections = func(*ui.Context) []Section {
		v, state := version, status
		return []Section{
			{Key: "top", Top: true, HeaderActionsKey: "constant", HeaderActions: func(*ui.Context, st.Color) {
				draws[0]++
				ui.Text("top-" + live.Get())
			}},
			{Key: "custom", Top: true, HeaderActions: func(*ui.Context, st.Color) { ui.Text(fmt.Sprintf("custom-%d", v)) }},
			{Key: "empty", Title: "Empty", EmptyKey: state, Empty: func(*ui.Context) {
				draws[3]++
				ui.Text("empty-" + state + "-" + live.Get())
			}},
			{Key: "contacts", Title: "Contacts", HeaderActionsKey: state, HeaderActions: func(*ui.Context, st.Color) {
				draws[1]++
				ui.Text("action-" + state)
			}, Rows: []SectionRow{{Key: "person", Title: "Person", TrailingKey: state, Trailing: func(*ui.Context) {
				draws[2]++
				ui.Text(state + "-" + live.Get())
			}}}},
		}
	}
	tt := selectionTester(s)
	defer tt.Close()
	before := draws
	version++
	s.Refresh()
	tt.Frame()
	if draws != before || !tt.HasText("custom-1") {
		t.Fatalf("snapshot rebuilt keyed controls or missed custom update: %v -> %v, %v", before, draws, tt.Texts())
	}
	status = "busy"
	s.Refresh()
	tt.Frame()
	if draws[0] != before[0] || !tt.HasText("action-busy") || !tt.HasText("busy-A") || !tt.HasText("empty-busy-A") {
		t.Fatalf("changed status did not stay local: %v -> %v, %v", before, draws, tt.Texts())
	}
	live.Set("B")
	tt.Frame()
	if !tt.HasText("top-B") || !tt.HasText("busy-B") || !tt.HasText("empty-busy-B") {
		t.Fatalf("retained controls lost their own dependency: %v", tt.Texts())
	}
	uitest.CheckSignals(t, tt)
}
