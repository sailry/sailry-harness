package moduleapi

import (
	"context"

	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type WorkspaceLock uint8

const (
	// WorkspaceLockEffect holds the resolved roots to durable completion.
	WorkspaceLockEffect WorkspaceLock = iota
	// WorkspaceLockLocal leaves locking of individual effect phases to the service.
	WorkspaceLockLocal
	// WorkspaceLockChange holds the roots and advances the registration revision on release.
	WorkspaceLockChange
)

// WorkspaceCommand runs inside the same authorization, root resolution and
// durable completion path as core workspace operations.
type WorkspaceCommand struct {
	Lock WorkspaceLock
	// ProjectRoot selects the project's main workspace for commands addressed
	// to a project rather than a worktree.
	ProjectRoot func(protocol.Command) protocol.ProjectID
	Run         func(context.Context, WorkspaceCommandScope, protocol.Command) (protocol.Output, error)
}

type WorkspaceCommandScope interface {
	Root() string
	ProtectEntry(path string) error
	Changed()
	CaptureWorktree(protocol.WorktreeID) (contract.ProjectWorktree, error)
	RegisterWorktree(value protocol.Worktree, adopt bool) (protocol.Output, error)
	RemoveWorktree(id protocol.WorktreeID, remove func(path string) error) (protocol.Output, error)
}

type ProjectSourcePreparer func(context.Context, string, protocol.ProjectsSource) (string, error)

type RepositoryWatchFilter interface {
	Changed([]string) bool
	ReferencesChanged([]string) bool
}

type RepositoryWatch struct {
	Open       func(context.Context, string) (RepositoryWatchFilter, []string, error)
	Invalidate func(string)
}

// PreparedWorktree is a newly created checkout. Node registers it together
// with the execution session, and calls Discard if that transaction fails.
type PreparedWorktree struct {
	Path    string
	Branch  string
	Discard func(context.Context) error
}

type WorkspaceBindings struct {
	// PrepareProcess binds an admitted network-capable command to its user.
	// A nil binding preserves the ordinary shell and environment.
	PrepareProcess          func(ctx context.Context, directory, command string) (*process.CommandBinding, error)
	Commands                map[string]WorkspaceCommand
	ProjectSources          map[string]ProjectSourcePreparer
	RepositoryWatch         *RepositoryWatch
	CaptureBoundary         func(root string) (string, error)
	StageTurnHunk           func(context.Context, string, protocol.ConversationCheckpointHunkSelection, func(string) (string, error)) (protocol.Output, error)
	RemoveUnusedWorktree    func(context.Context, contract.ProjectWorktree, func()) (bool, error)
	PrepareIsolatedWorktree func(context.Context, contract.ProjectWorktree, protocol.WorktreeID, string) (PreparedWorktree, error)
}

// IsEmpty reports whether no workspace command, watch, or lifecycle hook was bound.
func (b WorkspaceBindings) IsEmpty() bool {
	return len(b.Commands) == 0 && len(b.ProjectSources) == 0 &&
		b.PrepareProcess == nil && b.RepositoryWatch == nil &&
		b.CaptureBoundary == nil && b.StageTurnHunk == nil &&
		b.RemoveUnusedWorktree == nil && b.PrepareIsolatedWorktree == nil
}

// WorkspaceExtension is optionally implemented by native modules that bind
// workspace commands, watches, or worktree/process lifecycle hooks.
type WorkspaceExtension interface {
	BindWorkspace(*WorkspaceRuntime) (WorkspaceBindings, error)
}
