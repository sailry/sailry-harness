package live

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) allRuntimes() []*Runtime {
	root := r.localRuntime()
	owners := []*Runtime{root}
	for _, owner := range root.bindings {
		owners = append(owners, owner)
	}
	return owners
}

func selectedWorkspaceWorktree(owner *Runtime) protocol.WorktreeID {
	if owner == nil || !owner.controller.Connected() || owner.workspace == nil {
		return protocol.WorktreeID{}
	}
	return owner.workspace.selected
}

func (r *Runtime) terminalDisplayPreference() shell.TerminalDisplay {
	if r.Preferences == nil {
		return shell.TerminalDisplay{PasteProtection: true}
	}
	data := &r.Preferences.Data
	return shell.TerminalDisplay{
		FontSize:        uint8(data.TerminalFontSize()),
		FontFamily:      data.TerminalFontFamily(),
		PasteProtection: data.TerminalPasteProtection(),
	}
}

func (r *Runtime) terminalNodeHost(owner *Runtime) *shell.TerminalNodeHost {
	if owner == nil {
		return nil
	}
	root := r.localRuntime()
	return &shell.TerminalNodeHost{
		ID:           owner.controller.Target(),
		ControllerID: func() protocol.NodeID { return root.controller.Target() },
		Context:      owner.ctx,
		Connected:    owner.controller.Connected,
		Terminals:    func() []protocol.TerminalInfo { return owner.snapshot().Terminals },
		Worktrees:    func() []protocol.Worktree { return owner.snapshot().Worktrees },
		TerminalSettingsRevision: func() uint64 {
			return owner.snapshot().TerminalSettingsRevision
		},
		Do:      owner.controller.Do,
		Prepare: owner.controller.Prepare,
		Execute: owner.controller.Execute,
		Settle:  owner.controller.Settle,
		Resolve: func(ctx context.Context, request protocol.Request) (view.Receipt, error) {
			res, err := owner.controller.Resolve(ctx, request)
			if err != nil {
				return view.Receipt{}, err
			}
			return view.Receipt{
				State:  string(res.State),
				Output: res.Output,
				Fault:  res.Fault,
			}, nil
		},
		SubscribeTopic: func(ctx context.Context, topic protocol.Topic) (shell.TopicStream, error) {
			return owner.controller.Subscribe(ctx, topic)
		},
		Async:         owner.async,
		Enqueue:       owner.enqueue,
		Report:        owner.Report,
		ReportKeys:    owner.reportKeys,
		PackageReport: owner.packageReport,
		ExecuteScoped: func(scope string, command protocol.Command, done func(*ui.Context, protocol.Output, error)) protocol.RequestID {
			return owner.executeScoped(scope, command, done)
		},
	}
}

func (r *Runtime) terminalOwnersSettled() bool {
	if !r.controller.Connected() {
		return false
	}
	if r.network == nil {
		return true
	}
	for _, peer := range r.network.snapshot() {
		if peer.inspecting || peer.controller != nil && (!peer.controller.Connected() || r.bindings[peer.address.ID.String()] == nil) {
			return false
		}
	}
	return true
}

func (r *Runtime) bindTerminalRuntime(factory func(shell.TerminalRuntimeHost) shell.TerminalRuntimeBinding) {
	if factory == nil {
		return
	}
	root := r.localRuntime()
	if root.terminalBinding != nil {
		return
	}
	host := shell.TerminalRuntimeHost{
		Context: root.ctx,
		App:     root.App,
		Local:   func() *shell.TerminalNodeHost { return root.terminalNodeHost(root) },
		Owners: func() []*shell.TerminalNodeHost {
			runtimes := root.allRuntimes()
			out := make([]*shell.TerminalNodeHost, 0, len(runtimes))
			for _, owner := range runtimes {
				out = append(out, root.terminalNodeHost(owner))
			}
			return out
		},
		Owner: func(id protocol.NodeID) *shell.TerminalNodeHost {
			return root.terminalNodeHost(root.runtimeFor(id.String()))
		},
		OwnersSettled: root.terminalOwnersSettled,
		ManagedSettingsNode: func() *shell.TerminalNodeHost {
			return root.terminalNodeHost(root.managedSettingsNode())
		},
		SelectedWorktree: func() (*shell.TerminalNodeHost, protocol.WorktreeID, bool) {
			owner := root.selectedRuntime()
			wt := selectedWorkspaceWorktree(owner)
			if owner == nil {
				return nil, protocol.WorktreeID{}, false
			}
			return root.terminalNodeHost(owner), wt, wt != (protocol.WorktreeID{})
		},
		ProjectOverviewOwner: func(project *viewmodel.Project) *shell.TerminalNodeHost {
			return root.terminalNodeHost(root.projectOverviewRuntime(project))
		},
		ProjectWorktree: func(nodeHost *shell.TerminalNodeHost, project *viewmodel.Project, relative string) (protocol.Worktree, bool) {
			if nodeHost == nil {
				return protocol.Worktree{}, false
			}
			owner := root.runtimeFor(nodeHost.ID.String())
			if owner == nil {
				return protocol.Worktree{}, false
			}
			return owner.projectWorktree(project, relative)
		},
		Display:   root.terminalDisplayPreference,
		Wake:      root.wake,
		FaultCode: faultCode,
	}
	binding := factory(host)
	root.terminalBinding = &binding
	if binding.Close != nil {
		root.nativeWindowResources = append(root.nativeWindowResources, nativeWindowResource{close: binding.Close})
	}
}
