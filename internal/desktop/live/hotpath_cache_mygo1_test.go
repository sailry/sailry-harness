//go:build mygo1

package live

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestComposerCatalogAndContextMeterSurviveActivityUpdatesAndRelease(t *testing.T) {
	node, project, worktree, provider := protocol.NodeID{1}, protocol.ProjectID{2}, protocol.WorktreeID{3}, protocol.ProviderID{4}
	shown, other := protocol.SessionID{5}, protocol.SessionID{6}
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model, config.Mode, config.Permission = provider, "sonnet", "code", "ask"
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = node
	snapshot.Projects = []protocol.Project{{ID: project, Name: "Workspace", Path: "/fixture/project"}}
	snapshot.Worktrees = []protocol.Worktree{{ID: worktree, Project: &project, Path: "/fixture/worktree", Main: true}}
	snapshot.Providers = []protocol.ConversationProvider{{ID: provider, Revision: 7, Enabled: true, Name: "Provider", Api: "responses", Authentication: "api_key", Models: []protocol.ConversationModel{{ID: "sonnet", Context: 200_000, DefaultEffort: protocol.Effort{Kind: "default"}}}}}
	snapshot.Sessions = []protocol.Session{
		{ID: shown, Revision: 1, Worktree: worktree, Project: &project, Config: config, Roles: protocol.DefaultRoleSnapshot()},
		{ID: other, Revision: 1, Worktree: worktree, Project: &project, Config: config, Roles: protocol.DefaultRoleSnapshot()},
	}
	snapshot.Sessions[1].Activity.Title = "Sibling session"

	stats := meterStatistics()
	stats.Observations.Tools[mcp.Alias("github", "github", "actions_list")] = 4

	transport := &conversationTestTransport{snapshot: snapshot}
	transport.handle = func(request protocol.Request) (link.Response, bool) {
		switch request.Command.Kind {
		case "read_resource_catalog":
			source := protocol.ResourceSource{Node: node, Route: protocol.RouteKey{Entry: node, Target: node}, Projects: snapshot.Projects, Worktrees: snapshot.Worktrees}
			return link.Response{Output: protocol.Output{Kind: "resource_catalog", Data: protocol.ResourceCatalog{Entry: node, Sources: []protocol.ResourceSource{source}}}}, true
		default:
			return link.Response{}, false
		}
	}
	transport.conversation = protocol.DefaultConversationSnapshot()
	transport.conversation.Node = node
	transport.conversation.Page.Session, transport.conversation.Page.Revision = shown, 1
	transport.conversation.Statistics = stats

	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "preferences.json")), shell.Assembly{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	cv := &viewmodel.Conversation{Node: node.String(), ID: shown.String()}
	comp := r.App.Composer(cv.ID)
	wake := make(chan struct{}, 1)
	r.SetInvalidate(func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	})
	var ctx *composer.Context
	render := ui.NewSignal(true)
	tester := uitest.New(func(c *ui.Context) {
		// Retain the same registry as the mounted composer controls. A lookup
		// alone lets afterFrame retire it and enqueue a new sync every tick.
		ui.DynamicOn(render.Get, func(visible bool) {
			if visible {
				r.holdPluginRegistry(r.pluginRegistry(composerPluginScope(r, cv, comp), cv.ID))
			}
		})
		ui.OnFrame(func(ui.Frame) bool {
			r.drain(c)
			if render.Peek() {
				ctx, _ = r.conversation(c, cv, comp)
			}
			r.afterFrame()
			return true
		})
	}, 640, 400, 1, "en", ui.TesterOptions{})
	t.Cleanup(tester.Close)

	deadline := time.After(2 * time.Second)
	for {
		tester.Frame()
		r.workers.Wait()
		r.mu.Lock()
		pending := len(r.queue) > 0 || r.dirty
		r.mu.Unlock()
		workspace := r.workspace.projects[worktree]
		workspaceReady := r.resourceCatalog != nil && workspace != nil && workspace.owner.ID == worktree
		connected := r.conversationCache[shown].state.Connected
		if workspaceReady && connected && !pending && comp.Indicator != nil {
			break
		}
		select {
		case <-wake:
		case <-deadline:
			t.Fatalf("composer did not settle: workspaceReady=%v connected=%v pending=%v indicator=%v", workspaceReady, connected, pending, comp.Indicator != nil)
		}
	}

	catalog := r.composerCatalogs[cv.ID]
	modelsPtr := &catalog.models[0]
	refsPtr := &catalog.references[0]
	indicatorPtr := reflect.ValueOf(comp.Indicator).Pointer()

	// Unrelated delivered ticks and session revision/activity bumps must not
	// rebuild composer models, references, or context meter stats.
	for i := range 5 {
		r.delivered++
		transport.mu.Lock()
		transport.snapshot.Cursor++
		transport.snapshot.Sessions[0].Revision++
		transport.snapshot.Sessions[0].Activity.Queued = uint32(i + 1)
		transport.snapshot.Sessions[0].Activity.Attention.Revision++
		transport.mu.Unlock()
		if err := controller.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		r.workers.Wait()
		if &catalog.models[0] != modelsPtr {
			t.Fatalf("iteration %d: unrelated session activity rebuilt composer models", i)
		}
		if &catalog.references[0] != refsPtr {
			t.Fatalf("iteration %d: unrelated session activity rebuilt composer references", i)
		}
		if reflect.ValueOf(comp.Indicator).Pointer() != indicatorPtr {
			t.Fatalf("iteration %d: unrelated session activity rebuilt context meter indicator", i)
		}
		_ = ctx
	}

	// Renaming a sibling session changes references and must rebuild them.
	transport.mu.Lock()
	transport.snapshot.Cursor++
	transport.snapshot.Sessions[1].Activity.Title = "Renamed sibling"
	transport.mu.Unlock()
	if err := controller.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if &catalog.references[0] == refsPtr {
		t.Fatal("renaming sibling session kept stale composer references")
	}
	foundRenamed := false
	for _, page := range ctx.References {
		for _, child := range page.Children {
			if child.ID == other.String() && child.Label == "Renamed sibling" {
				foundRenamed = true
			}
		}
	}
	if !foundRenamed {
		t.Fatalf("renamed sibling session not projected into references: %+v", ctx.References)
	}

	// Leaving the conversation releases the per-conversation catalog and meter cache.
	render.Set(false)
	tester.Frame()
	if len(r.composerCatalogs) != 0 {
		t.Fatalf("unmounted conversation retained %d composer catalogs", len(r.composerCatalogs))
	}
}

