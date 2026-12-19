package live

import (
	"slices"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// The runtime owns one host. Keep only summary state between mounts, never
// subscriptions, thumbnail handles, transcript pages or patch text.
const (
	recentOverviewLimit   = 8
	recentCheckpointLimit = 8192
	recentAssetLimit      = overviewLimit * 4
)

type recentOverview struct {
	session     protocol.SessionID
	worktree    protocol.WorktreeID
	checkpoints *workspaceCheckpoints
	assets      *overviewInventory
}

type overviewInventory struct {
	revision, inventory uint64
	groups              []protocol.ConversationAssetsGroup
	before              *uint64
	checkpoint          string
}

func (w *workspaceState) recentOverview(id protocol.SessionID, tree protocol.WorktreeID, store bool) *recentOverview {
	if w == nil {
		return nil
	}
	var entry recentOverview
	for i := range w.recent {
		if w.recent[i].session == id && w.recent[i].worktree == tree {
			if !store {
				return &w.recent[i]
			}
			entry = w.recent[i]
			w.recent = slices.Delete(w.recent, i, i+1)
			break
		}
	}
	if !store {
		return nil
	}
	if len(w.recent) == recentOverviewLimit {
		w.recent = slices.Delete(w.recent, 0, 1)
	}
	entry.session, entry.worktree = id, tree
	w.recent = append(w.recent, entry)
	return &w.recent[len(w.recent)-1]
}

func (r *Runtime) rememberInventory(id protocol.SessionID, read *overviewRead) {
	if r.workspace == nil || !read.loaded || read.failed {
		return
	}
	groups, before := read.groups, read.before
	if len(groups) > recentAssetLimit {
		groups = slices.Clone(groups[:recentAssetLimit])
		before = new(groups[len(groups)-1].Sequence)
	}
	r.workspace.recentOverview(id, read.worktree, true).assets = &overviewInventory{
		revision: read.loadedRevision, inventory: read.loadedInventory,
		groups: groups, before: before, checkpoint: read.checkpoint,
	}
}

func (r *Runtime) restoreInventory(session protocol.Session, read *overviewRead) {
	if read.mounted {
		return
	}
	read.mounted, read.worktree = true, session.Worktree
	recent := r.workspace.recentOverview(session.ID, session.Worktree, false)
	if recent == nil || recent.assets == nil {
		return
	}
	saved := recent.assets
	recent.assets = nil
	read.loaded, read.revision, read.inventory = true, saved.revision, saved.inventory
	read.loadedRevision, read.loadedInventory = saved.revision, saved.inventory
	read.groups, read.before, read.checkpoint = saved.groups, saved.before, saved.checkpoint
}

func (p *workspaceProject) cachedCheckpoints(id protocol.SessionID) *workspaceCheckpoints {
	if cp := p.checkpointSessions[id]; cp != nil {
		return cp
	}
	if p.runtime == nil {
		return nil
	}
	recent := p.runtime.workspace.recentOverview(id, p.owner.ID, false)
	if recent == nil || recent.checkpoints == nil {
		return nil
	}
	if p.checkpointSessions == nil {
		p.checkpointSessions = map[protocol.SessionID]*workspaceCheckpoints{}
	}
	cp := recent.checkpoints
	recent.checkpoints = nil
	p.checkpointSessions[id] = cp
	return cp
}
