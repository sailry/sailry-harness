package desktop

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	kit "github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

// One controller per window. A project keeps its own tabs when the user
// navigates to a conversation in another project. No workspace is created.
type workspace struct {
	profileDir      string
	ctx             context.Context
	cancel          context.CancelFunc
	app             *native.App
	visible         func() bool
	services        view.Services
	previews        previewCache
	projects        map[scope]*projectState
	current         *projectState
	chosen          scope
	locate          *outputLocation
	unsubscribe     func()
	refreshTimer    *time.Timer
	observe, notify func()
}

type projectState struct {
	*workspace
	scope
	name                          string
	summaries                     []model.Summary
	tabs                          []*canvasTab
	active                        *canvasTab
	dialog                        *form
	picker                        *projectPicker
	listing, again, loaded        bool
	generation                    uint64
	restoring                     bool
	deferredRefresh               bool
	listFailed                    bool
	lastPanel                     string
	panelWrite                    <-chan struct{}
	panelOffline, panelReadFailed bool
}

func (w *workspace) close() {
	w.observe, w.notify = nil, nil
	w.cancel()
	w.previews.close()
	windows.CompareAndDelete(w.app.Panel, w)
	w.stopWatching()
	for _, p := range w.projects {
		p.closeProjectPicker()
		if p.panelWrite != nil {
			<-p.panelWrite
		}
		for _, t := range p.tabs {
			t.finishInline(nil, false)
			p.stopAutosave(t)
			p.flushLocal(t)
			t.editor.close()
		}
	}
	w.projects = nil
	w.current = nil
}

func (w *workspace) stopWatching() {
	if w.unsubscribe != nil {
		w.unsubscribe()
		w.unsubscribe = nil
	}
	if w.refreshTimer != nil {
		w.refreshTimer.Stop()
		w.refreshTimer = nil
	}
}

func (w *workspace) dispatch(fn func(*ui.Context)) bool {
	if w.ctx.Err() == nil && w.services.Post != nil {
		return w.services.Post(func(c *ui.Context) {
			if w.ctx.Err() == nil {
				fn(c)
			}
		})
	}
	return false
}

func (w *workspace) post(fn func(*ui.Context)) {
	w.dispatch(func(c *ui.Context) {
		fn(c)
		w.publish()
	})
}

// Coalesce before posting to the window: streamed tokens need neither a UI
// wake per token nor a view revision just to schedule the next refresh.
func (w *workspace) watchChanges() {
	ctx, cancel := context.WithCancel(w.ctx)
	var pending atomic.Bool
	refresh := func(*ui.Context) {
		// A hide and reopen may already own a different timer.
		if ctx.Err() != nil {
			return
		}
		pending.Store(false)
		w.refreshTimer = nil
		if w.current != nil {
			w.current.refresh()
			w.publish()
		}
	}
	schedule := func(*ui.Context) {
		if ctx.Err() != nil || w.current == nil {
			pending.Store(false)
			return
		}
		w.refreshTimer = time.AfterFunc(time.Second, func() {
			if !w.dispatch(refresh) {
				pending.Store(false)
			}
		})
	}
	unsubscribe := w.services.OnChange(func() {
		if ctx.Err() == nil && !pending.Swap(true) && !w.dispatch(schedule) {
			pending.Store(false)
		}
	})
	w.unsubscribe = func() {
		cancel()
		if unsubscribe != nil {
			unsubscribe()
		}
	}
}