func TestSavePreferencesAndPrunePinsSteadyState(t *testing.T) {
	node := protocol.NodeID{1}
	aliveSession, archivedSession := protocol.SessionID{10}, protocol.SessionID{11}
	aliveTerm, closedTerm := protocol.TerminalID{20}, protocol.TerminalID{21}

	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = node
	snapshot.Sessions = []protocol.Session{
		{ID: aliveSession, Revision: 1, Roles: protocol.DefaultRoleSnapshot()},
		{ID: archivedSession, Revision: 1, Archived: true, Roles: protocol.DefaultRoleSnapshot()},
	}
	snapshot.Terminals = []protocol.TerminalInfo{
		{ID: aliveTerm, Status: protocol.TerminalStatus{Kind: "running"}},
		{ID: closedTerm, Status: protocol.TerminalStatus{Kind: "closed"}},
	}

	transport := &conversationTestTransport{snapshot: snapshot}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	store := preferences.Open(filepath.Join(t.TempDir(), "preferences.json"))
	r, err := NewWithAssembly(t.Context(), controller, store, shell.Assembly{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// Warm up savePreferences, then verify unchanged frames allocate zero.
	r.savePreferences()
	r.workers.Wait()
	if allocs := testing.AllocsPerRun(50, func() {
		r.savePreferences()
	}); allocs != 0 {
		t.Fatalf("steady-state savePreferences allocs = %v, want 0", allocs)
	}

	// Feature preference and shortcut mutations must still be observed and saved.
	r.App.SetFeaturePreferences([]string{"page:conversation"}, map[string]bool{"page:files": false})
	r.savePreferences()
	r.workers.Wait()
	if r.Preferences.Data.FeaturePins == nil || (*r.Preferences.Data.FeaturePins)["page:files"] {
		t.Fatalf("feature pin edit was not captured: %+v", r.Preferences.Data.FeaturePins)
	}

	r.App.Settings.Keys.SetOverrides(map[string]string{"app.search": "secondary-p"})
	r.savePreferences()
	r.workers.Wait()
	if r.Preferences.Data.Shortcuts == nil || (*r.Preferences.Data.Shortcuts)["app.search"] != "secondary-p" {
		t.Fatalf("shortcut edit was not captured: %+v", r.Preferences.Data.Shortcuts)
	}

	// prunePins with empty pins allocates zero.
	if allocs := testing.AllocsPerRun(50, func() {
		r.prunePins(snapshot)
	}); allocs != 0 {
		t.Fatalf("empty prunePins allocs = %v, want 0", allocs)
	}

	// prunePins keeps active sessions/terminals and removes archived/closed ones.
	otherNode := protocol.NodeID{99}
	pins := map[string]preferences.Pin{
		preferences.PinKey(node, aliveSession.String()):           {Pinned: true},
		preferences.PinKey(node, archivedSession.String()):        {Pinned: true},
		preferences.PinKey(node, "terminal/"+aliveTerm.String()):  {Pinned: true},
		preferences.PinKey(node, "terminal/"+closedTerm.String()): {Pinned: true},
		preferences.PinKey(otherNode, archivedSession.String()):   {Pinned: true},
	}
	r.Preferences.Data.Pins = &pins
	r.prunePins(snapshot)
	if !pins[preferences.PinKey(node, aliveSession.String())].Pinned {
		t.Fatal("prunePins dropped active session pin")
	}
	if _, ok := pins[preferences.PinKey(node, archivedSession.String())]; ok {
		t.Fatal("prunePins kept archived session pin")
	}
	if !pins[preferences.PinKey(node, "terminal/"+aliveTerm.String())].Pinned {
		t.Fatal("prunePins dropped active terminal pin")
	}
	if _, ok := pins[preferences.PinKey(node, "terminal/"+closedTerm.String())]; ok {
		t.Fatal("prunePins kept closed terminal pin")
	}
	if !pins[preferences.PinKey(otherNode, archivedSession.String())].Pinned {
		t.Fatal("prunePins modified another node's pin")
	}
}
