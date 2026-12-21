package shell

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// visibleSidebarRow scrolls a row into the sidebar's viewport before pointer
// input: the access tree also contains the layout bounds of offscreen rows.
func visibleSidebarRow(t *testing.T, tt *ui.Tester, label string) ui.AccessInfo {
	t.Helper()
	var viewport ui.Rect
	// Each group has its own viewport. The access tree visits the scroll
	// container before the rows it owns.
	find := func() (ui.AccessInfo, bool) {
		for _, info := range tt.AccessAll() {
			if b := info.Bounds; info.Role == ui.RoleScroll && b.X >= RailWidth && b.X < RailWidth+NavWidth && b.W > 0 && b.H > 0 {
				viewport = b
			}
			if b := info.Bounds; info.Name == label && (info.Role == ui.RoleButton || info.Role == ui.RoleDisclosure) && b.X >= viewport.X && b.X < viewport.X+viewport.W {
				return info, true
			}
		}
		return ui.AccessInfo{}, false
	}
	visible := func(info ui.AccessInfo) bool {
		b := info.Bounds
		return !info.Offscreen && b.W > 0 && b.H > 0 && b.Y >= viewport.Y && b.Y+b.H <= viewport.Y+viewport.H
	}
	row, ok := find()
	if !ok {
		t.Fatalf("no sidebar row %q: %q", label, tt.Texts())
	}
	if !visible(row) {
		x, y := viewport.X+viewport.W/2, viewport.Y+viewport.H/2
		tt.Scroll(ui.Point{X: x, Y: y}, 0, row.Bounds.Y+row.Bounds.H/2-y)
		tt.Frame()
		row, ok = find()
		if !ok || !visible(row) {
			t.Fatalf("sidebar row %q is outside viewport %v after scrolling: %+v", label, viewport, row)
		}
	}
	return row
}

// clickSidebarRow scrolls the sidebar to the row named label and clicks it:
// the Chats group sits under the projects, often below the fold.
func clickSidebarRow(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	row := visibleSidebarRow(t, tt, label)
	tt.ClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
	tt.Frame()
}

