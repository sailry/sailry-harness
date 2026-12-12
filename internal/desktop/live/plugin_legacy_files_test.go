package live

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDismissedTransferResumesWhenDecisionRequired(t *testing.T) {
	snap := protocol.DefaultSnapshot()
	snap.Node = protocol.NodeID{1}
	tree := protocol.Worktree{ID: protocol.WorktreeID{2}, Path: "/project", Main: true}
	root := pluginViewFixture(t, &pluginViewTestNode{snapshot: snap})
	pr := &workspaceProject{owner: tree, runtime: root, panel: &panel.Project{}}
	root.workspace = &workspaceState{selected: tree.ID, projects: map[protocol.WorktreeID]*workspaceProject{tree.ID: pr}}
	info := protocol.DefaultPluginInfo()
	info.Summary.Name, info.Summary.Digest, info.Summary.Enabled = "fixture", strings.Repeat("a", 64), true
	info.Extension = new(protocol.DefaultPluginExtension())
	info.Extension.Actions = []protocol.PluginAction{protocol.PluginActionReadFiles, protocol.PluginActionWriteFiles}
	root.packages.infos[info.Summary.Name] = info
	scope := protocol.DefaultPluginContext()
	scope.Package, scope.Surface.Kind, scope.Worktree = packageReference(info.Summary), "workspace", &tree.ID
	native := plugins.NewNativeBinding(root.ctx)
	native.Operations = map[string]plugins.HostOperation{}
	native.Post = func(f func(*ui.Context)) bool { f(nil); return true }
	state := &pluginNativeState{runtime: root, scope: scope, native: &native}
	workspace := &legacyFileWorkspace{}
	host := &legacyFileHost{state: state, project: pr, worktree: tree.ID, workspace: workspace}
	host.transferOperations()
	action := func(job *legacyTransfer, kind string) error {
		id, _ := json.Marshal(job.value.ID)
		arg, _ := json.Marshal(map[string]string{"kind": kind})
		_, err := native.Operations["sailry/file-transfers.transferAction"](root.ctx, []json.RawMessage{id, arg})
		return err
	}

	job, err := host.newTransfer("upload", "from", "to", "local")
	if err != nil {
		t.Fatal(err)
	}
	job.stage("preparing", nil)
	if err := action(job, "dismiss"); err != nil || !job.hidden {
		t.Fatalf("dismiss preparing: %v", err)
	}
	observed := "existing"
	host.transferIOResult(job, pluginNativeFault(protocol.ErrorCodeRevisionConflict, "conflict"), &observed)
	if job.hidden || !job.value.CanReplace || !job.value.CanCancel {
		t.Fatalf("hidden upload conflict: %+v", job.value)
	}
	if err := action(job, "cancel"); err != nil {
		t.Fatalf("cancel after conflict: %v", err)
	}

	job, err = host.newTransfer("move", "from", "to", "")
	if err != nil {
		t.Fatal(err)
	}
	job.request = &protocol.Request{}
	job.stage("publishing", nil)
	if err := action(job, "dismiss"); err != nil {
		t.Fatal(err)
	}
	job.stage("uncertain", resourceOfflineFault())
	if job.hidden || !job.value.CanCheck {
		t.Fatal("the transfer cannot be checked")
	}
	if err := action(job, "dismiss"); err == nil || job.hidden {
		t.Fatalf("dismissed unresolved transfer: %v", err)
	}
}

func TestLegacyFileFeedFirstPublication(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		host := &legacyFileHost{workspace: &legacyFileWorkspace{}}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		got := make(chan json.RawMessage, 1)
		go func() {
			body, _ := host.transfers.next(ctx, []json.RawMessage{json.RawMessage("\"0\"")})
			got <- body
		}()
		synctest.Wait()
		host.publishTransfers()
		synctest.Wait()
		select {
		case body := <-got:
			var result struct{ Cursor string }
			if json.Unmarshal(body, &result) != nil || result.Cursor != "1" {
				t.Fatalf("first publication: %s", body)
			}
		default:
			t.Fatal("no notification on first publication")
		}
	})
}
