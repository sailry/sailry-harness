package shell

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// TopicStream is a live Node topic subscription consumed by a desktop module.
type TopicStream interface {
	Next(context.Context) (protocol.Update, error)
	Close() error
}

// TerminalDisplay carries the window's terminal font and paste-protection
// preferences without exposing internal preference storage to product modules.
type TerminalDisplay struct {
	FontSize        uint8
	FontFamily      string
	PasteProtection bool
}

// TerminalNodeHost exposes one connected Node's snapshots, commands, and topic
// streams to an external terminal desktop module.
type TerminalNodeHost struct {
	ID                       protocol.NodeID
	ControllerID             func() protocol.NodeID
	Context                  context.Context
	Connected                func() bool
	Terminals                func() []protocol.TerminalInfo
	Worktrees                func() []protocol.Worktree
	TerminalSettingsRevision func() uint64
	Do                       func(context.Context, protocol.Command) (protocol.Output, error)
	Prepare                  func(protocol.Command) protocol.Request
	Execute                  func(context.Context, protocol.Request) (protocol.Output, error)
	Settle                   func(context.Context, protocol.Request) (protocol.Output, error)
	Resolve                  func(context.Context, protocol.Request) (viewapi.Receipt, error)
	SubscribeTopic           func(context.Context, protocol.Topic) (TopicStream, error)
	Async                    func(func()) bool
	Enqueue                  func(func(*ui.Context))
	Report                   func(error)
	ReportKeys               func(*ui.Context, error, string, string, string)
	PackageReport            func(*ui.Context, error)
	ExecuteScoped            func(string, protocol.Command, func(*ui.Context, protocol.Output, error)) protocol.RequestID
}

// TerminalRuntimeHost exposes window-level shell and multi-node access to a
// product-owned desktop terminal runtime.
type TerminalRuntimeHost struct {
	Context              context.Context
	App                  *App
	Local                func() *TerminalNodeHost
	Owners               func() []*TerminalNodeHost
	Owner                func(protocol.NodeID) *TerminalNodeHost
	OwnersSettled        func() bool
	ManagedSettingsNode  func() *TerminalNodeHost
	SelectedWorktree     func() (*TerminalNodeHost, protocol.WorktreeID, bool)
	ProjectOverviewOwner func(*viewmodel.Project) *TerminalNodeHost
	ProjectWorktree      func(*TerminalNodeHost, *viewmodel.Project, string) (protocol.Worktree, bool)
	Display              func() TerminalDisplay
	Wake                 func()
	FaultCode            func(error) protocol.ErrorCode
}

// TerminalRuntimeBinding connects a product-owned desktop terminal runtime
// back into the window lifecycle.
type TerminalRuntimeBinding struct {
	Frame                 func(*ui.Context)
	Close                 func()
	DetachNode            func(protocol.NodeID)
	OpenProjectTerminal   func(*viewmodel.Project, string)
	OpenLiveTerminal      func(ownerID protocol.NodeID, info protocol.TerminalInfo)
	ShowWorkspaceTerminal func(id string)
	CloseTerminal         func(id string)
	ProjectTerminals      func(*viewmodel.Project) []ProjectTerminal
	LiveTerminalInfo      func(id string) (protocol.NodeID, protocol.TerminalInfo, bool)
	MountEmbedded         func(parent context.Context, ownerID protocol.NodeID, id protocol.TerminalID, execute func(context.Context, protocol.Command) (protocol.Output, error), allows func(protocol.TerminalInfo) bool) (render func(*ui.Context, bool, *string), cancel func(), release func(), failed func() bool)
}
