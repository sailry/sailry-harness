package live

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	teamsdesktop "github.com/sailry/sailry-harness/modules/teams/desktop"
)

func mountBotSlashNew(t *testing.T, snapshot protocol.Snapshot, mounted *windowDockedConversation) *ui.Tester {
	t.Helper()
	existing := snapshot.Sessions[0]
	feed := protocol.DefaultConversationSnapshot()
	feed.Node, feed.Page.Session, feed.Page.Revision = snapshot.Node, existing.ID, existing.Revision
	controller := client.New(&conversationTestTransport{snapshot: snapshot, conversation: feed})
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })

	// The shell owns snapshot delivery and rebinds the dock's command callbacks
	// when a new projection replaces the selected conversation object.
	const page shell.Page = "page:bot"
	assembly := shell.Assembly{DefaultPage: page, EnableProjects: true, WorkspacePages: []shell.NativePage{{
		Page:    page,
		Feature: shell.Feature{ID: string(page), Label: "Bot"},
		Render:  func(c *ui.Context, _ *shell.App) { mounted.render(c) },
	}}}
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), assembly)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })
	mounted.runtime = r
	t.Cleanup(mounted.close)
	r.App.SetWelcome(true)
	window := mountRuntimeTest(t, r.App.View, 1080, 780, 1, "zh-CN", ui.TesterOptions{})
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		window.Advance(17 * time.Millisecond)
		window.Frame()
		state, watched := controller.Conversation(existing.ID)
		field, ok := window.AccessByRole(ui.RoleTextField, i18n.In("zh-CN", "composer"))
		if mounted.selectedSession() == existing.ID && controller.Connected() && watched && state.Connected && !state.Loading &&
			ok && !field.Disabled && !field.Offscreen && field.Bounds.W > 0 && field.Bounds.H > 0 {
			return window
		}
	}
	t.Fatalf("Bot composer not ready: page=%q selected=%v connected=%v texts=%q", r.App.Page, mounted.selectedSession(), controller.Connected(), window.Texts())
	return nil
}

func enterMountedBotSlashNew(t *testing.T, window *ui.Tester, mounted *windowDockedConversation) {
	t.Helper()
	comp := mounted.runtime.App.Composer(mounted.selectedSession().String())
	if err := window.Click(i18n.In("zh-CN", "composer")); err != nil {
		t.Fatal(err)
	}
	window.Type("/new")
	window.Frame()
	if comp.Draft != "/new" {
		t.Fatalf("mounted Bot composer input = %q, want /new", comp.Draft)
	}
	window.Key(0, ui.KeyEnter)
	window.Frame()
	window.Frame()
}

func TestMountedBotConversationSlashNewStartsFreshDraft(t *testing.T) {
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	existing := protocol.DefaultSession()
	existing.ID = protocol.SessionID{7}
	existing.Revision = 1
	existing.Activity.Title = "Old Bot history"
	snapshot.Sessions = []protocol.Session{existing}

	mounted := &windowDockedConversation{
		spec: view.ConversationSpec{
			Draft:            &view.ConversationDraft{},
			Match:            func(view.Session) bool { return true },
			HideNewSession:   true,
			HideHistory:      true,
			HideModeControls: true,
		},
	}
	window := mountBotSlashNew(t, snapshot, mounted)
	if mounted.selectedSession() != existing.ID {
		t.Fatalf("initial selectedSession = %v, want %v", mounted.selectedSession(), existing.ID)
	}
	enterMountedBotSlashNew(t, window, mounted)

	if mounted.selectedSession() != (protocol.SessionID{}) {
		t.Fatalf("after /new, selectedSession = %v, want empty draft", mounted.selectedSession())
	}
	if mounted.draft == nil {
		t.Fatal("after /new, expected a fresh draft conversation")
	}
	if got := mounted.runtime.App.Composer(mounted.draft.ID).Draft; got != "" {
		t.Fatalf("fresh draft text = %q, want empty", got)
	}
}

