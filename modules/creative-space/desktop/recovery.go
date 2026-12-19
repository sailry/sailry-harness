package desktop

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	kit "github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
)

type recoveryState struct {
	remote            *model.Canvas
	deleted, restored bool
}

func (r recoveryState) blocked() bool { return r.remote != nil || r.deleted || r.restored }

func (w *workspace) renderRecovery(c *ui.Context, p *projectState, t *canvasTab) {
	r := t.recovery
	if !r.blocked() && !t.autosave.failed && !t.autosave.localError {
		return
	}
	ui.ScrollHorizontal(c.Key("recovery")).FillWidth().Padding(4, 8).Gap(8).AlignItems(ui.Center).Children(func() {
		label := func(key string) { ui.Text(c, i18n.T(c, key)).FontSize(kit.RowFont).SingleLine().Shrink(0) }
		button := func(key string, fn func()) {
			kit.Secondary(c.Key(key), i18n.T(c, key)).Shrink(0).Disabled(t.loading || t.saving).OnClick(fn)
		}
		if t.autosave.localError {
			label("creative_local_error")
		}
		switch {
		case r.deleted:
			label("creative_remote_deleted")
			button("creative_discard", func() { p.closeTab(t) })
		case r.remote != nil:
			label("creative_conflict")
			button("creative_reload", func() { p.dialog = &form{action: "reload", tab: t} })
			button("creative_keep", func() { p.confirmReplace(t) })
		case r.restored:
			label("creative_draft_restored")
			button("refresh", p.refresh)
		case t.autosave.failed:
			button("creative_retry", func() { p.save(c, t) })
		}
		if r.blocked() || t.autosave.failed {
			button("creative_copy", func() { p.dialog = &form{action: "copy", tab: t, name: t.canvas.Name} })
		}
	})
}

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
