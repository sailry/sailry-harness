package composer

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestDraftLocationMenu(t *testing.T) {
	uitest.Parallel(t)
	state := New("local/model")
	state.Host, state.Draft, state.Team = "local", "Keep my draft", "local-team"
	ctx := &Context{Hosts: []Host{{ID: "local", Name: "This device"}, {ID: "remote", Name: "Debian"}},
		Projects: []Project{{ID: "same", Host: "local", Name: "Local folder"}, {ID: "same", Host: "remote", Name: "Remote folder"}}}
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.End), s.Padding(20)).Children(func() { state.contextBar(c, ctx, nil) })
	}, 600, 480, "en")
	project, projectFound := tester.AccessNamed(i18n.In("en", "composer_no_project"))
	host, hostFound := tester.AccessNamed("This device")
	if !projectFound || !hostFound || host.Bounds.X < project.Bounds.X+project.Bounds.W || host.Bounds.Y != project.Bounds.Y {
		t.Fatalf("host choice must sit beside the project choice: project=%+v host=%+v", project, host)
	}
	click := func(name string) {
		t.Helper()
		if err := tester.Click(name); err != nil {
			t.Fatalf("click %q: %v; texts=%v", name, err, tester.Texts())
		}
		tester.Advance(300 * time.Millisecond)
		tester.Frame()
	}
	click("This device")
	click("Debian")
	if state.Host != "remote" || state.Project != "" || state.Model != "" || state.Team != "" || state.Draft != "Keep my draft" {
		t.Fatalf("host choice lost draft or retained another host's configuration: %+v", state)
	}
	click(i18n.In("en", "composer_no_project"))
	if tester.HasText(i18n.In("en", "composer_execution_host")) {
		t.Fatal("project menu still contains an execution-host submenu")
	}
	if _, found := tester.AccessByRole(ui.RoleMenuItem, i18n.In("en", "composer_no_project")); found {
		t.Fatal("project menu must not offer a standalone chats/no-project item")
	}
	click("Local folder")
	if state.Host != "local" || state.Project != "same" || state.Worktree != "" || state.project(ctx).Name != "Local folder" {
		t.Fatalf("plain project did not supply its own host: %+v", state)
	}
	if _, found := tester.AccessNamed("This device"); found {
		t.Fatal("project host can be selected independently of its project")
	}
	click("Local folder")
	click("Remote folder")
	if state.Host != "remote" || state.project(ctx).Name != "Remote folder" {
		t.Fatalf("same-ID project was resolved on another host: %+v", state)
	}
	ctx.Projects[1].Worktrees = []Worktree{{Branch: "main", Main: true}, {Branch: "feature"}}
	state.Worktree = "feature"
	click("Remote folder")
	click("Remote folder")
	if state.Worktree != "feature" {
		t.Fatal("reselecting the current project reset the draft's checkout")
	}
}

func TestProjectRequestRetiresWithDraft(t *testing.T) {
	state := New("model")
	ctx := &Context{Projects: []Project{{ID: "target", Name: "Choose target"}}}
	shown := ui.NewSignal(true)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Show(shown.Get, func() { state.contextBar(c, ctx, nil) })
	}, 600, 480, "en")
	defer tt.Close()
	state.OpenProjectPicker()
	shown.Set(false)
	tt.Frame()
	state.OpenProjectPicker()
	shown.Set(true)
	tt.Frame()
	if tt.HasText("Choose target") {
		t.Fatal("retired request reopened after remount")
	}
	state.OpenProjectPicker()
	ctx.LocationLocked = true
	state.Refresh(LocationPart)
	tt.Frame()
	ctx.LocationLocked = false
	state.Refresh(LocationPart)
	tt.Frame()
	if tt.HasText("Choose target") {
		t.Fatal("locked request survived unlock")
	}
	state.OpenProjectPicker()
	tt.Advance(time.Second)
	if err := tt.Click("Choose target"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if state.Project != "target" {
		t.Fatal("new mount did not handle the choice")
	}
}

func TestProjectPickerSurvivesOverlappingDraftRemount(t *testing.T) {
	state := New("model")
	split := ui.NewSignal(false)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.DynamicOn(split.Get, func(inSplit bool) {
			project := Project{ID: "old", Name: "Old target"}
			if inSplit {
				project = Project{ID: "new", Name: "New target"}
			}
			state.contextBar(c, &Context{Projects: []Project{project}}, nil)
		})
	}, 600, 480, "en")
	defer tt.Close()

	state.OpenProjectPicker()
	split.Set(true)
	tt.Frame()
	if tt.HasText("Old target") || tt.HasText("New target") {
		t.Fatal("the retired bar's pending request opened a menu after the split")
	}
	state.OpenProjectPicker()
	tt.Advance(time.Second)
	if err := tt.Click("New target"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if state.Project != "new" {
		t.Fatalf("replacement bar selected project %q", state.Project)
	}
}

