package live

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWindowPinnedConversationKeepsFiltersAndWindowSelection(t *testing.T) {
	snapshot, _ := liveChildFixture()
	child := snapshot.Sessions[1].ID
	r, services, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	before := r.App.SelectedConversation()
	spec := view.ConversationSpec{Session: child}
	viewHandle := services.MountConversation(spec)
	if viewHandle.Render == nil {
		t.Fatal("existing child session did not mount")
	}
	viewHandle.Close()
	// The window has a single tracker for all mounts; reopening must reuse it.
	again := services.MountConversation(spec)
	again.Close()
	if windowServiceMountTrackers(r) != 1 {
		t.Fatal("reopening the session accumulated window trackers")
	}
	m := windowDockedConversation{runtime: r, spec: spec, session: child}
	cv := m.target()
	if cv == nil || cv.ID != child.String() || cv.Node != snapshot.Node.String() || cv != m.target() {
		t.Fatal("pinned child was not projected consistently")
	}
	m.spec.Match = func(view.Session) bool { return false }
	if m.target() != nil {
		t.Fatal("stale association was still visible")
	}
	m.spec = view.ConversationSpec{Session: protocol.SessionID{99}}
	m.spec.ReadOnly = true
	if m.target() != nil || m.draft != nil {
		t.Fatal("missing read-only history admitted a writable draft")
	}
	m.spec.ReadOnly, m.spec.Match = false, func(view.Session) bool { return true }
	if m.target() != nil || m.draft != nil {
		t.Fatal("missing filtered history admitted an unrestricted draft")
	}
	m.spec.Match = nil
	if draft := m.target(); draft == nil || draft != m.draft || !unsentDraft(draft) || r.App.SelectedConversation() != before {
		t.Fatal("missing writable session did not open a draft inside its own mount")
	}
	m.close()
	if handle := services.MountConversation(view.ConversationSpec{Session: child, Draft: &view.ConversationDraft{}}); handle.Render != nil {
		t.Fatal("pinned mount offered a draft")
	}
}

