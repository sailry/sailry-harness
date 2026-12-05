package node

import (
	"database/sql"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// closeProjectResources closes what a project removal promises to close: any
// live module resources belonging to the project and the background commands
// of its sessions. The removal is validated first, so a stale or busy one
// closes nothing. It reports whether a live resource was closed, because a
// removal that fails afterwards must say so.
func (node *Node) closeProjectResources(command protocol.Command) (bool, error) {
	input, ok := command.Data.(*protocol.CommandRemoveProjectPayload)
	if !ok {
		return false, nil
	}
	var plan store.ProjectRemoval
	if err := node.profile.Store.Node.Read(node.ctx, func(db *sql.Conn) error {
		var err error
		plan, err = store.PlanProjectRemoval(node.ctx, db, input.Expected)
		return err
	}); err != nil {
		return false, err
	}
	closed := false
	node.profileServices.mu.RLock()
	entries := append([]profileModuleServiceEntry(nil), node.profileServices.order...)
	node.profileServices.mu.RUnlock()
	for _, entry := range entries {
		hook, ok := entry.service.(moduleapi.ProjectRemovalHook)
		if !ok {
			continue
		}
		hookClosed, err := hook.BeforeProjectRemoved(node.ctx, plan)
		if hookClosed {
			closed = true
		}
		if err != nil {
			return closed, err
		}
	}
	for _, session := range plan.Sessions {
		node.processes.StopAll(session)
	}
	return closed, nil
}