func (w *workspace) sync() {
	prior := w.current
	defer func() {
		if prior != nil && prior != w.current {
			prior.closeProjectPicker()
		}
		if prior != nil {
			for _, tab := range prior.tabs {
				if tab.inline != nil && (w.current != prior || prior.active != tab) {
					tab.finishInline(nil, false)
				}
			}
		}
	}()
	page := w.visible != nil && w.visible()
	panel := w.app.Page == native.ConversationPage && w.app.PanelOpen && w.app.Panel.Active.Kind == panelKind && !w.app.DemoOn()
	if !page && !panel {
		w.previews.close()
		w.stopWatching()
		w.current = nil
		w.locate = nil
		return
	}
	if w.unsubscribe == nil && w.services.OnChange != nil {
		w.watchChanges()
	}
	var key scope
	var name string
	var offline bool
	if panel && !page {
		key, name, offline = w.panelBinding(w.app.Panel.Active)
	} else if w.app.Data != nil && w.app.Sidebar != nil {
		pr := w.app.Data.ProjectOf(w.app.Sidebar.Selected)
		if w.chosen.project != "" {
			pr = nil // Do not silently substitute a different project in a pinned split.
			for _, candidate := range w.app.Data.Projects {
				if projectScope(candidate.Host, candidate.ID, w.services.Node) == w.chosen {
					pr = candidate
					break
				}
			}
		}
		if pr != nil {
			key, name = projectScope(pr.Host, pr.ID, w.services.Node), pr.Name
		}
	}
	if w.current != nil && w.current.scope != key {
		w.previews.close()
	}
	if key.project == "" {
		w.current = nil
		return
	}
	p := w.projects[key]
	if p == nil {
		p = &projectState{workspace: w, scope: key}
		w.projects[key] = p
		p.restoreDrafts()
	}
	p.name = name
	wasOffline := p.panelOffline
	p.panelOffline = offline
	if w.current != p || wasOffline && !offline {
		w.current = p
		p.panelReadFailed = false
		p.refresh()
	} else if p.deferredRefresh && p.dialog == nil && (p.active == nil || p.active.inline == nil) && !p.listing {
		p.deferredRefresh = false
		p.refresh()
	}
	if panel && !page {
		p.resumePanel()
	}
	if w.locate != nil && !p.restoring && !p.listing {
		w.locateOutput(p)
	}
}

func (p *projectState) request(req model.Request, done func(*ui.Context, model.Result, error)) {
	req.Project = p.project
	go func() {
		result, err := execute(p.ctx, p.services, p.node, req)
		p.post(func(c *ui.Context) { done(c, result, err) })
	}()
}

func (p *projectState) notice(c *ui.Context, key string, failed bool) {
	if c == nil || p.current != p {
		return
	}
	kind := "success"
	if failed {
		kind = "error"
	}
	c.AddToast(ui.Toast{ID: "creative-space-" + key, Type: kind, Title: i18n.T(c, key), Timeout: kit.ToastDuration(c)})
}

func (p *projectState) refresh() {
	if p.restoring || p.panelOffline {
		return
	}
	if p.listing {
		p.again = true
		return
	}
	p.listing = true
	generation := p.generation
	p.request(model.Request{Action: "list"}, func(c *ui.Context, r model.Result, err error) {
		p.listing = false
		if generation == p.generation {
			p.listFailed = err != nil
			if err != nil {
				p.notice(c, "creative_failed", true)
			} else {
				p.loaded = true
				p.reconcileList(r.Canvases)
			}
		}
		if p.again {
			p.again = false
			if p.current == p {
				p.refresh()
			}
		}
	})
}

func (p *projectState) tab(id string) *canvasTab {
	for _, t := range p.tabs {
		if t.canvas.ID == id {
			return t
		}
	}
	return nil
}

func (p *projectState) open(s model.Summary) {
	t := p.tab(s.ID)
	if t == nil {
		t = &canvasTab{owner: p, canvas: model.Canvas{ID: s.ID, Name: s.Name}}
		t.committed = t.canvas
		p.tabs = append(p.tabs, t)
	}
	p.active = t
	if t.canvas.Revision == 0 || t.canvas.Revision < s.Revision {
		p.read(t)
	}
}

func (p *projectState) canReload(t *canvasTab) bool {
	return !t.saving && !t.deleting && !t.importing && t.inline == nil && (p.dialog == nil || p.dialog.tab != t)
}

func (p *projectState) read(t *canvasTab) {
	if t.loading || !p.canReload(t) {
		return
	}
	t.loading = true
	id := t.canvas.ID
	p.request(model.Request{Action: "read", CanvasID: id}, func(c *ui.Context, r model.Result, err error) {
		t.loading = false
		if p.tab(id) != t {
			return
		}
		if !p.canReload(t) {
			p.deferredRefresh = true
			return
		}
		if err != nil || r.Canvas == nil || r.Canvas.ID != id || r.Canvas.Revision == 0 || r.Canvas.Validate() != nil {
			p.notice(c, "creative_failed", true)
			if t.canvas.Revision == 0 && !t.dirty() {
				if p.active == t {
					p.panelReadFailed = true
				}
				p.drop(t)
			}
			return
		}
		p.receive(t, *r.Canvas)
	})
}

