package api

import (
	"context"
	"path/filepath"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type DatabaseOperation = contract.DatabaseOperation

type WorkspaceExtension = moduleapi.WorkspaceExtension

// IsLocalProcessOwner reports whether the verified execution principal owns
// this Node. A retained operation keeps the identity under which it was admitted.
func IsLocalProcessOwner(ctx context.Context) bool {
	user, ok := admission.UserFromContext(ctx)
	if !ok || !user.Local || user.State != "active" {
		return false
	}
	captured, present := admission.CapturedUserFromContext(ctx)
	return !present || captured == user.ID
}

type ProcessCredential = moduleapi.ProcessCredential
type ProcessCommandBinding = process.CommandBinding
type ProcessCredentialLookup = moduleapi.ProcessCredentialLookup
type GitOptions = moduleapi.GitOptions
type GitRunner = moduleapi.GitRunner
type GitCommandResult = moduleapi.GitCommandResult
type WorkspaceOptions = moduleapi.WorkspaceOptions
type WorkspaceRuntime = moduleapi.WorkspaceRuntime
type WorkspaceBinder = moduleapi.WorkspaceBinder
type WorkspaceFactory[T any] = moduleapi.WorkspaceFactory[T]
type WorkspaceBindings = moduleapi.WorkspaceBindings
type PreparedWorktree = moduleapi.PreparedWorktree
type WorkspaceCommand = moduleapi.WorkspaceCommand
type WorkspaceLock = moduleapi.WorkspaceLock
type WorkspaceCommandScope = moduleapi.WorkspaceCommandScope
type ProjectWorktree = contract.ProjectWorktree
type ProjectSourcePreparer = moduleapi.ProjectSourcePreparer
type RepositoryWatch = moduleapi.RepositoryWatch
type RepositoryWatchFilter = moduleapi.RepositoryWatchFilter

const (
	WorkspaceLockEffect = moduleapi.WorkspaceLockEffect
	WorkspaceLockLocal  = moduleapi.WorkspaceLockLocal
	WorkspaceLockChange = moduleapi.WorkspaceLockChange
)

func WorkspaceDirectory(path string) (string, error) { return contract.WorkspaceDirectory(path) }

func VerifyWorktreeMembership(ctx context.Context, root, path string) error {
	return core.VerifyWorktreeMembership(ctx, root, path)
}

func ManagedWorktreePath(projectRoot string, id protocol.WorktreeID) string {
	return filepath.Join(core.Worktrees(projectRoot), id.String())
}

// AuthorizeCommand runs canonical Node authorization for an unwrapped module
// command inside a ProfileModuleService Call handler.
func AuthorizeCommand(ctx context.Context, host Host, caller protocol.NodeID, request protocol.Request) error {
	return moduleapi.AuthorizeCommand(ctx, host, caller, request)
}