func TestMountedBotConversationSlashCompactStaysOnSession(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	existing := protocol.DefaultSession()
	existing.ID = protocol.SessionID{7}
	existing.Revision = 1
	existing.Activity.Title = "Active Bot history"
	snapshot.Sessions = []protocol.Session{existing}

	source := &conversationTestTransport{snapshot: snapshot}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), shell.Assembly{EnableProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })

	mounted := &windowDockedConversation{
		runtime: r,
		spec: view.ConversationSpec{
			Draft:             &view.ConversationDraft{},
			Match:             func(view.Session) bool { return true },
			HideNewSession:    true,
			HideHistory:       true,
			HideModeControls:  true,
			HideModelControls: true,
		},
	}
	defer mounted.close()

	window := mountRuntimeTest(t, runtimeTestDock(r, mounted.render), 720, 480, 1, "zh-CN", ui.TesterOptions{})
	window.Frame()
	window.Frame()

	if mounted.selectedSession() != existing.ID {
		t.Fatalf("initial selectedSession = %v, want %v", mounted.selectedSession(), existing.ID)
	}
	if err := window.Click(i18n.In("zh-CN", "composer")); err != nil {
		t.Fatal(err)
	}
	window.Type("/")
	window.Frame()
	var options []string
	for _, info := range window.AccessAll() {
		if info.Role == runtimeTestOption {
			options = append(options, info.Name)
		}
	}
	for _, forbidden := range []string{"/model", "/reasoning"} {
		for _, opt := range options {
			if opt == forbidden {
				t.Fatalf("Bot slash menu offered %q: %q", forbidden, options)
			}
		}
	}
	// Type "compact" and immediately press Enter before an intermediate frame updates st.at.
	window.Type("compact")
	window.Key(0, ui.KeyEnter)
	for range 4 {
		r.workers.Wait()
		window.Frame()
	}

	if mounted.selectedSession() != existing.ID || mounted.draft != nil {
		t.Fatalf("after /compact, Bot jumped to new session: selected=%v draft=%v", mounted.selectedSession(), mounted.draft)
	}
	source.mu.Lock()
	var compacts, submits int
	for _, req := range source.requests {
		switch req.Command.Kind {
		case "compact_context":
			compacts++
			payload := req.Command.Data.(protocol.CommandCompactContextPayload)
			if payload.Session != existing.ID {
				t.Fatalf("compact_context session = %v, want %v", payload.Session, existing.ID)
			}
		case "submit_turn":
			submits++
		}
	}
	source.mu.Unlock()
	if compacts != 1 || submits != 0 {
		t.Fatalf("after /compact: compact_context=%d submit_turn=%d, want 1 and 0", compacts, submits)
	}
}

func TestReplacementGroupDraftPreservesItsDirectoryTeam(t *testing.T) {
	session := protocol.DefaultSession()
	team := protocol.TeamID{8}
	session.Roles.Team = &protocol.TeamReference{ID: team}
	session.Association = &protocol.ConversationAssociation{Namespace: "sample", Kind: protocol.GroupChatAssociationKind, ID: team.String()}
	scope := replacementDraftScope(session)
	if scope.Team != team || scope.Association == nil || scope.Association.RequestedDirectory != "team" {
		t.Fatalf("directory group draft = %+v", scope)
	}
	session.Association.Members = &protocol.GroupChatMembers{}
	scope = replacementDraftScope(session)
	if scope.Team != (protocol.TeamID{}) || scope.Association == nil || scope.Association.RequestedDirectory != "" {
		t.Fatalf("custom group draft = %+v", scope)
	}
}

func TestPinnedMissingSessionRendersEditableDraft(t *testing.T) {
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	missing := protocol.SessionID{99}
	mounted := &windowDockedConversation{
		runtime: r,
		spec: view.ConversationSpec{
			Session: missing,
		},
	}
	defer mounted.close()

	window := mountRuntimeTest(t, runtimeTestDock(r, mounted.render), 520, 360, 1, "zh-CN", ui.TesterOptions{})
	window.Frame()
	window.Frame()

	if _, ok := window.AccessByRole(ui.RoleTextField, i18n.In("zh-CN", "composer")); !ok || mounted.draft == nil || mounted.selectedSession() != (protocol.SessionID{}) {
		t.Fatalf("missing session did not render a fresh editor: %q", window.Texts())
	}
	draft := mounted.draft
	r.App.Composer(draft.ID).Draft = "New work"
	notifyWindow(r.App)
	window.Frame()
	if mounted.target() != draft || r.App.Composer(draft.ID).Draft != "New work" {
		t.Fatal("the next frame replaced the unsent draft")
	}
}