func TestDraftLocationMenuEmptyProjects(t *testing.T) {
	uitest.Parallel(t)
	state := New("local/model")
	state.Host = "local"
	ctx := &Context{Hosts: []Host{{ID: "local", Name: "This device"}}}
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.End), s.Padding(20)).Children(func() { state.contextBar(c, ctx, nil) })
	}, 600, 480, "en")

	noProj := i18n.In("en", "composer_no_project")
	if noProj != "No projects" {
		t.Fatalf("composer_no_project(en) = %q, want %q", noProj, "No projects")
	}
	if !tester.HasText(noProj) {
		t.Fatalf("empty project picker did not show %q: %v", noProj, tester.Texts())
	}
	if err := tester.Click(noProj); err != nil {
		t.Fatalf("click %q: %v", noProj, err)
	}
	tester.Advance(300 * time.Millisecond)
	tester.Frame()
	if _, found := tester.AccessByRole(ui.RoleMenuItem, noProj); found {
		t.Fatal("empty project menu must not include a standalone chats/no-project item")
	}
	if _, found := tester.AccessByRole(ui.RoleMenuItem, i18n.In("en", "project_add")); !found {
		t.Fatalf("empty project menu missing %q: %v", i18n.In("en", "project_add"), tester.Texts())
	}
}

func TestHideModelPickerHidesModelChipOnlyWhenSet(t *testing.T) {
	uitest.Parallel(t)
	for _, hide := range []bool{false, true} {
		state := New("p/gpt")
		ctx := &Context{
			Models:          []Model{{ID: "p/gpt", Name: "GPT-6.2 Astra"}},
			HideModelPicker: hide,
		}
		actions := &pastedImageActions{}
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			View(c, state, ctx, actions)
		}, 700, 200, "en")
		hasModel := tt.HasText("GPT-6.2 Astra")
		if hide && hasModel {
			t.Fatalf("HideModelPicker=true still rendered model chip: %v", tt.Texts())
		}
		if !hide && !hasModel {
			t.Fatalf("HideModelPicker=false did not render model chip: %v", tt.Texts())
		}
	}
}

func TestDockedWorkspaceProjectMenu(t *testing.T) {
	uitest.Parallel(t)
	state := New("model")
	state.Draft, state.Host, state.Project, state.Worktree = "Keep this", "local", "captured", "checkout"
	actions := &pastedImageActions{}
	picker := &WorkspaceProjectPicker{Node: "local", Selected: "one"}
	picker.Select = func(id string) { picker.Selected = id }
	ctx := &Context{
		Docked: true, WorkspaceProject: picker, LocationLocked: true, HideExecutionLocation: true,
		Activity: Activity{Connected: true}, Models: []Model{{ID: "model"}},
		Projects: []Project{
			{ID: "one", Host: "remote", Name: "Remote project"},
			{ID: "one", Host: "local", Name: "Local project"},
			{ID: "two", Host: "local", Name: "Other project"},
			{ID: "captured", Host: "local", Name: "Execution project"},
		},
	}
	tester := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center)).Children(func() { View(c, state, ctx, actions) })
	}, 420, 480, 1, "en", uitest.Quiet)
	tester.Frame()
	button, found := tester.AccessNamed("Local project")
	send, sendFound := tester.AccessNamed(i18n.In("en", "send"))
	if gap := button.Bounds.Y - send.Bounds.Y - send.Bounds.H; !found || !sendFound || send.Disabled || gap < 0 || gap > 28 {
		t.Fatalf("workspace picker is not just under the composer: picker=%+v send=%+v", button, send)
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%v", label, err, tester.Texts())
		}
		tester.Frame()
	}
	click("Local project")
	if tester.HasText("Remote project") || tester.HasText(i18n.In("en", "project_add")) || tester.HasText("checkout") {
		t.Fatalf("workspace menu exposed another Node or execution controls: %v", tester.Texts())
	}
	click("Other project")
	if picker.Selected != "two" {
		t.Fatalf("workspace project = %q, want two", picker.Selected)
	}
	click("Other project")
	click("No project")
	if _, found := tester.AccessNamed("No project"); !found {
		t.Fatalf("projectless workspace button does not say No project: %v", tester.Texts())
	}
	if picker.Selected != "" || state.Project != "captured" || state.Host != "local" || state.Worktree != "checkout" ||
		state.Draft != "Keep this" || actions.sent.Text != "" {
		t.Fatalf("project navigation changed the captured composer or sent a message: picker=%q state=%+v sent=%+v", picker.Selected, state, actions.sent)
	}
	click(i18n.In("en", "send"))
	if actions.sent.Text != "Keep this" {
		t.Fatalf("send no longer delivers the captured draft: %+v", actions.sent)
	}
}

