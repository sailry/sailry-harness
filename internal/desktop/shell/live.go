package shell

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/host"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// PluginHeaderKey identifies a plugin title snapshot. The action slot
// observes its own updates while this title stays mounted.
type PluginHeaderKey struct {
	Generation   uint64
	Body         string
	Disconnected bool
}

// Hooks keeps I/O and thread scheduling in the live controller.
type Hooks struct {
	HostActions       func(string) host.Actions
	EditHost          func(string)
	WorkspaceProject  func() *panel.Project
	ResourceWorkspace func(ResourceTarget) *panel.Project
	DownloadDialog    func(*ui.Context)
	PackageDialogs    func(*ui.Context)
	// FilePreview draws the preview dialog of a file outside a
	// conversation.
	FilePreview func(*ui.Context)
	MountWindow func(*ui.Context)
	BeforeFrame func(*ui.Context)
	AfterFrame  func()
	// DemoChanged runs when Demo mode went on, off or into another
	// language, before the frame's other hooks.
	DemoChanged      func()
	Refresh          func()
	OpenKnowledge    func(c *ui.Context, node string, source Source)
	CaptureSelection func()
	OpenLogs         func()
	Conversation     func(*ui.Context, *viewmodel.Conversation, *composer.State) (*composer.Context, ConversationActions)
	// DemoConversation lets the controller show over a demo conversation
	// what reads nothing but the conversation itself: the statistics
	// package's figures in the composer's context bar. It runs after the
	// demo's composer is prepared and sends the Node nothing of the demo.
	DemoConversation func(*ui.Context, *viewmodel.Conversation, *composer.State)
	RenderChild      func(*ui.Context, string)
	ReadSelection    func(string, string)
	ReaderActive     func(string) bool
	SelectPlugin     func(string) bool
	PluginPage       func(*ui.Context, string)
	PluginHeader     func(*ui.Context)
	PluginTitle      func(*ui.Context) bool
	PluginHeaderKey  func() PluginHeaderKey
	PluginOverlays   func(*ui.Context)
	// Overview is a conversation's session overview for the header's button.
	Overview func(*ui.Context, *viewmodel.Conversation) *composer.Overview
	// NewConversationDraft opens a fresh unsent conversation in project (nil:
	// without one) for the pane keys' new tab or split, with that location's
	// composer defaults, and selects it as New session does. Unlike New
	// session it never reuses the location's unsent draft. A selection left
	// as it was means none was created.
	NewConversationDraft func(project *viewmodel.Project)
	// OpenDraftOn opens an unsent conversation on a link's execution Node.
	OpenDraftOn func(node string)
}

type ConversationActions interface {
	composer.Actions
	conversation.Actions
}

// DraftComposer returns the retained composer state for id without creating one.
func (a *App) DraftComposer(id string) *composer.State {
	return a.DraftComposerOn(a.composerNode(id), id)
}

// DraftComposerOn looks up the exact editor without allocating it.
func (a *App) DraftComposerOn(node, id string) *composer.State {
	return a.drafts[a.composerKeyOn(node, id)]
}

// DropComposer forgets the input state of a draft that is gone and returns
// it, nil when there was none.
func (a *App) DropComposer(id string) *composer.State {
	return a.DropComposerOn(a.composerNode(id), id)
}

// DropComposerOn leaves any other Node's restored copy intact.
func (a *App) DropComposerOn(node, id string) *composer.State {
	key := a.composerKeyOn(node, id)
	state := a.drafts[key]
	delete(a.drafts, key)
	if key == id && state != nil && !strings.HasPrefix(id, "draft/") {
		a.promoteComposers()
	}
	return state
}

// OpenSessionIDs reports the session IDs currently referenced in open panes or
// kept tabs on the live workspace without cloning all preferences.
func (a *App) OpenSessionIDs() map[string]bool {
	open := map[string]bool{}
	a.underneath(func() {
		add := func(t panes.Target) {
			if t.Kind == panes.Session && t.ID != "" {
				open[t.ID] = true
			}
		}
		add(a.panes.Active)
		for _, t := range a.panes.Kept {
			add(t)
		}
		for _, t := range a.panes.order {
			add(t)
		}
		for _, g := range a.panes.Groups {
			for _, t := range g.Targets() {
				add(t)
			}
		}
	})
	return open
}

// Keep the legacy ID-only lookup usable after the first copy is released.
func (a *App) promoteComposers() {
	for key, comp := range a.drafts {
		if id, _, scoped := strings.Cut(key, "\x00"); scoped && a.drafts[id] == nil {
			a.drafts[id] = comp
			delete(a.drafts, key)
		}
	}
}

// PruneComposers releases idle composers not kept by keep, and strips stale
// controller callbacks from non-idle off-screen composers.
func (a *App) PruneComposers(keep func(id string) bool) map[string]*composer.State {
	var dropped map[string]*composer.State
	a.PruneComposersOn(func(id string, _ *composer.State) bool { return keep != nil && keep(id) }, func(id string, comp *composer.State) {
		if dropped == nil {
			dropped = map[string]*composer.State{}
		}
		dropped[id] = comp
	})
	return dropped
}