func (p *projectState) closeTab(t *canvasTab) {
	if t == nil || t.saving || t.deleting || t.importing || p.dialog != nil {
		return
	}
	t.finishInline(nil, false)
	if t.dirty() {
		p.dialog = &form{action: "discard", tab: t}
		return
	}
	p.drop(t)
}

func (p *projectState) drop(t *canvasTab) {
	i := slices.Index(p.tabs, t)
	if i < 0 {
		return
	}
	p.stopAutosave(t)
	p.forgetLocal(t)
	t.editor.close()
	p.tabs = slices.Delete(p.tabs, i, i+1)
	if p.active == t {
		if p.current == p {
			p.previews.close()
		}
		p.active = nil
		if len(p.tabs) > 0 {
			p.active = p.tabs[min(i, len(p.tabs)-1)]
		}
	}
}

func (p *projectState) save(c *ui.Context, t *canvasTab) {
	if t != nil {
		t.finishInline(c, false)
	}
	p.write(c, t, false)
}

func (p *projectState) write(c *ui.Context, t *canvasTab, automatic bool) {
	if t == nil || !t.dirty() || t.saving || t.loading || t.deleting || t.recovery.blocked() || p.tab(t.canvas.ID) != t {
		return
	}
	if t.autosave.inflight != nil {
		// A retry must first resolve the previous write against the Node.
		p.refresh()
		return
	}
	sent := t.canvas.Clone()
	if sent.Validate() != nil {
		p.notice(c, "creative_invalid", true)
		return
	}
	act := "save"
	if sent.Revision == 0 {
		act = "create"
	}
	p.stopAutosave(t)
	t.saving = true
	t.autosave.inflight = &sent
	t.autosave.failed = false
	p.persist(t)
	req := model.Request{Action: act, CanvasID: sent.ID, Expected: sent.Revision, Canvas: &sent}
	if act == "save" {
		req = model.PatchRequest(req, t.committed)
	}
	p.request(req, func(c *ui.Context, r model.Result, err error) {
		t.saving = false
		// A list started before this completion cannot settle the write.
		p.generation++
		if err != nil || r.Canvas == nil || r.Canvas.ID != sent.ID || r.Canvas.Revision <= sent.Revision || r.Canvas.Validate() != nil {
			// The Node may have committed even if the reply was lost. Keep
			// the sent snapshot until a fresh list/read settles the outcome.
			t.autosave.failed = true
			p.stopAutosave(t)
			p.persist(t)
			p.notice(c, "creative_save_failed", true)
			p.refresh()
			return
		}
		// Edits made while the request was in flight stay dirty on top of the
		// acknowledged revision. Never substitute the local draft for the ack.
		t.autosave.inflight = nil
		if sameContents(t.canvas, sent) {
			t.canvas = r.Canvas.Clone()
		}
		t.committed = *r.Canvas
		t.canvas.Revision = r.Canvas.Revision
		t.recovery = recoveryState{}
		p.schedule(t)
		if !automatic {
			p.notice(c, "creative_saved", false)
		}
		p.refresh()
	})
}

func (p *projectState) deleteCanvas(t *canvasTab) {
	if !p.canDelete(t) {
		return
	}
	t.deleting = true
	p.request(model.Request{Action: "delete", CanvasID: t.canvas.ID, Expected: t.canvas.Revision}, func(c *ui.Context, _ model.Result, err error) {
		t.deleting = false
		if err != nil {
			p.notice(c, "creative_failed", true)
		} else {
			p.generation++
			p.drop(t)
			p.summaries = slices.DeleteFunc(p.summaries, func(s model.Summary) bool { return s.ID == t.canvas.ID })
			p.notice(c, "creative_deleted", false)
		}
		p.refresh()
	})
}

func (w *workspace) publish() {
	if w != nil && w.notify != nil {
		w.notify()
	}
}