func TestWorktreeMenuCreateFollowsAssembly(t *testing.T) {
	uitest.Parallel(t)
	for _, hidden := range []bool{false, true} {
		state := New("local/model")
		state.Host, state.Project, state.Worktree = "local", "repo", "main"
		ctx := &Context{Repository: Repository{Kind: Git, Branch: "main"}, NoWorktreeCreate: hidden,
			Projects: []Project{{ID: "repo", Host: "local", Name: "Repo", Worktrees: []Worktree{{Branch: "main", Main: true}, {Branch: "feature"}}}}}
		tester := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.End), s.Padding(20)).Children(func() { state.contextBar(c, ctx, nil) })
		}, 600, 480, "en")
		if err := tester.Click("main"); err != nil {
			t.Fatalf("worktree menu: %v; texts=%v", err, tester.Texts())
		}
		tester.Advance(300 * time.Millisecond)
		tester.Frame()
		if !tester.HasText("feature") {
			t.Fatalf("worktree menu did not open: %v", tester.Texts())
		}
		ctx.Projects = append([]Project(nil), ctx.Projects...)
		state.Refresh()
		tester.Frame()
		if !tester.HasText("feature") {
			t.Fatal("an unrelated projection dismissed the worktree menu")
		}
		if got := tester.HasText(i18n.In("en", "location_create")); got == hidden {
			t.Fatalf("New worktree shown = %v with NoWorktreeCreate %v", got, hidden)
		}
	}
}

func TestOpenWorktreeMenuFollowsBranchRead(t *testing.T) {
	uitest.Parallel(t)
	state := New("local/model")
	state.Host, state.Project, state.Worktree = "local", "repo", "main"
	branch := ui.NewSignal("")
	var selected string
	ctx := &Context{Repository: Repository{Kind: Git, Branch: "main"},
		Projects: []Project{{ID: "repo", Host: "local", Name: "Repo", Worktrees: []Worktree{{Branch: "main", Main: true}}}},
		WorktreeOptions: func(c *ui.Context, m *kit.Menu) {
			if name := branch.Get(); name != "" && m.Item(name).Chosen() {
				selected = name
			}
		}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Size(s.Fill), s.Justify(s.End)).Children(func() { state.contextBar(c, ctx, nil) })
	}, 600, 480, "en")
	defer tt.Close()
	if err := tt.Click("main"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Repo") || tt.HasText("topic") {
		t.Fatal("expected the checkout before its branches")
	}
	branch.Set("topic")
	tt.Frame()
	if err := tt.Click("topic"); err != nil || selected != "topic" {
		t.Fatalf("late branch was not selectable: %q, %v", selected, err)
	}
}

func TestCapturedLocationCannotChange(t *testing.T) {
	uitest.Parallel(t)
	for _, reason := range []string{"readonly", "admitted", "attachments"} {
		t.Run(reason, func(t *testing.T) {
			state := New("original-model")
			state.Host, state.Project, state.Worktree, state.Draft = "local", "project", "tree", "Retained"
			ctx := &Context{Readonly: reason == "readonly", LocationLocked: reason == "admitted"}
			if reason == "attachments" {
				state.Attachments = []*Attachment{{ID: "upload", Status: Preparing}}
			}
			state.chooseLocation(ctx, "remote", "", "")
			if state.Host != "local" || state.Project != "project" || state.Worktree != "tree" || state.Model != "original-model" || state.Draft != "Retained" {
				t.Fatalf("captured location changed: %+v", state)
			}
		})
	}
}

func TestLockedProjectNameHiddenInNarrowComposer(t *testing.T) {
	uitest.Parallel(t)
	projects := []Project{{
		Host: "local", ID: "p1", Name: "sailry-code-product",
		Worktrees: []Worktree{{Branch: "task/4ae65e59", Main: true}},
	}}
	for _, tc := range []struct {
		name     string
		width    int
		locked   bool
		wantProj bool
	}{
		{"narrow locked hides project", 480, true, false},
		{"wide locked shows project", 680, true, true},
		{"narrow unlocked keeps project picker", 480, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := New("m1")
			state.Host, state.Project, state.Worktree = "local", "p1", "task/4ae65e59"
			ctx := &Context{
				Models:         []Model{{ID: "m1", Name: "Model"}},
				Projects:       projects,
				Repository:     Repository{Kind: Git, Branch: "task/4ae65e59"},
				LocationLocked: tc.locked,
			}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Dark)
				View(c, state, ctx, &discussionActions{})
			}, tc.width, 240, "en")
			tt.Frame()
			if got := tt.HasText("sailry-code-product"); got != tc.wantProj {
				t.Fatalf("HasText(project) = %v, want %v (texts=%v)", got, tc.wantProj, tt.Texts())
			}
			if !tt.HasText("task/4ae65e59") {
				t.Fatalf("worktree branch missing: %v", tt.Texts())
			}
		})
	}
}