// PruneComposersOn checks the actual editor, including restored copies.
func (a *App) PruneComposersOn(keep func(string, *composer.State) bool, release func(string, *composer.State)) {
	before := len(a.drafts)
	for key, comp := range a.drafts {
		id, _, _ := strings.Cut(key, "\x00")
		if keep != nil && keep(id, comp) {
			continue
		}
		if comp.Idle() {
			delete(a.drafts, key)
			if release != nil {
				release(id, comp)
			}
		} else {
			comp.ClearLiveCallbacks()
		}
	}
	if len(a.drafts) < before {
		a.promoteComposers()
	}
}

// ReplaceConversationID retains local input state when a draft is created on Node.
func (a *App) ReplaceConversationID(before, after string) {
	if cv := a.Data.Find(before); cv != nil {
		cv.ID = after
	}
	node := a.Sidebar.SelectedNode()
	if state := a.drafts[before]; state != nil {
		node = state.Host
		a.drafts[a.composerKeyOn(node, after)] = state
		delete(a.drafts, before)
	}
	if a.Sidebar.Selected == before {
		a.Sidebar.SelectOn(node, after)
	}
	a.renamePanel(before, after)
	if a.panes.Active == session(before) {
		a.panes.Active = session(after)
	}
	if a.panes.seen == before {
		a.panes.seen = after
	}
	// The draft's tab and its place become the session's.
	rename := func(list []panes.Target) {
		for i, t := range list {
			if t == session(before) {
				list[i] = session(after)
			}
		}
	}
	rename(a.panes.Kept)
	rename(a.panes.order)
	if focus := a.panes.focus[session(before)]; focus != nil {
		a.panes.focus[session(after)] = focus
		delete(a.panes.focus, session(before))
	}
	var replace func(*panes.Node) *panes.Node
	replace = func(node *panes.Node) *panes.Node {
		if node == nil {
			return nil
		}
		copy := &panes.Node{Target: node.Target, Axis: node.Axis, Sizes: slices.Clone(node.Sizes)}
		if node.Target == session(before) {
			copy.Target = session(after)
		}
		for _, child := range node.Children {
			copy.Children = append(copy.Children, replace(child))
		}
		return copy
	}
	for i, group := range a.panes.Groups {
		a.panes.Groups[i] = replace(group)
	}
}

func (a *App) notice(c *ui.Context) {
	if a.sampled() {
		kit.PreviewNotice(c)
		return
	}
	kit.Notify(c, "", i18n.T(c, "unavailable"))
}

// ApplyData replaces a Client projection on the UI thread, retaining local drafts.
func (a *App) ApplyData(d *viewmodel.Data) {
	retain := func(list []*viewmodel.Conversation) {
		for _, cv := range list {
			if len(cv.ID) >= 6 && cv.ID[:6] == "draft/" && d.Find(cv.ID) == nil {
				if old := a.Data.ProjectOf(cv.ID); old != nil {
					retained := false
					for _, pr := range d.Projects {
						if pr.ID == old.ID && pr.Host == old.Host {
							pr.Conversations = append([]*viewmodel.Conversation{cv}, pr.Conversations...)
							retained = true
							break
						}
					}
					if !retained {
						d.Unassigned = append([]*viewmodel.Conversation{cv}, d.Unassigned...)
					}
				} else {
					d.Unassigned = append([]*viewmodel.Conversation{cv}, d.Unassigned...)
				}
			}
		}
	}
	retain(a.Data.Unassigned)
	for _, p := range a.Data.Projects {
		retain(p.Conversations)
	}
	a.Data = d
	a.Panel.Data = d.Workspace
	a.Sidebar.Data = d
	if d.Find(a.Sidebar.Selected) == nil {
		a.Sidebar.Selected = ""
		if ids := a.Sidebar.Order(); len(ids) > 0 {
			a.Sidebar.Selected = ids[0]
		}
	} else if node := a.Sidebar.SelectedNode(); node != "" && d.FindOn(node, a.Sidebar.Selected) == nil {
		// The chosen host no longer lists it; another host's of its ID stays
		// selected by ID, as before.
		a.Sidebar.SelectOn("", a.Sidebar.Selected)
	}
	a.prunePanes()
	if a.Preview {
		a.hosts = nil
	}
}

// SetLocalHost supplies current local overview data without preview metrics.
func (a *App) SetLocalHost(h *host.Host) { a.hosts = map[string]*host.Host{h.ID: h} }

func (a *App) SetHosts(hosts map[string]*host.Host) { a.hosts = hosts }

func (a *App) SetHostPorts(id string, ports []host.Port) {
	if current := a.hosts[id]; current != nil {
		current.Ports = ports
	}
}

// SetWelcome uses the profile preference, independently of window UI state.
func (a *App) SetWelcome(seen bool) { a.Welcome.Seen, a.Welcome.Open = seen, !seen }