func TestWindowScopedConversationCapturesDraft(t *testing.T) {
	project, team, role := protocol.ProjectID{1}, protocol.TeamID{2}, protocol.RoleID{3}
	other, provider := protocol.RoleID{4}, protocol.ProviderID{6}
	inherited, selected := protocol.DefaultConversationModel(), protocol.DefaultConversationModel()
	inherited.ID, selected.ID = "inherited", "selected"
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{7}
	snapshot.Teams = []protocol.TeamProfile{{ID: team, Revision: 8, Name: "Team", Members: []protocol.RoleID{role}}}
	snapshot.Roles = []protocol.RoleProfile{
		{ID: other, Name: "Other"},
		{ID: role, Revision: 9, Name: "Role", Appearance: &protocol.ProjectsAppearance{Icon: "avatar-fox", Color: "none"}, Model: &protocol.RoleModel{Provider: provider, Model: inherited.ID}},
	}
	snapshot.Providers = []protocol.ConversationProvider{{ID: provider, Enabled: true, DefaultModel: inherited.ID, Models: []protocol.ConversationModel{inherited, selected}}}
	r, services, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	association := protocol.ConversationAssociation{Namespace: "test", Kind: "role", ID: role.String()}
	match := func(s view.Session) bool { return s.Association != nil && *s.Association == association }
	invalid := services.MountConversation(view.ConversationSpec{Match: match, Draft: &view.ConversationDraft{Team: team, Role: role}})
	if invalid.Render != nil {
		t.Fatal("draft with both a team and a role mounted")
	}
	for _, tc := range []struct {
		name  string
		team  protocol.TeamID
		role  protocol.RoleID
		label string
	}{
		{name: "team", team: team, label: "Team"},
		{name: "role", role: role, label: "Role"},
		{name: "missing role", role: protocol.RoleID{5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := &view.ConversationDraft{Project: project, Association: &association, Team: tc.team, Role: tc.role}
			mounted := &windowDockedConversation{runtime: r, spec: view.ConversationSpec{Match: match, Draft: draft}}
			defer mounted.close()
			mounted.newDraft(nil)
			comp := r.App.DraftComposer(mounted.draftID)
			if comp.Project != project.String() || mounted.hasDraft() {
				t.Fatal("a new composer should carry the mount's project without claiming an empty draft")
			}
			ctx := &composer.Context{Models: r.models()}
			projectComposer := func() {
				r.projectTeamComposer(mounted.draft, comp, ctx, "en")
				mounted.projectScope(mounted.draft, comp, ctx)
			}
			projectComposer()
			if tc.role == role {
				choice := comp.MemberModels[role.String()]
				if choice == nil || choice.Model != modelKey(provider, inherited.ID) {
					t.Fatalf("draft did not inherit its role's model: %#v", choice)
				}
				choice.Model, choice.Overridden = modelKey(provider, selected.ID), true
				projectComposer()
			}
			if comp.SelectTeam("") || comp.SelectTeam(defaultTeamID) || comp.TeamLocked {
				t.Fatal("scoped composer lets the execution change or locks the model controls")
			}
			x := &conversationActions{r: r, cv: mounted.draft, comp: comp, draft: draft}
			var start protocol.ConversationStart
			err := x.captureStartScope(&start)
			if tc.label == "" {
				if len(ctx.Teams) != 0 || faultCode(err) != protocol.ErrorCodeNotFound {
					t.Fatalf("an unavailable role must not fall back to all roles: teams %#v, error %v", ctx.Teams, err)
				}
				return
			}
			if err != nil || start.Execution != protocol.ConversationExecutionTeam || !mounted.match(protocol.Session{Association: start.Association}) {
				t.Fatalf("invalid native start scope: %#v, error %v", start, err)
			}
			if len(ctx.Teams) != 1 || ctx.Teams[0].Name != tc.label {
				t.Fatalf("wrong projected scope: %#v", ctx.Teams)
			}
			projected := ctx.Teams[0]
			if tc.team != (protocol.TeamID{}) {
				if projected.ID != team.String() || len(projected.Members) != 1 || projected.AvatarRole != nil {
					t.Fatalf("single-member team lost its team identity: %#v", projected)
				}
				if start.Role != nil || start.Team == nil || start.Team.ID != team || start.Team.Revision == nil || *start.Team.Revision != 8 {
					t.Fatalf("wrong team capture: %#v", start)
				}
			} else {
				if projected.ID != defaultTeamID || projected.AvatarRole == nil || projected.AvatarRole.ID != role.String() || projected.AvatarRole.Avatar != "avatar-fox" {
					t.Fatalf("wrong scoped role avatar: %#v", projected.AvatarRole)
				}
				if start.Team != nil || start.Role == nil || *start.Role != (protocol.RoleReference{ID: role, Revision: 9}) || len(ctx.Teams[0].Members) != 1 {
					t.Fatalf("wrong single-role capture: %#v, %#v", start, ctx.Teams)
				}
				if model := start.Models[role]; len(start.Models) != 1 || model.Provider != provider || model.Model != selected.ID {
					t.Fatalf("single-role start did not retain the selected model: %#v", start.Models)
				}
			}
			comp.Draft = "Unsent"
			if !mounted.hasDraft() {
				t.Fatal("mount did not retain unsent input")
			}
			comp.Draft = ""
			r.conversationCreations[mounted.draftID] = &conversationCreation{}
			if !mounted.hasDraft() {
				t.Fatal("mount did not retain an unconfirmed submission")
			}
			delete(r.conversationCreations, mounted.draftID)
			if mounted.hasDraft() {
				t.Fatal("settled empty mount is not releasable")
			}
		})
	}
}