func TestPinnedReplacementKeepsFirstAdmissionBeforeInventory(t *testing.T) {
	source := &conversationTestTransport{snapshot: conversationDefaultsSnapshot()}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), shell.Assembly{EnableProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })
	mounted := (&windowViewHost{runtime: r}).mountConversation(view.ConversationSpec{Session: protocol.SessionID{99}})
	t.Cleanup(mounted.Close)
	window := mountRuntimeTest(t, runtimeTestDock(r, mounted.RenderComposer), 640, 360, 1, "en", ui.TesterOptions{})
	window.Frame()
	if !mounted.FillPrompt("Start from the missing session") {
		t.Fatal("could not edit the replacement draft")
	}
	notifyWindow(r.App)
	window.Frame()
	click(t, window, ui.RoleButton, i18n.In("en", "send"))
	for range 6 {
		r.workers.Wait()
		window.Frame()
	}
	source.mu.Lock()
	saved := source.sessions[protocol.SessionID{9}]
	source.mu.Unlock()
	if saved.ID == (protocol.SessionID{}) {
		t.Fatal("first send did not create a session")
	}
	if exists, known := controller.SessionExists(saved.ID); !known || exists {
		t.Fatal("the fixture must withhold the first inventory update")
	}
	if mounted.SelectedSession() != saved.ID || len(r.pluginViews.drafts) != 0 {
		t.Fatalf("the missing inventory replaced the admitted session with a draft: selected=%s, drafts=%d", mounted.SelectedSession(), len(r.pluginViews.drafts))
	}
	if !mounted.FillPrompt("Continue") || r.App.Composer(saved.ID.String()).Draft != "Continue" {
		t.Fatal("the editor lost its admission while the inventory lagged")
	}
}

func TestWindowOpenDraftAtUsesOriginalNodeAndBranch(t *testing.T) {
	project, branch := protocol.ProjectID{3}, protocol.WorktreeID{4}
	source := func(node byte, path string) protocol.Snapshot {
		snap := protocol.DefaultSnapshot()
		snap.Node = protocol.NodeID{node}
		snap.Projects = []protocol.Project{{ID: project, Name: "Shared name", Path: path}}
		snap.Worktrees = []protocol.Worktree{{ID: branch, Project: &project, Path: path + "/topic"}}
		return snap
	}
	local, remote := source(1, "/local"), source(2, "/executor")
	r, services, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: local}}, nil)
	peer := r.newBinding(ownershipClient(t, remote))
	t.Cleanup(func() { _ = peer.Close() })
	r.bindings = map[string]*Runtime{remote.Node.String(): peer}
	r.project()
	localProject, _ := r.draftLocation(project, branch)
	if localProject == nil {
		t.Fatal("local project missing from the fixture")
	}
	existing := r.draftIn(localProject, local.Node.String())
	r.App.Composer(existing.ID).Draft = "Independent draft"
	window := mountRuntimeTest(t, func(c *ui.Context) {
		runtimeTestFrame(func() {
			r.drain(c)
		})
	}, 640, 480, 1, "", ui.TesterOptions{})
	services.OpenDraftAt(remote.Node, project, branch)
	window.Frame()
	draft := r.App.SelectedConversation()
	if draft == nil || !unsentDraft(draft) || draft.Node != remote.Node.String() {
		t.Fatalf("draft opened on the wrong Node: %+v", draft)
	}
	comp := r.App.Composer(draft.ID)
	if comp.Host != remote.Node.String() || comp.Project != project.String() || comp.Worktree != "/executor/topic" || comp.Draft != "" {
		t.Fatalf("draft resolved to %q %q %q, text %q", comp.Host, comp.Project, comp.Worktree, comp.Draft)
	}
	if r.App.Composer(existing.ID).Draft != "Independent draft" {
		t.Fatal("the new editor overwrote the independently owned draft")
	}
}

