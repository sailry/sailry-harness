package node

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) prepare(ctx context.Context, command protocol.Command) (store.PreparedPaths, error) {
	if err := node.checkCommandModule(command); err != nil {
		return store.PreparedPaths{}, err
	}
	if draft, ok := command.Data.(*protocol.ProjectsDraft); ok && command.Kind == "create_project" && draft.Source.Kind != "local" {
		if node.projectRoot != "" {
			return store.PreparedPaths{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "only local projects are allowed in this workspace"}
		}
		if err := store.ValidateProjectDraft(*draft); err != nil {
			return store.PreparedPaths{}, err
		}
		canonical, err := node.workspace.ProjectSources[draft.Source.Kind](ctx, draft.Path, draft.Source)
		return store.PreparedPaths{Path: canonical}, err
	}
	prepared, err := store.PreparePaths(command)
	if err == nil && prepared.Path != "" {
		prepared.Path, err = node.boundedProjectPath(prepared.Path)
	}
	return prepared, err
}

// Re-resolve even an unchanged stored path: a previously valid directory may
// now be a symbolic link outside the demo's project tree.
func (node *Node) boundedProjectPath(path string) (string, error) {
	if node.projectRoot == "" {
		return path, nil
	}
	canonical, err := store.WorkspaceDirectory(path)
	if err != nil {
		return "", err
	}
	if !withinWorkspace(canonical, node.projectRoot) {
		return "", &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "project directory is outside this workspace"}
	}
	return canonical, nil
}

func (node *Node) boundedProjectFile(path string) (string, error) {
	if node.projectRoot == "" {
		return path, nil
	}
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return "", &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "path is outside this workspace"}
	}
	if canonical, err := filepath.EvalSymlinks(clean); err == nil {
		if !withinWorkspace(canonical, node.projectRoot) {
			return "", &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "path is outside this workspace"}
		}
		return canonical, nil
	}
	if _, err := os.Readlink(clean); err == nil {
		return "", &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "path is outside this workspace"}
	}
	if _, err := node.boundedProjectPath(filepath.Dir(clean)); err != nil {
		return "", err
	}
	return clean, nil
}

func (node *Node) checkProjectWorktreeRoots(ctx context.Context, command protocol.Command, prepared store.PreparedPaths) error {
	input, ok := command.Data.(*protocol.CommandUpdateProjectPayload)
	if !ok || prepared.Path == input.Expected.Path {
		return nil
	}
	var trees []protocol.Worktree
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		trees, err = store.ReadWorktrees(ctx, db)
		return err
	})
	if err != nil {
		return err
	}
	// Moving a project must keep its existing linked worktrees attached to
	// the same repository, including profiles reopened without workspace modules.
	for _, tree := range trees {
		if tree.Project != nil && *tree.Project == input.Expected.ID && !tree.Main {
			if err := core.VerifyWorktreeMembership(ctx, prepared.Path, tree.Path); err != nil {
				return err
			}
		}
	}
	return nil
}