func TestWindowConversationWorkspaceProjectNavigation(t *testing.T) {
	project, other := protocol.ProjectID{1}, protocol.ProjectID{2}
	tree, session := protocol.WorktreeID{3}, protocol.SessionID{4}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{5}
	snapshot.Projects = []protocol.Project{{ID: project, Name: "Captured project", Path: "/captured"}, {ID: other, Name: "Other project", Path: "/other"}}
	snapshot.Worktrees = []protocol.Worktree{{ID: tree, Project: &project, Path: "/captured", Main: true}}
	snapshot.Sessions = []protocol.Session{{ID: session, Project: &project, Worktree: tree, Revision: 1, Config: protocol.DefaultSessionConfig(), Roles: protocol.DefaultRoleSnapshot()}}
	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	history := r.App.Data.Find(session.String())
	if history == nil {
		t.Fatal("fixture history is not projected")
	}
	// Use a fixed transcript; this test does not need the Node's conversation feed.
	r.conversationWatches[session] = func() {}
	history.Session.Loading = false
	history.Turns = []conversation.Turn{{ID: "previous", User: "Earlier message"}}
	for _, scope := range []struct {
		name string
		role protocol.RoleID
		team protocol.TeamID
	}{
		{name: "role", role: protocol.RoleID{6}},
		{name: "team", team: protocol.TeamID{7}},
		{name: "global"},
	} {
		t.Run(scope.name, func(t *testing.T) {
			var choices []protocol.ProjectID
			draft := &view.ConversationDraft{Project: project, Role: scope.role, Team: scope.team}
			mounted := &windowDockedConversation{runtime: r, spec: view.ConversationSpec{
				Draft: draft, Match: func(s view.Session) bool { return s.ID == session },
				SelectWorkspaceProject: func(id protocol.ProjectID) { choices = append(choices, id) },
				HideWelcomeShortcuts:   true,
			}}
			defer mounted.close()
			mounted.newDraft(nil)
			original := mounted.draft
			comp := r.App.Composer(original.ID)
			comp.Draft = "Unsent draft"
			tester := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				key := ui.NewSignal(mounted.currentSurface())
				ui.OnCleanup(r.delivery.bind(c.Post, func(map[string]struct{}) { key.Set(mounted.currentSurface()) }))
				ui.DynamicOn(key.Get, func(dockedSurfaceKey) { mounted.render(c) })
			}, 560, 740, "en")
			defer tester.Close()
			tester.Frame()
			if !tester.HasText(i18n.In("en", "welcome_title")) {
				t.Fatalf("no native welcome for %s: %v", scope.name, tester.Texts())
			}
			checkPicker := func(option string) {
				t.Helper()
				_, found := tester.AccessNamed("Captured project")
				if found != (scope.name != "global") {
					t.Fatalf("picker present = %v for %s: %v", found, scope.name, tester.Texts())
				}
				if found {
					for _, name := range []string{"Captured project", option} {
						if err := tester.Click(name); err != nil {
							t.Fatalf("click %q: %v; texts=%v", name, err, tester.Texts())
						}
						tester.Frame()
					}
				}
			}
			checkPicker("Other project")
			if mounted.selectedSession() != (protocol.SessionID{}) || mounted.draft != original || comp.Project != project.String() || comp.Draft != "Unsent draft" {
				t.Fatal("project navigation changed the captured draft")
			}
			if !mounted.focusSession(session) {
				t.Fatal("fixture session did not become active")
			}
			tester.Frame()
			// The newly mounted dock measures its sheet before placing it.
			tester.Frame()
			if tester.HasText(i18n.In("en", "welcome_title")) {
				t.Fatal("history still rendered the welcome surface")
			}
			checkPicker(i18n.In("en", "composer_workspace_no_project"))
			if mounted.selectedSession() != session || r.App.Composer(session.String()).Project != project.String() || draft.Project != project {
				t.Fatal("project navigation altered the captured session")
			}
			if scope.name == "global" {
				if len(choices) != 0 {
					t.Fatalf("global recipient navigated projects: %v", choices)
				}
			} else if want := []protocol.ProjectID{other, {}}; !reflect.DeepEqual(choices, want) {
				t.Fatalf("project navigation = %v, want %v", choices, want)
			}
		})
	}
}

func TestWindowConversationStartUsesMountedProject(t *testing.T) {
	mountedProject, editorProject := protocol.ProjectID{1}, protocol.ProjectID{2}
	mountedTree, editorTree := protocol.WorktreeID{3}, protocol.WorktreeID{4}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{7}
	snapshot.Worktrees = []protocol.Worktree{
		{ID: mountedTree, Project: &mountedProject, Path: "/mounted", Main: true},
		{ID: editorTree, Project: &editorProject, Path: "/editor", Main: true},
	}
	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	for _, tc := range []struct {
		name     string
		draft    *view.ConversationDraft
		project  *protocol.ProjectID
		worktree *protocol.WorktreeID
	}{
		{name: "mounted project", draft: &view.ConversationDraft{Project: mountedProject}, project: &mountedProject, worktree: &mountedTree},
		{name: "no project", draft: &view.ConversationDraft{}},
		{name: "legacy editor project", project: &editorProject, worktree: &editorTree},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mounted := &windowDockedConversation{runtime: r, spec: view.ConversationSpec{Draft: tc.draft}}
			defer mounted.close()
			mounted.newDraft(nil)
			comp := r.App.Composer(mounted.draftID)
			comp.Project = editorProject.String()
			x := &conversationActions{r: r, cv: mounted.draft, comp: comp, draft: tc.draft}
			x.start(composer.Message{Text: "Start"}, protocol.DefaultSessionConfig(), false)
			pending := r.conversationCreations[mounted.draftID]
			if pending == nil || pending.request.Command.Kind != "start_session" {
				t.Fatal("native start was not prepared")
			}
			input, ok := detail[protocol.ConversationStart](pending.request.Command.Data)
			if !ok || !reflect.DeepEqual(input.Project, tc.project) || !reflect.DeepEqual(input.Worktree, tc.worktree) {
				t.Fatalf("start did not capture the expected project and worktree: %#v", input)
			}
		})
	}
}