func TestSlashNewKeepsExecutorAndWorktree(t *testing.T) {
	local, remote := protocol.DefaultSnapshot(), protocol.DefaultSnapshot()
	local.Node, remote.Node = protocol.NodeID{1}, protocol.NodeID{2}
	project := protocol.Project{ID: protocol.NewProjectID(), Name: "Sample", Path: "/sample"}
	remote.Projects = []protocol.Project{project}
	main := protocol.Worktree{ID: protocol.NewWorktreeID(), Project: &project.ID, Path: "/sample", Main: true}
	topic := protocol.Worktree{ID: protocol.NewWorktreeID(), Project: &project.ID, Path: "/topic"}
	unassignedTree := protocol.Worktree{ID: protocol.NewWorktreeID(), Path: "/unassigned/session", Main: true}
	remote.Worktrees = []protocol.Worktree{main, topic, unassignedTree}
	projectSession, unassigned := protocol.DefaultSession(), protocol.DefaultSession()
	projectSession.ID, projectSession.Project, projectSession.Worktree = protocol.NewSessionID(), &project.ID, topic.ID
	unassigned.ID, unassigned.Worktree = protocol.NewSessionID(), unassignedTree.ID
	remote.Sessions = []protocol.Session{projectSession, unassigned}
	root := pluginViewFixture(t, &pluginViewTestNode{snapshot: local})
	bound := root.newBinding(ownershipClient(t, remote))
	t.Cleanup(func() { _ = bound.Close() })
	root.bindings = map[string]*Runtime{remote.Node.String(): bound}
	root.project()
	other := root.draftIn(nil, local.Node.String())
	root.App.Composer(other.ID).Draft = "Independent local draft"
	for _, session := range remote.Sessions {
		cv := root.App.Data.FindOn(remote.Node.String(), session.ID.String())
		if cv == nil {
			t.Fatal("remote session was not projected")
		}
		(&conversationActions{r: bound, cv: cv}).newSession()
		draft := root.App.SelectedConversation()
		if draft == nil || !unsentDraft(draft) || draft.Node != remote.Node.String() {
			t.Fatalf("wrong draft on /new: %+v", draft)
		}
		comp := root.App.Composer(draft.ID)
		if session.Project != nil && (comp.Project != project.ID.String() || comp.Worktree != topic.Path) {
			t.Fatalf("/new lost the branch: project=%q, worktree=%q", comp.Project, comp.Worktree)
		}
		if comp.Host != remote.Node.String() || comp.Draft != "" || session.Project == nil && (comp.Project != "" || comp.Worktree != "") {
			t.Fatalf("/new opened the wrong editor: host=%q, project=%q, worktree=%q, draft=%q", comp.Host, comp.Project, comp.Worktree, comp.Draft)
		}
		if session.Project == nil {
			if got := bound.draftWorktree(comp, nil); got != nil {
				t.Fatalf("draftWorktree(comp, nil) with empty worktree = %v, want nil", *got)
			}
			comp.Worktree = unassignedTree.Path
			if got := bound.draftWorktree(comp, nil); got != nil {
				t.Fatalf("draftWorktree(comp, nil) with stale unassigned path = %v, want nil", *got)
			}
			comp.Worktree = ""
		}
	}
	if root.App.Composer(other.ID).Draft != "Independent local draft" {
		t.Fatal("/new discarded the local draft")
	}
}