// TestProjectMenu covers the sidebar's right-click menus over the demo: every
// item does what it says on the demo's data, in memory, and none of them
// tells a preview's notice or is left dead.
func TestProjectMenu(t *testing.T) {
	en := func(key string, args ...any) string { return i18n.In("en", key, args...) }
	snapshots := os.Getenv("SAILRY_SNAPSHOTS") != ""
	const interactionScale = 0.125
	demo := func(t *testing.T) (*App, *ui.Tester) {
		t.Helper()
		a := NewWithAssembly(preview.Load(), TestHarnessAssembly())
		a.Settings.Model.DemoMode = true
		options := opaque
		options.Dark = true
		// Menu assertions do not need the running discussions' animation.
		options.Preferences.ReduceMotion = !snapshots
		tt := uitest.New(a.View, 1280, 820, 1, "en", options)
		t.Cleanup(tt.Close)
		// The access tree and pointer coordinates use DIPs at either scale.
		if snapshots {
			tt.SetScale(2)
			settle(tt)
		} else {
			tt.SetScale(interactionScale)
		}
		return a, tt
	}
	const name = "harbor-api"
	// menu right-clicks the sidebar's row named row: the header names the
	// project and the session too.
	menu := func(t *testing.T, tt *ui.Tester, row string) []string {
		t.Helper()
		info := visibleSidebarRow(t, tt, row)
		tt.RightClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
		return tt.Menu()
	}
	choose := func(t *testing.T, tt *ui.Tester, row string, path ...string) {
		t.Helper()
		menu(t, tt, row)
		if err := tt.ChooseMenuItem(path...); err != nil {
			t.Fatalf("%v: %q", err, tt.Menu())
		}
		settle(tt)
		for _, key := range []string{"preview_notice", "preview", "unavailable"} {
			if tt.HasText(en(key)) {
				t.Fatalf("%v says %q", path, en(key))
			}
		}
	}

	// The reference's project menu: Project overview, Edit project | New
	// session, then the project_menu slot (the commands package's New
	// terminal and the worktrees package's entry) | Copy path | Remove
	// project. No AI CLI, no trust, no records.
	t.Run("Items", func(t *testing.T) {
		for _, mode := range []string{"preview", "demo"} {
			var tt *ui.Tester
			var row string
			if mode == "demo" {
				_, tt = demo(t)
				row = name
			} else {
				a, previewTester := newTester(t)
				tt, row = previewTester, a.Data.Projects[0].Name
			}
			menu := menu(t, tt, row)
			want := []string{en("workspace_project"), en("project_edit"), en("workspace_new_session"), en("workspace_new_terminal"),
				en("worktree_manage"), en("workspace_copy_path"), en("project_remove")}
			var top []string
			for _, item := range menu {
				if slices.Contains(want, item) {
					top = append(top, item)
				}
			}
			if !slices.Equal(top, want) {
				t.Fatalf("%s: the project menu is %q", mode, menu)
			}
			for _, gone := range []string{"Launch AI CLI", "CLI", "Manage project trust", "Session records"} {
				if slices.Contains(menu, gone) {
					t.Fatalf("%s: the project menu offers %q: %q", mode, gone, menu)
				}
			}
			tt.Key(0, ui.KeyEscape)
		}
	})

	t.Run("Overview", func(t *testing.T) {
		a, tt := demo(t)
		defer checkShellSignals(t, tt)
		choose(t, tt, name, en("workspace_project"))
		if node, id, shown := a.ProjectOwner(); !shown || id != name || node == "" && a.overviewProject() == nil {
			t.Fatalf("Project overview shows page %q, project %q", a.Page, id)
		}
		// The page's records open their session.
		pr := a.overviewProject()
		title := pr.Conversations[len(pr.Conversations)-1].Title
		for _, info := range tt.AccessAll() {
			if info.Name == title && info.Bounds.X > 300 {
				tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
				break
			}
		}
		settle(tt)
		if a.Page != ConversationPage || a.Sidebar.Selected != pr.Conversations[len(pr.Conversations)-1].ID {
			t.Fatalf("the record did not open: page %q, selected %q", a.Page, a.Sidebar.Selected)
		}
	})

	// The page's records are the list Settings pages use: one filled card,
	// its rows across it at the row metrics and a hairline apart, the empty
	// state inside the card.
	t.Run("Records", func(t *testing.T) {
		a, tt := demo(t)
		defer checkShellSignals(t, tt)
		choose(t, tt, name, en("workspace_project"))
		pr := a.overviewProject()
		archived := pr.Conversations[len(pr.Conversations)-1]
		archived.Archived = true
		a.Notify()
		settle(tt)
		rows := func() []ui.AccessInfo {
			var out []ui.AccessInfo
			for _, cv := range pr.Conversations {
				for _, info := range tt.AccessAll() {
					if info.Name == cv.Title && info.Role == ui.RoleButton && info.Bounds.X > 300 {
						out = append(out, info)
					}
				}
			}
			slices.SortFunc(out, func(x, y ui.AccessInfo) int { return int(x.Bounds.Y - y.Bounds.Y) })
			return out
		}
		// The hairline and fill probes read device pixels at twice the scale.
		if !snapshots {
			tt.SetScale(2)
		}
		list := rows()
		if len(list) != len(pr.Conversations)-1 {
			t.Fatalf("%d record rows for %d active sessions", len(list), len(pr.Conversations)-1)
		}
		for i, row := range list {
			if row.Bounds.H < 56 || row.Bounds.X != list[0].Bounds.X || row.Bounds.W != list[0].Bounds.W {
				t.Fatalf("row %d is %+v, the first %+v", i, row.Bounds, list[0].Bounds)
			}
			// The card's hairlines are drawn over the rows' shared edge and
			// take no room (kit.Card).
			if i > 0 && row.Bounds.Y != list[i-1].Bounds.Y+list[i-1].Bounds.H {
				t.Fatalf("rows %d and %d are not adjacent: %+v %+v", i-1, i, list[i-1].Bounds, row.Bounds)
			}
		}
		img := tt.Image()
		edge := int(list[1].Bounds.Y * 2)
		x := int(list[0].Bounds.X+list[0].Bounds.W/2) * 2
		if img.At(x, edge) == img.At(x, edge+12) && img.At(x, edge-1) == img.At(x, edge+12) {
			t.Fatalf("no hairline between the first two rows")
		}
		// The card is filled: a row's corner is not the page behind it.
		inside := img.At(int(list[0].Bounds.X+4)*2, int(list[0].Bounds.Y+4)*2)
		outside := img.At(int(list[0].Bounds.X-12)*2, int(list[0].Bounds.Y+4)*2)
		if inside == outside {
			t.Fatalf("the records' card has no fill: %v inside and outside", inside)
		}
		if !snapshots {
			tt.SetScale(interactionScale)
		}
		if snapshots {
			fixture := installTestTheme(t)
			for _, mode := range []string{"dark", "light"} {
				for _, backdrop := range []bool{false, true} {
					b := NewWithAssembly(preview.Load(), TestHarnessAssembly())
					b.Settings.Model.DemoMode = true
					b.Mode = map[string]theme.Mode{"dark": theme.Dark, "light": theme.Light}[mode]
					options, file := opaque, "project-page-"+mode
					if backdrop {
						b.Theme = fixture.ID
						options, file = ui.TesterOptions{}, "project-page-backdrop-"+mode
					}
					bt := uitest.New(b.View, 1280, 820, 1, "zh-CN", options)
					t.Cleanup(bt.Close)
					bt.SetDark(mode == "dark")
					bt.SetScale(2)
					bt.Frame()
					settle(bt)
					project := b.Data.Projects[0]
					b.Sidebar.OpenOverview(nil, project)
					b.Notify()
					settle(bt)
					// The sidebar repeats the titles even without a project renderer.
					visible := slices.ContainsFunc(bt.AccessAll(), func(row ui.AccessInfo) bool {
						return row.Role == ui.RoleButton && !row.Offscreen && !row.Disabled &&
							row.Bounds.X > RailWidth+b.NavWidth && row.Bounds.H >= 56 && row.Name == project.Conversations[0].Title
					})
					if b.Page != ProjectPage || b.overviewProject() != project || !visible {
						t.Fatalf("%s: expected a visible project record, got %q", file, bt.Texts())
					}
					snapshot(t, bt, file)
				}
			}
		}
		// A search filters the rows; one that matches nothing shows the
		// empty state inside the card, and so does a tab without records.
		a.overview.Search = pr.Conversations[0].Title
		a.Notify()
		settle(tt)
		if got := rows(); len(got) != 1 || got[0].Name != pr.Conversations[0].Title {
			t.Fatalf("the search left %d rows", len(got))
		}
		a.overview.Search = "no such record"
		a.Notify()
		settle(tt)
		if len(rows()) != 0 || !tt.HasText(en("connection_search_empty")) {
			t.Fatalf("no empty search state: %q", tt.Texts())
		}
		a.overview.Search = ""
		a.Notify()
		click(t, tt, en("project_archived"))
		settle(tt)
		if got := rows(); len(got) != 1 || got[0].Name != archived.Title || !archived.Archived {
			t.Fatalf("the archive tab did not isolate the archived session: %v", got)
		}
		a.overview.Search = pr.Conversations[0].Title
		a.Notify()
		settle(tt)
		if len(rows()) != 0 || !tt.HasText(en("connection_search_empty")) {
			t.Fatalf("an active session matched the archive search: %q", tt.Texts())
		}
		a.overview.Search = ""
		a.Notify()
		settle(tt)
		row := rows()[0]
		tt.RightClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
		if err := tt.ChooseMenuItem(en("backup_unarchive")); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if archived.Archived || len(rows()) != 0 || !tt.HasText(en("backup_no_archived")) {
			t.Fatalf("restoring an archived session left its archive row: %q", tt.Texts())
		}
		click(t, tt, en("workspace_sessions"))
		settle(tt)
		if len(rows()) != len(pr.Conversations) {
			t.Fatal("the restored session did not return to the active list")
		}
	})

	t.Run("Edit", func(t *testing.T) {
		a, tt := demo(t)
		choose(t, tt, name, en("project_edit"))
		if d := a.Sidebar.Draft(); !d.Open {
			t.Fatalf("Edit project opened no editor: %q", tt.Texts())
		}
	})

	t.Run("NewSession", func(t *testing.T) {
		a, tt := demo(t)
		pr := a.Data.ProjectOf(name + "/flaky-test")
		n := len(pr.Conversations)
		choose(t, tt, name, en("workspace_new_session"))
		if len(pr.Conversations) != n+1 || a.Data.ProjectOf(a.Sidebar.Selected) != pr || a.Page != ConversationPage {
			t.Fatalf("New session: %d sessions, selected %q", len(pr.Conversations), a.Sidebar.Selected)
		}
	})

	t.Run("NewTerminal", func(t *testing.T) {
		a, tt := demo(t)
		choose(t, tt, name, en("workspace_new_terminal"))
		if a.panes.Active.Kind != panes.Terminal || !a.HasWorkspaceTerminal(a.panes.Active.ID) || len(a.Panel.Tabs) != 0 {
			t.Fatalf("New terminal: workspace %v, panel tabs %v", a.panes.Active, a.Panel.Tabs)
		}
		if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, "go test ./internal/...") }) {
			t.Fatalf("the terminal shows no screen: %q", tt.Texts())
		}
		if tt.HasText(en("workspace_terminal_preview")) {
			t.Fatal("the demo's terminal shows the preview's placeholder")
		}
		snapshot(t, tt, "demo-terminal")
	})

	t.Run("CopyPath", func(t *testing.T) {
		a, tt := demo(t)
		choose(t, tt, name, en("workspace_copy_path"))
		if got := tt.Clipboard(); got != a.Data.ProjectOf(name+"/flaky-test").Path {
			t.Fatalf("Copy path copied %q", got)
		}
	})

	t.Run("Worktrees", func(t *testing.T) {
		a, tt := demo(t)
		pr := a.Data.ProjectOf(name + "/flaky-test")
		trees, sessions := len(pr.Worktrees), len(pr.Conversations)
		choose(t, tt, name, en("worktree_manage"), en("worktree_create"))
		if len(pr.Worktrees) <= trees || len(pr.Conversations) != sessions+1 || a.Data.ProjectOf(a.Sidebar.Selected) != pr {
			t.Fatalf("Create worktree: %d worktrees, %d sessions", len(pr.Worktrees), len(pr.Conversations))
		}
		made := pr.Worktrees[len(pr.Worktrees)-1]
		// A worktree of the list opens the project's page.
		choose(t, tt, name, en("worktree_manage"), made.Branch)
		if _, id, shown := a.ProjectOwner(); !shown || id != pr.ID {
			t.Fatalf("the worktree opened page %q", a.Page)
		}
		// Removing names the worktree and asks once.
		n := len(pr.Worktrees)
		choose(t, tt, name, en("worktree_manage"), en("worktree_remove"), made.Branch)
		if !tt.HasText(en("worktree_remove_confirm")) || len(pr.Worktrees) != n {
			t.Fatalf("Remove worktree did not ask: %q", tt.Texts())
		}
		clickButton(t, tt, en("worktree_remove"))
		settle(tt)
		if len(pr.Worktrees) != n-1 || slices.Contains(pr.Worktrees, made) {
			t.Fatalf("the worktree was not removed: %+v", pr.Worktrees)
		}
	})

	t.Run("Remove", func(t *testing.T) {
		a, tt := demo(t)
		pr := a.Data.ProjectOf(name + "/flaky-test")
		n := len(a.Data.Projects)
		choose(t, tt, name, en("project_remove"))
		if !tt.HasText(en("project_remove_named", "name", pr.Path)) {
			t.Fatalf("Remove project did not ask: %q", tt.Texts())
		}
		clickButton(t, tt, en("project_remove"))
		settle(tt)
		if len(a.Data.Projects) != n-1 || slices.Contains(a.Data.Projects, pr) || a.Data.Find(a.Sidebar.Selected) == nil {
			t.Fatalf("the project was not removed: %d projects, selected %q", len(a.Data.Projects), a.Sidebar.Selected)
		}
	})

	// A session's menu in the demo: forks are made in memory; Export, Open
	// folder and New window, which need a Node or the system, are not
	// offered rather than left dead.
	t.Run("Session", func(t *testing.T) {
		a, tt := demo(t)
		cv := a.Data.Find(name + "/flaky-test")
		pr := a.Data.ProjectOf(cv.ID)
		menu := menu(t, tt, cv.Title)
		for _, key := range []string{"conversation_export", "files_open", "session_new_window"} {
			if slices.Contains(menu, en(key)) {
				t.Fatalf("the demo's session menu offers %q: %q", en(key), menu)
			}
		}
		tt.Key(0, ui.KeyEscape)
		settle(tt)
		n, trees := len(pr.Conversations), len(pr.Worktrees)
		choose(t, tt, cv.Title, en("session_fork"), en("session_fork_here"))
		fork := a.Data.Find(a.Sidebar.Selected)
		if len(pr.Conversations) != n+1 || fork == cv || fork.Title != cv.Title || len(fork.Turns) != len(cv.Turns) {
			t.Fatalf("Fork conversation: %d sessions, selected %q", len(pr.Conversations), a.Sidebar.Selected)
		}
		a.Sidebar.Selected = cv.ID
		a.Notify()
		settle(tt)
		a.Sidebar.SetCollapsed(nil)
		a.Notify()
		choose(t, tt, cv.Title, en("session_fork"), en("session_fork_worktree"))
		fork = a.Data.Find(a.Sidebar.Selected)
		if len(pr.Conversations) != n+2 || len(pr.Worktrees) <= trees || fork.Worktree != pr.Worktrees[len(pr.Worktrees)-1].Branch {
			t.Fatalf("Fork in new worktree: %d sessions, %d worktrees, fork %+v", len(pr.Conversations), len(pr.Worktrees), fork.Worktree)
		}
	})

	// last clicks the topmost button of a name: a dialog's over a row's.
	last := func(t *testing.T, tt *ui.Tester, label string) {
		t.Helper()
		all := tt.AccessAll()
		for i := len(all) - 1; i >= 0; i-- {
			if all[i].Role == ui.RoleButton && all[i].Name == label {
				b := all[i].Bounds
				tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
				settle(tt)
				return
			}
		}
		t.Fatalf("no button %q: %q", label, tt.Texts())
	}

	// Every other item of a session's menu changes the demo's memory: pin,
	// read state, the copies, rename, archive, and confirmed deletion.
	t.Run("SessionItems", func(t *testing.T) {
		a, tt := demo(t)
		cv := a.Data.Find(name + "/flaky-test")
		pr := a.Data.ProjectOf(cv.ID)
		title := cv.Title
		choose(t, tt, title, en("workspace_pin"))
		if !cv.Pinned || cv.PinOrder == nil {
			t.Fatal("Pin left the session unpinned")
		}
		choose(t, tt, title, en("workspace_unpin"))
		if cv.Pinned {
			t.Fatal("Unpin left the session pinned")
		}
		cv.Status = preview.Idle
		a.Notify()
		settle(tt)
		choose(t, tt, title, en("session_mark_unread"))
		if cv.Status != preview.Unread {
			t.Fatalf("Mark unread left status %d", cv.Status)
		}
		choose(t, tt, title, en("session_mark_read"))
		if cv.Status != preview.Idle {
			t.Fatalf("Mark read left status %d", cv.Status)
		}
		for key, want := range map[string]string{"workspace_copy_title": title, "session_copy_id": cv.ID, "workspace_copy_path": pr.Path} {
			choose(t, tt, title, en("content_copy"), en(key))
			if got := tt.Clipboard(); got != want {
				t.Fatalf("%s copied %q, want %q", key, got, want)
			}
		}
		choose(t, tt, title, en("workspace_rename"))
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("Stabilize the suite")
		tt.Key(0, ui.KeyEnter)
		settle(tt)
		if cv.Title != "Stabilize the suite" {
			t.Fatalf("Rename left %q", cv.Title)
		}
		title = cv.Title
		choose(t, tt, title, en("workspace_archive"))
		if !cv.Archived || a.Data.Find(a.Sidebar.Selected) == nil {
			t.Fatalf("Archive: archived %v, selected %q", cv.Archived, a.Sidebar.Selected)
		}
		other := pr.Conversations[0]
		if other == cv {
			other = pr.Conversations[1]
		}
		n := len(pr.Conversations)
		choose(t, tt, other.Title, en("session_delete"))
		if !tt.HasText(en("session_delete_named", "name", other.Title)) || len(pr.Conversations) != n {
			t.Fatalf("Delete did not ask: %q", tt.Texts())
		}
		last(t, tt, en("settings_delete"))
		if len(pr.Conversations) != n-1 || slices.Contains(pr.Conversations, other) {
			t.Fatalf("Delete left %d of %d sessions", len(pr.Conversations), n)
		}
	})

	// The groups' headers: the chats' "+", the projects' sort menu and Add
	// project, and a project's rows dragged into another order.
	t.Run("Groups", func(t *testing.T) {
		a, tt := demo(t)
		press := func(label string) {
			t.Helper()
			found := sidebarNamed(tt, label)
			if len(found) == 0 {
				t.Fatalf("the sidebar has no %q: %q", label, tt.Texts())
			}
			b := found[0].Bounds
			tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			settle(tt)
		}
		press(en("sidebar_sort"))
		clickItem(t, tt, en("session_order_name"))
		settle(tt)
		if *a.Sidebar.Sort != int(sidebar.SortName) {
			t.Fatalf("the sort menu left order %d", *a.Sidebar.Sort)
		}
		projects := len(a.Data.Projects)
		press(en("project_add"))
		if !a.Sidebar.Draft().Open {
			t.Fatal("Add project opened no editor")
		}
		pickSampleProjectFolder(t, a, tt, "demo-tool")
		last(t, tt, en("settings_save"))
		if len(a.Data.Projects) != projects+1 || a.Data.Projects[projects].Name != "demo-tool" {
			t.Fatalf("the editor added %d projects", len(a.Data.Projects)-projects)
		}
		// Under the creation order a project's row drags to another place.
		*a.Sidebar.Sort = int(sidebar.SortCreated)
		pr := a.Data.ProjectOf(name + "/flaky-test")
		var rows []*preview.Conversation
		for _, cv := range pr.Conversations {
			if !cv.Archived && !cv.Pinned {
				rows = append(rows, cv)
			}
		}
		a.Sidebar.Reveal(pr.ID)
		a.Notify()
		// Tall enough for the project's rows to be clear of the window's edge.
		tt.Resize(1280, 1400)
		settle(tt)
		from, to := sidebarNamed(tt, rows[0].Title), sidebarNamed(tt, rows[1].Title)
		if len(from) == 0 || len(to) == 0 {
			t.Fatalf("rows not shown: %q", tt.Texts())
		}
		dragTo(t, tt, from[0], from[0].Bounds.X+from[0].Bounds.W/2, to[0].Bounds.Y+to[0].Bounds.H-4, nil)
		if at := slices.Index(pr.Conversations, rows[0]); at != slices.Index(pr.Conversations, rows[1])+1 {
			t.Fatalf("the drag left %q at %d", rows[0].ID, at)
		}
	})

	// Host operations remain scoped to the monitored device in Demo mode.
	t.Run("HostMenu", func(t *testing.T) {
		a, tt := demo(t)
		a.OpenHost("local")
		a.Notify()
		settle(tt)
		openHostMore(t, tt)
		if _, ok := tt.AccessByRole(ui.RoleMenuItem, en("connection_action_edit")); ok {
			t.Fatal("demo device menu offers live Edit")
		}
		for _, key := range []string{"project_add", "port_mappings"} {
			if _, ok := tt.AccessByRole(ui.RoleMenuItem, en(key)); !ok {
				t.Fatalf("demo device menu lacks %q", key)
			}
		}
		clickItem(t, tt, en("project_add"))
		settle(tt)
		if draft := a.Sidebar.Draft(); !draft.Open || draft.Project != nil {
			t.Fatal("Add project opened no creation draft")
		}
		if _, ok := tt.AccessByRole(ui.RoleMenuButton, en("hosts")); ok {
			t.Fatal("demo retains global host switching")
		}
	})

	// The search palette's project opens the demo project's page, as the
	// menu's Project overview does.
	t.Run("Search", func(t *testing.T) {
		a, tt := demo(t)
		tt.Key(ui.Cmd, ui.KeyK)
		tt.Frame()
		tt.Frame()
		tt.Key(0, ui.KeyDown) // Projects, the second folder
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if a.search.folder != "projects" {
			t.Fatalf("the search is in folder %q", a.search.folder)
		}
		tt.Type("lumen")
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		settle(tt)
		if _, id, shown := a.ProjectOwner(); !shown || id != "lumen-web" || a.search.open {
			t.Fatalf("the project choice showed page %q, project %q", a.Page, id)
		}
	})

	// The launcher lists Browser, Terminal, Files and Git in the demo, each
	// opens, and the "+" menu lists the same.
	t.Run("Launcher", func(t *testing.T) {
		a, tt := demo(t)
		a.Sidebar.Selected = name + "/flaky-test"
		a.Notify()
		settle(tt)
		openLauncher := func() {
			// The title bar opens context for existing sessions. The panel
			// shortcut still opens the launcher when no tab is selected.
			tt.Key(ui.Cmd, ui.KeyD)
			settle(tt)
			if !a.PanelOpen || len(a.Panel.Tabs) != 0 || a.Panel.Active != (panel.Tab{}) {
				t.Fatalf("no empty launcher: panel open %v, tabs %v, active %v", a.PanelOpen, a.Panel.Tabs, a.Panel.Active)
			}
		}
		openLauncher()
		for _, r := range panel.Resources[4:] {
			if tt.HasText(en(r.Label)) {
				t.Fatalf("the launcher lists %q", en(r.Label))
			}
		}
		snapshot(t, tt, "demo-launcher")
		for i, r := range panel.Resources[:4] {
			if i != 0 {
				for _, tab := range a.Panel.Tabs {
					a.Panel.Close(tab)
					a.Notify()
				}
				settle(tt)
				assertPanelFolded(t, a, tt)
				openLauncher()
			}
			if !tt.HasText(en(r.Label)) {
				t.Fatalf("the launcher lacks %q: %q", en(r.Label), tt.Texts())
			}
			// The rail names Files and Git too: the launcher's row is in the panel.
			var row ui.AccessInfo
			for _, info := range tt.AccessAll() {
				if b := info.Bounds; info.Role == ui.RoleButton && info.Name == en(r.Label) && b.X > 1280-a.PanelWidth && b.Y >= HeaderHeight {
					row = info
					break
				}
			}
			if row.Bounds.W <= 0 || row.Bounds.H <= 0 || row.Offscreen || row.Disabled {
				t.Fatalf("the launcher has no enabled %q button: %+v", en(r.Label), row)
			}
			b := row.Bounds
			tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			settle(tt)
			if a.Panel.Active.Kind != r.Kind {
				t.Fatalf("%s opened %v", r.Label, a.Panel.Active)
			}
			switch r.Kind {
			case panel.Browser:
				// The tab is named after the page, which shows under the address.
				if !tt.HasText(a.Data.Workspace.Page.Title) || !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, "fifteen minutes") }) ||
					tt.HasText(en("resource_browser_preview")) {
					t.Fatalf("the demo's browser shows no page: %q", tt.Texts())
				}
				snapshot(t, tt, "demo-browser")
			case panel.Terminal:
				if tt.HasText(en("workspace_terminal_preview")) {
					t.Fatal("the demo's terminal shows the preview's placeholder")
				}
			}
		}
	})
}
