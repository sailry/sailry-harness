package desktop

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

const autosaveDelay = 1200 * time.Millisecond

type autosaveState struct {
	timer              *time.Timer
	epoch              uint64
	failed, localError bool
	file               *draftFile
	inflight           *model.Canvas
}

func (p *projectState) stopAutosave(t *canvasTab) {
	a := &t.autosave
	a.epoch++
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
}

// The timer only posts to the UI thread. An already posted callback must not
// save an older document after an undo, a manual save, or a tab closure.
func (p *projectState) schedule(t *canvasTab) {
	p.stopAutosave(t)
	p.persist(t)
	if !t.dirty() && t.recovery.remote != nil {
		p.adopt(t, *t.recovery.remote)
		return
	}
	if !t.dirty() || t.deleting || t.autosave.inflight != nil || t.recovery.blocked() || p.services.Post == nil {
		return
	}
	epoch := t.autosave.epoch
	t.autosave.timer = time.AfterFunc(autosaveDelay, func() {
		p.post(func(c *ui.Context) {
			if t.autosave.epoch != epoch || p.tab(t.canvas.ID) != t {
				return
			}
			t.autosave.timer = nil
			if t.loading || p.dialog != nil && p.dialog.tab == t {
				p.schedule(t)
				return
			}
			p.write(c, t, true)
		})
	})
}

func (p *projectState) reconcileList(list []model.Summary) {
	p.summaries = list
	byID := make(map[string]model.Summary, len(list))
	for _, s := range list {
		byID[s.ID] = s
	}
	for _, t := range slices.Clone(p.tabs) {
		if !p.canReload(t) {
			if t.inline != nil || p.dialog != nil && p.dialog.tab == t {
				p.deferredRefresh = true
			}
			continue
		}
		s, ok := byID[t.canvas.ID]
		if !ok {
			t.autosave.inflight = nil
			if t.canvas.Revision == 0 {
				if t.recovery.restored {
					t.recovery = recoveryState{}
					t.autosave.failed = true
				}
				continue
			}
			if t.dirty() {
				p.stopAutosave(t)
				t.recovery = recoveryState{deleted: true}
				p.persist(t)
			} else {
				p.drop(t)
			}
			continue
		}
		if t.autosave.failed && t.autosave.inflight != nil && s.Revision == t.canvas.Revision {
			// The base is still current. Keep a real edit available for
			// manual retry, but an undo back to the base needs no write.
			t.autosave.inflight = nil
			t.autosave.failed = t.dirty()
			p.persist(t)
		}
		if t.recovery.remote != nil && s.Revision <= t.recovery.remote.Revision {
			continue
		}
		if s.Revision > t.canvas.Revision || t.recovery.deleted || t.recovery.restored {
			p.read(t)
		}
	}
}

// A read may complete after a gesture, a remote delete, or a project switch.
// Only replace clean data. Dirty documents are rebased or left intact for an
// explicit resolution. Never allow a stale undo to remove returned media.
func (p *projectState) receive(t *canvasTab, remote model.Canvas) {
	if remote.ID != t.canvas.ID {
		return
	}
	if remote.Revision < t.canvas.Revision {
		if t.recovery.restored || t.recovery.deleted {
			t.recovery = recoveryState{remote: &remote}
		}
		return
	}
	if t.recovery.deleted && !slices.ContainsFunc(p.summaries, func(s model.Summary) bool { return s.ID == remote.ID }) {
		return
	}
	if remote.Revision == t.canvas.Revision && !t.recovery.restored && !t.recovery.deleted {
		return
	}
	// The acknowledgement may have been lost in transit or at shutdown.
	// Preserve edits made after sending, even an undo back to the old base.
	if sent := t.autosave.inflight; sent != nil {
		if remote.Revision > sent.Revision && sameContents(remote, *sent) {
			t.autosave.inflight = nil
			t.autosave.failed = false
			t.committed = remote
			t.canvas.Revision = remote.Revision
			t.recovery = recoveryState{}
			p.schedule(t)
			return
		}
		// A later write may already have changed the acknowledged version.
		// Merging from the old base would silently drop a subsequent undo.
		if remote.Revision > sent.Revision+1 && !sameContents(t.canvas, *sent) && !sameContents(t.canvas, remote) {
			t.recovery = recoveryState{remote: &remote}
			p.persist(t)
			return
		}
		t.autosave.inflight = nil
	}
	if t.dirty() {
		if sameContents(t.canvas, remote) {
			p.adopt(t, remote)
			return
		}
		merged, ok := mergeCanvas(t.committed, t.canvas, remote)
		if !ok || t.canvas.Revision == 0 || t.recovery.deleted {
			p.stopAutosave(t)
			t.recovery = recoveryState{remote: &remote}
			p.persist(t)
			return
		}
		t.committed = remote
		t.canvas = merged
		t.undo, t.redo = nil, nil
		t.recovery = recoveryState{}
		t.autosave.failed = false
		t.checkSelection()
		p.schedule(t)
		return
	}
	p.adopt(t, remote)
}

func (p *projectState) adopt(t *canvasTab, remote model.Canvas) {
	t.autosave.inflight = nil
	if t.canvas.Revision == 0 {
		t.editor.fit()
	}
	t.canvas = remote.Clone()
	t.committed = remote
	t.undo, t.redo = nil, nil
	t.recovery = recoveryState{}
	t.autosave.failed = false
	t.checkSelection()
	p.stopAutosave(t)
	p.forgetLocal(t)
}