func TestComposerPlaceholderOverridesDefaultAndPerMount(t *testing.T) {
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
	r.App.ComposerPlaceholder = func(*ui.Context) string {
		return "Product default placeholder"
	}

	// Mount without its own placeholder inherits the product default.
	inherited := &windowDockedConversation{
		runtime: r,
		spec: view.ConversationSpec{
			Draft: &view.ConversationDraft{},
			Match: func(view.Session) bool { return true },
		},
	}
	defer inherited.close()
	w1 := mountRuntimeTest(t, runtimeTestDock(r, inherited.render), 640, 360, 1, "en", ui.TesterOptions{})
	w1.Frame()
	w1.Frame()
	box1, ok := w1.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
	if !ok {
		t.Fatalf("composer textbox not found: %v", w1.Texts())
	}
	if box1.Placeholder != "Product default placeholder" {
		t.Fatalf("inherited placeholder = %q, want %q", box1.Placeholder, "Product default placeholder")
	}

	// Mount with its own ComposerPlaceholder overrides the product default.
	custom := &windowDockedConversation{
		runtime: r,
		spec: view.ConversationSpec{
			Draft: &view.ConversationDraft{},
			Match: func(view.Session) bool { return true },
			ComposerPlaceholder: func(*ui.Context) string {
				return "Assign a task in Squad"
			},
		},
	}
	defer custom.close()
	w2 := mountRuntimeTest(t, runtimeTestDock(r, custom.render), 640, 360, 1, "en", ui.TesterOptions{})
	w2.Frame()
	w2.Frame()
	box2, ok := w2.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
	if !ok {
		t.Fatalf("custom composer textbox not found: %v", w2.Texts())
	}
	if box2.Placeholder != "Assign a task in Squad" {
		t.Fatalf("custom placeholder = %q, want %q", box2.Placeholder, "Assign a task in Squad")
	}

	// Mounted project execution session uses standard project composer placeholder
	// (not the Bot-oriented product default) and renders the project context bar.
	projID := protocol.NewProjectID()
	wtID := protocol.NewWorktreeID()
	sessID := protocol.NewSessionID()
	snap3 := protocol.DefaultSnapshot()
	snap3.Node = protocol.NodeID{1}
	snap3.Projects = []protocol.Project{{ID: projID, Name: "demo-repo"}}
	snap3.Worktrees = []protocol.Worktree{{ID: wtID, Project: &projID, Path: "/tmp/demo-repo", Main: true}}
	snap3.Sessions = []protocol.Session{{ID: sessID, Project: &projID, Worktree: wtID}}
	r3, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snap3}}, nil)
	r3.App.ComposerPlaceholder = func(*ui.Context) string {
		return "Ask a Bot or dispatch project tasks"
	}
	projMounted := &windowDockedConversation{
		runtime: r3,
		session: sessID,
		spec: view.ConversationSpec{
			Node:           snap3.Node,
			Session:        sessID,
			HideNewSession: true,
			HideHistory:    true,
		},
	}
	defer projMounted.close()
	w3 := mountRuntimeTest(t, runtimeTestDock(r3, projMounted.render), 640, 420, 1, "en", ui.TesterOptions{})
	w3.Frame()
	w3.Frame()
	box3, ok := w3.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
	if !ok {
		t.Fatalf("project session composer textbox not found: %v", w3.Texts())
	}
	if box3.Placeholder == "Ask a Bot or dispatch project tasks" {
		t.Fatalf("mounted project session leaked Bot placeholder: %q", box3.Placeholder)
	}
}

