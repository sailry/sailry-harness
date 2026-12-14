package live

import "github.com/sailry/sailry-harness/internal/protocol"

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

func (r *Runtime) workspaceOwnersSettled() bool {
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