func TestWindowConversationSendGateKeepsComposerInput(t *testing.T) {
	comp := composer.New("")
	allow := true
	x := &conversationActions{comp: comp, canSend: func() bool { return allow }}
	if !x.sendAllowed() {
		t.Fatal("initial send gate is closed")
	}
	allow = false
	file := &composer.Attachment{}
	x.Send(composer.Message{Text: "Keep this", Attachments: []*composer.Attachment{file}, References: []composer.Reference{{ID: "ref"}}})
	if comp.Draft != "Keep this" || len(comp.Attachments) != 1 || comp.Attachments[0] != file || len(comp.References) != 1 {
		t.Fatal("a stale send action lost text, attachments or references")
	}
}

func TestDockedConnectionResourceDraftDoesNotBorrowLocalProject(t *testing.T) {
	localProject := protocol.ProjectID{9}
	localTree := protocol.WorktreeID{10}
	sshID := protocol.NewSshID()
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{7}
	snapshot.Projects = []protocol.Project{{ID: localProject, Name: "Local Repo", Path: "/local-repo"}}
	snapshot.Worktrees = []protocol.Worktree{{ID: localTree, Project: &localProject, Path: "/local-repo", Main: true}}
	snapshot.Ssh = []protocol.SshProfile{{ID: sshID, Name: "Test Server"}}
	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)

	resource := &protocol.ConnectionResource{Kind: "ssh", Data: sshID}
	mounted := &windowDockedConversation{
		runtime:  r,
		resource: resource,
		spec: view.ConversationSpec{
			Match: func(session protocol.Session) bool {
				return pluginNativeResourceEqual(session.Config.Resource, resource)
			},
			Config: func(base protocol.SessionConfig) protocol.SessionConfig {
				base.Resource = resource
				return base
			},
		},
	}
	defer mounted.close()
	mounted.newDraft(nil)
	comp := r.App.Composer(mounted.draftID)

	// Render through scopedConversation (the exact path that previously
	// auto-populated comp.Project with the most recent local project).
	tester := ui.NewTester(func() {
		c := ui.Current()
		_, _ = r.scopedConversation(c, mounted.draft, comp, nil, nil)
	}, 400, 300)
	defer tester.Close()
	tester.Frame()
	if comp.Project != "" || comp.Worktree != "" {
		t.Fatalf("docked connection draft borrowed local project/worktree: project=%q worktree=%q", comp.Project, comp.Worktree)
	}

	// Even if a stale project lingers on the composer, start_session for a
	// connection resource must never send both Project/Worktree and Resource.
	comp.Project = localProject.String()
	comp.Worktree = "/local-repo"
	cfg := mounted.spec.Config(protocol.DefaultSessionConfig())
	x := &conversationActions{r: r, cv: mounted.draft, comp: comp, mountedDraft: mounted}
	x.start(composer.Message{Text: "你好"}, cfg, false)
	pending := r.conversationCreations[mounted.draftID]
	if pending == nil || pending.request.Command.Kind != "start_session" {
		t.Fatal("connection resource start_session was not prepared")
	}
	input, ok := detail[protocol.ConversationStart](pending.request.Command.Data)
	if !ok || input.Project != nil || input.Worktree != nil || input.Config == nil || !pluginNativeResourceEqual(input.Config.Resource, resource) {
		t.Fatalf("connection resource start_session leaked project/worktree or lost resource: %#v", input)
	}
}