func TestMountedBotSlashNewResolvesUpdatedRoleModelAndActionableNotice(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	if len(snapshot.Providers) == 0 || len(snapshot.Providers[0].Models) == 0 {
		t.Fatal("conversationDefaultsSnapshot has no provider/model")
	}
	validProvider := snapshot.Providers[0].ID
	validModel := snapshot.Providers[0].Models[0].ID
	staleProvider := protocol.ProviderID{99}

	botID := protocol.RoleID{42}
	snapshot.Roles = []protocol.RoleProfile{{
		ID:       botID,
		Revision: 2,
		Key:      "qwen-bot",
		Name:     "千问",
		Model: &protocol.RoleModel{
			Provider: validProvider,
			Model:    validModel,
		},
	}}
	existing := protocol.DefaultSession()
	existing.ID = protocol.SessionID{17}
	existing.Revision = 1
	existing.Config.Provider = staleProvider
	existing.Config.Model = "deleted-old-model"
	snapshot.Sessions = []protocol.Session{existing}

	mounted := &windowDockedConversation{
		spec: view.ConversationSpec{
			Draft: &view.ConversationDraft{
				Role: botID,
			},
			Match:             func(view.Session) bool { return true },
			HideNewSession:    true,
			HideHistory:       true,
			HideModeControls:  true,
			HideModelControls: true,
		},
	}
	window := mountBotSlashNew(t, snapshot, mounted)
	r := mounted.runtime

	// Seed the existing session's composer with the deleted old model to
	// mirror changing a Bot's model before typing /new.
	oldComp := r.App.Composer(existing.ID.String())
	oldComp.Model = modelKey(staleProvider, "deleted-old-model")
	enterMountedBotSlashNew(t, window, mounted)

	if mounted.draft == nil {
		t.Fatal("after /new, expected a fresh draft")
	}
	if window.HasText(i18n.In("zh-CN", "composer_notice_select_model")) {
		t.Fatalf("after /new on Bot with valid updated model, unexpectedly showed missing-model notice: %v", window.Texts())
	}
	freshComp := r.App.Composer(mounted.draft.ID)
	wantModel := modelKey(validProvider, validModel)
	if freshComp.Model != wantModel {
		t.Fatalf("fresh Bot draft model = %q, want %q", freshComp.Model, wantModel)
	}

	// Now verify that when a Bot genuinely points to a missing/deleted model
	// and HideModelControls is true, the Select Model notice action opens the
	// Bot editor instead of the hidden inline model picker.
	brokenSnap := conversationDefaultsSnapshot()
	brokenSnap.Roles = []protocol.RoleProfile{{
		ID:       botID,
		Revision: 3,
		Key:      "qwen-bot",
		Name:     "千问",
		Model: &protocol.RoleModel{
			Provider: staleProvider,
			Model:    "deleted-old-model",
		},
	}}
	source2 := &conversationTestTransport{snapshot: brokenSnap}
	controller2 := client.New(source2)
	if err := controller2.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller2.Close() })
	assembly2 := shell.Assemble(teamsdesktop.Register)
	assembly2.EnableProjects = true
	r2, err := NewWithAssembly(t.Context(), controller2, preferences.Open(filepath.Join(t.TempDir(), "prefs2.json")), assembly2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r2.workers.Wait(); _ = r2.Close() })

	mounted2 := &windowDockedConversation{
		runtime: r2,
		spec: view.ConversationSpec{
			Draft: &view.ConversationDraft{
				Role: botID,
			},
			Match:             func(view.Session) bool { return true },
			HideNewSession:    true,
			HideHistory:       true,
			HideModeControls:  true,
			HideModelControls: true,
		},
	}
	defer mounted2.close()

	w2 := mountRuntimeTest(t, runtimeTestDock(r2, mounted2.render), 720, 480, 1, "zh-CN", ui.TesterOptions{})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r2.workers.Wait()
		w2.Frame()
		if w2.HasText(i18n.In("zh-CN", "composer_select_model")) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if w2.HasText(i18n.In("zh-CN", "composer_notice_select_model")) || !w2.HasText(i18n.In("zh-CN", "composer_select_model")) {
		t.Fatalf("expected only an inline model action for Bot with deleted model (connected=%v ready=%v models=%d): %v", r2.controller.Connected(), r2.modelProjection.ready, len(r2.models()), w2.Texts())
	}
	if err := w2.Click(i18n.In("zh-CN", "composer_select_model")); err != nil {
		t.Fatalf("click select model notice button: %v", err)
	}
	w2.Frame()
	w2.Frame()
	if r2.App.Settings.Floating == nil || !r2.App.Settings.Floating.Current() {
		t.Fatalf("clicking Select Model on hidden-picker Bot notice did not open floating Bot editor: floating=%+v", r2.App.Settings.Floating)
	}
}

func TestMountedBotComposerModelSelectionSyncsToRoleProfile(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	if len(snapshot.Providers) < 2 || len(snapshot.Providers[0].Models) == 0 || len(snapshot.Providers[1].Models) == 0 {
		t.Fatal("conversationDefaultsSnapshot needs at least 2 providers with models")
	}
	firstProv := snapshot.Providers[0]
	secondProv := snapshot.Providers[1]
	firstModel := firstProv.Models[0].ID
	secondModel := secondProv.Models[0].ID

	botID := protocol.RoleID{77}
	snapshot.Roles = []protocol.RoleProfile{{
		ID:       botID,
		Revision: 3,
		Key:      "coder-bot",
		Name:     "Coder",
		Model: &protocol.RoleModel{
			Provider: firstProv.ID,
			Model:    firstModel,
		},
	}}

	source := &conversationTestTransport{snapshot: snapshot}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), shell.Assembly{EnableProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })

	mounted := &windowDockedConversation{
		runtime: r,
		spec: view.ConversationSpec{
			Draft: &view.ConversationDraft{
				Role: botID,
			},
			Match:             func(view.Session) bool { return false },
			HideModeControls:  true,
			HideModelControls: false,
		},
	}
	defer mounted.close()

	w := mountRuntimeTest(t, runtimeTestDock(r, mounted.render), 720, 480, 1, "en", ui.TesterOptions{})
	w.Frame()
	w.Frame()

	if mounted.draft == nil {
		t.Fatal("expected mounted Bot draft")
	}
	comp := r.App.Composer(mounted.draft.ID)
	choice := comp.MemberModels[botID.String()]
	if choice == nil || choice.Model != modelKey(firstProv.ID, firstModel) {
		t.Fatalf("initial Bot MemberModel = %+v, want %q", choice, modelKey(firstProv.ID, firstModel))
	}

	// Simulate picking the second provider's model via SaveRoleModel (the exact callback used by composer.State.pick).
	r.saveRoleModel(botID.String(), &composer.MemberModel{
		Overridden: true,
		Model:      modelKey(secondProv.ID, secondModel),
	})
	r.workers.Wait()
	w.Frame()

	var savedPutRole *protocol.CommandPutRolePayload
	source.mu.Lock()
	for _, req := range source.requests {
		if req.Command.Kind == "put_role" {
			if p, ok := req.Command.Data.(protocol.CommandPutRolePayload); ok {
				cp := p
				savedPutRole = &cp
			}
		}
	}
	source.mu.Unlock()
	if savedPutRole == nil {
		t.Fatal("selecting a model in Bot chat did not send put_role")
	}
	if savedPutRole.Role.ID != botID || savedPutRole.Role.Model == nil ||
		savedPutRole.Role.Model.Provider != secondProv.ID || savedPutRole.Role.Model.Model != secondModel {
		t.Fatalf("put_role payload = %+v, want provider=%s model=%s", savedPutRole.Role.Model, secondProv.ID, secondModel)
	}
}

