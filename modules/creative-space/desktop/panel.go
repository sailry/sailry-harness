package desktop

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

func (s scope) panelTab() native.PanelTab {
	return native.PanelTab{Kind: panelKind, ID: s.node.String() + "/" + s.project}
}

// Opening a resource targets the focused conversation, not the owner of
// whichever tab is currently shown in the merged strip.
func (w *workspace) openPanel() {
	a := w.app
	if a.Page != native.ConversationPage || a.DemoOn() || a.Data == nil || a.Sidebar == nil {
		return
	}
	owner := a.PanelOwner()
	if owner == "" || owner != a.Sidebar.Selected {
		return
	}
	pr := a.Data.ProjectHolding(a.SelectedConversation())
	if pr == nil || pr.Offline {
		return
	}
	key := projectScope(pr.Host, pr.ID, w.services.Node)
	if key.project == "" {
		return
	}
	tab := key.panelTab()
	for _, existing := range a.Panel.Tabs {
		if existing.Kind != panelKind || existing.ID != "" {
			continue
		}
		if legacy, _ := w.panelProject(existing); legacy == key {
			tab = existing
			break
		}
	}
	defer w.publish()
	// Revealing the tab can synchronously resume the retained panel. Mark
	// the refresh pending first so it cannot read a stale canvas summary.
	if p := w.current; p != nil && p.scope == key && p.active == nil && !p.listing {
		p.retryPanel()
	}
	a.ShowConversationTab(owner, tab)
}

// A split can change focus without changing its active panel target. Never
// fall back to the focused conversation for a missing or stale project.
func (w *workspace) panelProject(tab native.PanelTab) (scope, string) {
	key, name, _ := w.panelBinding(tab)
	return key, name
}

func (w *workspace) panelBinding(tab native.PanelTab) (scope, string, bool) {
	a := w.app
	if tab.Kind != panelKind || a.Data == nil {
		return scope{}, "", false
	}
	if tab.ID != "" {
		host, id, ok := strings.Cut(tab.ID, "/")
		if !ok || id == "" {
			return scope{}, "", false
		}
		for _, pr := range a.Data.Projects {
			if pr.ID != id {
				continue
			}
			key := projectScope(pr.Host, id, w.services.Node)
			if key.node.String() == host {
				return key, pr.Name, pr.Offline
			}
		}
		return scope{}, "", false
	}
	// A legacy tab has only the shell's conversation identity.
	owner := a.PanelTabOwner(tab)
	if tab == a.Panel.Active {
		owner = a.PanelTarget().ID
	}
	if owner == "" {
		return scope{}, "", false
	}
	pr := a.Data.ProjectOf(owner)
	if a.Sidebar != nil && owner == a.Sidebar.Selected {
		pr = a.Data.ProjectHolding(a.SelectedConversation())
	}
	if pr != nil {
		return projectScope(pr.Host, pr.ID, w.services.Node), pr.Name, pr.Offline
	}
	return scope{}, "", false
}

func (p *projectState) retryPanel() {
	p.panelReadFailed = false
	p.refresh()
}

// Wait for local recovery and this project's list. Never create a board or
// substitute another one when a previously selected ID is missing.
func (p *projectState) resumePanel() {
	if p.restoring || p.panelOffline || p.dialog != nil {
		return
	}
	if t := p.active; t != nil {
		if t.canvas.Revision != 0 && !t.recovery.blocked() && !t.deleting {
			p.rememberPanel(t.canvas.ID)
		}
		return
	}
	if p.listing || !p.loaded || p.listFailed || p.panelReadFailed {
		return
	}
	for _, s := range p.summaries {
		if p.lastPanel == "" || p.lastPanel == s.ID {
			p.open(s)
			return
		}
	}
}

func (p *projectState) blank(c *ui.Context) {
	if p.current != p || p.dialog != nil || p.restoring || p.app.DemoOn() {
		return
	}
	used := make(map[string]bool)
	for _, s := range p.summaries {
		used[s.Name] = true
	}
	for _, tab := range p.tabs {
		used[tab.canvas.Name] = true
	}
	var name string
	for n := 1; ; n++ {
		name = i18n.T(c, "creative_blank", "number", strconv.Itoa(n))
		if !used[name] {
			break
		}
	}
	p.createCanvas(c, model.Canvas{ID: model.NewID(), Name: name})
}

func (p *projectState) panelChoices(c *ui.Context, m *kit.Menu) {
	if m.Item(i18n.T(c, "creative_new")).Icon(icons.Plus).Chosen() {
		defer p.publish()
		p.blank(c)
	}
	if len(p.summaries) != 0 || len(p.tabs) != 0 {
		m.Separator()
	}
	for _, s := range p.summaries {
		name := s.Name
		if tab := p.tab(s.ID); tab != nil {
			name = tab.canvas.Name
		}
		if m.Item(name).Checked(p.active != nil && p.active.canvas.ID == s.ID).Chosen() {
			defer p.publish()
			p.open(s)
		}
	}
	for _, tab := range p.tabs {
		if tab.canvas.Revision == 0 && m.Item(tab.canvas.Name).Checked(p.active == tab).Chosen() {
			defer p.publish()
			p.active = tab
		}
	}
}