func TestDockedOverviewSeparatesRetainedBodyOwners(t *testing.T) {
	body := "contact"
	spec := view.ConversationSpec{
		ResourcePanelScope: func() string { return "shared" },
		Overview: func(*ui.Context) *view.ConversationOverview {
			return &view.ConversationOverview{BodyKey: body, Render: func(*ui.Context, func()) {}}
		},
	}
	a, b := &windowDockedConversation{spec: spec}, &windowDockedConversation{spec: spec}
	key, first := a.overview(nil)
	_, again := a.overview(nil)
	other, second := b.overview(nil)
	if key != "shared" || key != other || first.BodyKey == "" || first.BodyKey != again.BodyKey || first.BodyKey == second.BodyKey {
		t.Fatal("a shared resource panel must retain only its own mounted inspector")
	}
	body = "another"
	if _, next := a.overview(nil); next.BodyKey == first.BodyKey {
		t.Fatal("new contact reused a previous body")
	}
	body = ""
	if _, plain := a.overview(nil); plain.BodyKey != "" {
		t.Fatal("snapshot-only modules must receive replacements")
	}
}

func TestDockedHeaderOnlySharesReactiveOwners(t *testing.T) {
	value := composer.Overview{BodyKey: "pane", Title: "Details", Badge: 1}
	previous := dockedHeaderOverview{scope: "contact", model: &value}
	current := previous
	copy := value
	current.model = &copy
	if !sameDockedHeaderOverview(current, previous) {
		t.Fatal("a fresh publication replaced identical controls")
	}
	for _, change := range []func(*dockedHeaderOverview){
		func(h *dockedHeaderOverview) { h.scope = "other" },
		func(h *dockedHeaderOverview) { h.model.BodyKey = "another" },
		func(h *dockedHeaderOverview) { h.model.Badge++ },
		func(h *dockedHeaderOverview) { h.model.Attention = true },
	} {
		copy = value
		next := current
		change(&next)
		if sameDockedHeaderOverview(next, previous) {
			t.Fatalf("ignored new header %+v", next)
		}
	}
	value.BodyKey = ""
	if sameDockedHeaderOverview(previous, previous) {
		t.Fatal("unkeyed snapshots lost their callbacks")
	}
}

func TestDockedHeaderRetainsPressAcrossOverviewUpdates(t *testing.T) {
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{5}
	session := protocol.DefaultSession()
	session.ID, session.Revision, session.Activity.Title = protocol.SessionID{1}, 1, "Existing discussion"
	snapshot.Sessions = []protocol.Session{session}
	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	for _, control := range []string{"chat_connection_history", "chat_new"} {
		t.Run(control, func(t *testing.T) {
			badge := ui.NewSignal(1)
			mounted := &windowDockedConversation{runtime: r, spec: view.ConversationSpec{
				Draft: &view.ConversationDraft{},
				Match: func(view.Session) bool { return true },
				Overview: func(*ui.Context) *view.ConversationOverview {
					return &view.ConversationOverview{BodyKey: "contact", Title: "Tasks", Badge: badge.Get()}
				},
			}}
			defer mounted.close()
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				ui.Row().Children(func() { mounted.header(c, "") })
			}, 640, 480, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.SetLocale("zh-CN")
			tt.Frame()
			label := i18n.In("zh-CN", control)
			if _, ok := tt.AccessByRole(ui.RoleButton, label); !ok {
				t.Fatalf("button lost the current locale: %v", tt.Texts())
			}
			cv := mounted.target()
			before := cv.Turns
			cv.Turns = []conversation.Turn{{}}
			cv.Turns[0].Reply.Status = conversation.Running
			r.App.NotifySession(cv.ID)
			tt.Frame()
			if b, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !b.Disabled {
				t.Fatal("running session left the control enabled")
			}
			cv.Turns = before
			r.App.NotifySession(cv.ID)
			tt.Frame()
			button, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok || button.Disabled {
				t.Fatalf("missing enabled control: %v", tt.Texts())
			}
			at := button.Bounds.Center()
			tt.Press(at, 0)
			badge.Set(2)
			tt.Frame()
			if !tt.HasText("2") {
				t.Fatalf("badge did not update: %v", tt.Texts())
			}
			tt.Release(at)
			tt.Frame()
			if control == "chat_new" && mounted.draft == nil {
				t.Fatal("new session press was lost")
			}
			if control == "chat_connection_history" && !tt.HasText(session.Activity.Title) {
				t.Fatalf("history press was lost: %v", tt.Texts())
			}
		})
	}
}
