package node

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestModuleWorkspaceRequestRecovery(t *testing.T) {
	n := serviceTestNode(t, moduleapi.Assembly{})
	h := nodeModuleHost{node: n}
	owner, err := h.CurrentUser(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx := store.WithUser(t.Context(), owner)
	root := t.TempDir()
	project := commandFixture(t, n, protocol.Command{Kind: "register_project", Data: protocol.CommandRegisterProjectPayload{Name: "Fixture", Path: root}}).Data.(protocol.Project)
	main, err := h.MainWorktreeID(ctx, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	cmd := func(path string) protocol.Command {
		return protocol.Command{Kind: "create_directory", Data: &protocol.CommandCreateDirectoryPayload{Worktree: main, Path: path}}
	}
	request := protocol.NewRequest(n.ID(), cmd("reviewed"))
	if out, err := h.InspectWorkspaceRequest(ctx, request); err != nil || out.Kind != "not_admitted" {
		t.Fatalf("before dispatch = %+v, %v", out, err)
	}
	if _, err := h.RunWorkspaceRequest(ctx, request); err != nil {
		t.Fatal(err)
	}
	if out, err := h.InspectWorkspaceRequest(ctx, request); err != nil || out.Kind != "completed" {
		t.Fatalf("completed = %+v, %v", out, err)
	}
	path := filepath.Join(root, "reviewed")
	if err := os.Rename(path, filepath.Join(root, "preserved")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.RunWorkspaceRequest(ctx, request); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replay applied the effect again: %v", err)
	}
	changed := request
	changed.Command = cmd("different")
	if _, err := h.InspectWorkspaceRequest(ctx, changed); err == nil {
		t.Fatal("inspection accepted another command under the same ID")
	}
	if _, err := h.RunWorkspaceRequest(ctx, changed); err == nil {
		t.Fatal("replay accepted another command under the same ID")
	}
	other := store.WithCapturedUser(ctx, protocol.NewUserID())
	if _, err := h.RunWorkspaceRequest(other, request); err == nil {
		t.Fatal("captured actor ran a workspace request as the owner")
	}
	if _, err := h.InspectWorkspaceRequest(other, request); err == nil {
		t.Fatal("captured actor inspected the owner's receipt")
	}
	unsupported := protocol.NewRequest(n.ID(), protocol.Command{Kind: "merge_git_branch", Data: &protocol.CommandMergeGitBranchPayload{Worktree: main}})
	if _, err := h.RunWorkspaceRequest(ctx, unsupported); err == nil {
		t.Fatal("unregistered workspace module admitted a request")
	}
}
