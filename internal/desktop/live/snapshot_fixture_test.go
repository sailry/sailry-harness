package live

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/testassembly"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type terminalTabsTestNode struct {
	pluginViewTestNode
	mu       sync.Mutex
	commands []protocol.Command
	respond  func(protocol.Request) link.Response
}

func (source *terminalTabsTestNode) Dispatch(_ context.Context, _ protocol.NodeID, request protocol.Request) (link.Admission, error) {
	source.mu.Lock()
	source.commands = append(source.commands, request.Command)
	source.mu.Unlock()
	completion := make(chan link.Response, 1)
	completion <- source.respond(request)
	return link.Admission{Receipt: protocol.Receipt{ID: request.ID}, Completion: completion}, nil
}

func (source *terminalTabsTestNode) sent(kind string) []protocol.Command {
	source.mu.Lock()
	defer source.mu.Unlock()
	var commands []protocol.Command
	for _, command := range source.commands {
		if command.Kind == kind {
			commands = append(commands, command)
		}
	}
	return commands
}

func snapshotFixture(t *testing.T, snapshot protocol.Snapshot, modules ...shell.Module) (*Runtime, *terminalTabsTestNode) {
	t.Helper()
	source := &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot, updates: make(chan protocol.Update)}}
	source.respond = func(request protocol.Request) link.Response {
		return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "fixture command is unavailable"}}
	}
	ctx, cancel := context.WithCancel(t.Context())
	controller := client.New(link.NewLocal(snapshot.Node, snapshot.Node, source))
	if err := controller.Start(ctx); err != nil {
		cancel()
		t.Fatal(err)
	}
	root := &Runtime{
		ctx: ctx, cancel: cancel, controller: controller, packages: newPackageState(),
		busy: map[string]bool{}, uncertain: map[string]protocol.Request{},
		App:         shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, shell.Assemble(modules...)),
		Preferences: preferences.Open(filepath.Join(t.TempDir(), "preferences.json")),
	}
	t.Cleanup(func() {
		cancel()
		root.workers.Wait()
		root.observers.Wait()
		_ = controller.Close()
	})
	synctest.Wait()
	if !controller.Connected() {
		t.Fatal("fixture Node did not deliver its snapshot")
	}
	return root, source
}

func terminalTabsFixture(t *testing.T, terminals ...protocol.TerminalInfo) (*Runtime, *terminalTabsTestNode) {
	t.Helper()
	project := protocol.DefaultProject()
	project.ID, project.Name, project.Path = protocol.ProjectID{1}, "Terminal project", "/fixture"
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Projects = protocol.NodeID{1}, []protocol.Project{project}
	snapshot.Worktrees = []protocol.Worktree{{ID: protocol.WorktreeID{1}, Project: &project.ID, Path: project.Path, Main: true}}
	snapshot.Terminals = terminals
	root, source := snapshotFixture(t, snapshot)
	root.App = shell.NewLiveWithAssembly(root.App.Data, testassembly.Full())
	root.App.Sidebar.Actions = &sidebar.Actions{}
	return root, source
}
