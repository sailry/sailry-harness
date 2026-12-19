package desktop

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
)

type recoveryState struct {
	remote            *model.Canvas
	deleted, restored bool
}

func (r recoveryState) blocked() bool { return r.remote != nil || r.deleted || r.restored }

// Fetch the exact remote revision to be replaced before asking the user. A
// concurrent edit after the prompt still fails the backend's Expected guard.
func (p *projectState) confirmReplace(t *canvasTab) {
	if t.recovery.remote == nil || t.loading || t.saving {
		return
	}
	t.loading = true
	id := t.canvas.ID
	p.request(model.Request{Action: "read", CanvasID: id}, func(c *ui.Context, r model.Result, err error) {
		t.loading = false
		if p.tab(id) != t || t.recovery.remote == nil {
			return
		}
		if err != nil || r.Canvas == nil || r.Canvas.ID != id || r.Canvas.Revision < t.recovery.remote.Revision || r.Canvas.Validate() != nil {
			p.notice(c, "creative_failed", true)
			p.refresh()
			return
		}
		t.recovery.remote = r.Canvas
		if p.dialog == nil && p.active == t && p.current == p {
			p.dialog = &form{action: "replace", tab: t, revision: r.Canvas.Revision}
		}
	})
}

func (p *projectState) resolve(c *ui.Context, f *form) {
	t := f.tab
	remote := t.recovery.remote
	if remote == nil {
		return
	}
	if f.action == "reload" {
		p.adopt(t, *remote)
		p.refresh()
		return
	}
	if f.revision != remote.Revision {
		return
	}
	// Rebase the user's explicitly confirmed replacement on the exact copy
	// shown in the confirmation. Future conflicts require a new confirmation.
	t.autosave.inflight = nil
	t.committed = *remote
	t.canvas.Revision = f.revision
	t.recovery = recoveryState{}
	t.undo, t.redo = nil, nil
	if t.dirty() {
		p.save(c, t)
	} else {
		p.forgetLocal(t)
	}
}

func replacementLabel(c *ui.Context, key string, f *form) string {
	return i18n.T(c, key, "revision", strconv.FormatUint(f.revision, 10))
}