func TestMountedBotFirstModelFromDraft(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	snapshot.Providers = snapshot.Providers[:1]
	provider := snapshot.Providers[0]
	botID := protocol.RoleID{79}
	snapshot.Roles = []protocol.RoleProfile{{ID: botID, Revision: 2, Key: "assistant", Name: "Assistant"}}
	f := selectionWindowWithAssembly(t, snapshot, shell.Assembly{EnableProjects: true})
	r := f.r
	mounted := &windowDockedConversation{runtime: r, spec: view.ConversationSpec{
		Draft:            &view.ConversationDraft{Role: botID},
		Match:            func(view.Session) bool { return false },
		HideModeControls: true,
		CanSend:          func() bool { return false },
	}}
	defer mounted.close()
	// The shell still owns the visible conversation while the Bot dock
	// delivers its draft. Releasing its command watch on each delivery
	// would wake the shell, subscribe again and feed the same cycle.
	existing := snapshot.Sessions[0].ID
	if _, ok := r.commands.releases[existing]; !ok {
		t.Fatal("missing initial command watch")
	}
	w := mountRuntimeTest(t, runtimeTestDock(r, mounted.render), 1080, 780, 1, "en", ui.TesterOptions{})
	w.Frame()
	w.Frame()
	const draft = "Keep this draft"
	if !mounted.fillPrompt(draft) {
		t.Fatal("cannot fill Bot draft")
	}
	notifyWindow(r.App)
	w.Frame()
	click(t, w, ui.RoleButton, i18n.In("en", "composer_select_model"))
	w.Frame()
	w.Advance(time.Second)
	w.Frame()
	if !w.HasText(provider.DefaultModel) {
		t.Fatalf("model list did not open: %q", w.Texts())
	}
	click(t, w, runtimeTestOption, provider.DefaultModel)
	r.workers.Wait()
	w.Frame()
	if _, ok := r.commands.releases[existing]; !ok {
		t.Error("Bot dock released the shell's command watch")
	}
	for _, rec := range w.Remakes() {
		if rec.Remade() && rec.Runs > 12 {
			t.Fatalf("%s ran %d times in frame %d, rebuilding %d nodes", rec.At, rec.Runs, rec.Frame, rec.Made)
		}
	}
	comp := r.App.Composer(mounted.draft.ID)
	if choice := comp.MemberModels[botID.String()]; choice == nil || choice.Model != modelKey(provider.ID, provider.DefaultModel) || comp.Draft != draft {
		t.Fatalf("unexpected choice %v or draft %q", choice, comp.Draft)
	}
	f.source.mu.Lock()
	defer f.source.mu.Unlock()
	for _, req := range f.source.requests {
		if data, ok := req.Command.Data.(protocol.CommandPutRolePayload); ok && data.Role.ID == botID &&
			data.Role.Model != nil && data.Role.Model.Provider == provider.ID && data.Role.Model.Model == provider.DefaultModel {
			return
		}
	}
	t.Fatal("the chosen model was not sent for the selected Bot")
}
