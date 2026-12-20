package live

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A draft is a conversation of the desktop alone until its first send creates
// the Node session. It stays in the shell's data, which shows it, and out of
// the navigation column, which lists sessions.

func unsentDraft(cv *viewmodel.Conversation) bool {
	return cv != nil && strings.HasPrefix(cv.ID, "draft/")
}

func (r *Runtime) mostRecentProject() *viewmodel.Project {
	root := r.localRuntime()
	if root == nil || root.App == nil || root.App.Data == nil {
		return nil
	}
	return root.App.Data.MostRecentProject(r.controller.Target().String())
}

// StartNewConversation opens the fresh unsent conversation view on the local
// runtime so a relaunched window starts on New conversation instead of old tabs.
func (r *Runtime) StartNewConversation() {
	r = r.localRuntime()
	r.pendingSession, r.pendingSessionNode = "", ""
	project := r.mostRecentProject()
	node := r.controller.Target().String()
	if project != nil {
		node = project.Host
	}
	cv := r.draftIn(project, node)
	r.openDraft(cv, project)
	r.App.Composer(cv.ID).Focus()
}

// newDraft opens the unsent conversation of a location: the one it already
// has, with whatever was typed in it, otherwise a new one.
func (r *Runtime) newDraft(p *viewmodel.Project) {
	if p == nil {
		p = r.localRuntime().mostRecentProject()
	}
	r.openDraft(r.draftIn(p, ""), p)
}

func (r *Runtime) openDraftOn(node string) {
	cv := r.draftIn(nil, node)
	r.openDraft(cv, nil)
	r.App.OpenConversationOn(node, cv.ID)
	r.App.Composer(cv.ID).Focus()
}

// openFreshDraft preserves the execution location and gives the new conversation
// its own editor, even when a different unsent draft already occupies that location.
func (r *Runtime) openFreshDraft(node string, project *viewmodel.Project, worktreePath string) {
	root := r.localRuntime()
	cv := root.createDraftIn(project)
	cv.Node = node
	comp := root.App.Composer(cv.ID)
	comp.Host, comp.Worktree = node, worktreePath
	if project == nil {
		comp.Project = ""
	}
	root.openDraft(cv, project)
	root.App.OpenConversationOn(node, cv.ID)
	comp.Focus()
}

func (r *Runtime) draftLocation(project protocol.ProjectID, worktree protocol.WorktreeID) (*viewmodel.Project, string) {
	var location *viewmodel.Project
	if project != (protocol.ProjectID{}) {
		for _, p := range r.localRuntime().App.Data.Projects {
			if p.ID == project.String() && p.Host == r.controller.Target().String() {
				location = p
				break
			}
		}
	}
	if location == nil {
		return nil, ""
	}
	if worktree != (protocol.WorktreeID{}) {
		for _, tree := range r.snapshot().Worktrees {
			if tree.ID == worktree && tree.Project != nil && *tree.Project == project {
				return location, tree.Path
			}
		}
	}
	return location, ""
}

// Explicit tab and split creation needs an independent composer even while the
// location already has an unsent draft. Ordinary New session still reuses it.
func (r *Runtime) newConversationDraft(p *viewmodel.Project) {
	r = r.localRuntime()
	r.rememberDraftComposers()
	if p == nil {
		p = r.mostRecentProject()
	}
	node := ""
	if p == nil {
		if current := r.App.Data.Find(r.App.FocusedConversation()); current != nil {
			node = current.Node
		}
	}
	cv := r.createDraftIn(p)
	if node != "" {
		cv.Node = node
		comp := r.App.Composer(cv.ID)
		comp.Host = node
		if p == nil {
			comp.Project = ""
			comp.Worktree = ""
		}
	}
	r.openDraft(cv, p)
}

func (r *Runtime) openDraft(cv *viewmodel.Conversation, p *viewmodel.Project) {
	if p != nil {
		comp := r.App.Composer(cv.ID)
		comp.Host, comp.Project = p.Host, p.ID
		if comp.Worktree == "" && p.Branch != "" {
			comp.Worktree = p.Branch
		}
		r.App.Sidebar.Reveal(p.ID)
	}
	r.App.Page = shell.ConversationPage
	r.App.Sidebar.Selected = cv.ID
	r.invalidateSidebar()
	r.listSidebar()
}

func (r *Runtime) draftIn(p *viewmodel.Project, node string) *viewmodel.Conversation {
	return r.draftInWorktree(p, node, "")
}

func (r *Runtime) draftInWorktree(p *viewmodel.Project, node, path string) *viewmodel.Conversation {
	if list := r.draftList(p); list != nil {
		// An unmounted draft can still have an implicit checkout. As on
		// first send, an empty path means this project's main worktree.
		main := p != nil && path != "" && slices.ContainsFunc(p.Worktrees, func(tree viewmodel.Worktree) bool {
			return tree.Main && tree.Path == path
		})
		for _, current := range *list {
			// A submitted draft is becoming its session.
			if !unsentDraft(current) || node != "" && node != current.Node || r.draftSubmitted(current) {
				continue
			}
			if path == "" {
				return current
			}
			if checkout := r.App.Composer(current.ID).Worktree; checkout == path || main && checkout == "" {
				return current
			}
		}
	}
	cv := r.createDraftIn(p)
	if node != "" {
		cv.Node = node
		comp := r.App.Composer(cv.ID)
		comp.Host = node
		if p == nil {
			comp.Project = ""
			comp.Worktree = ""
		}
	}
	if path != "" {
		r.App.Composer(cv.ID).Worktree = path
	}
	return cv
}

func (r *Runtime) draftList(p *viewmodel.Project) *[]*viewmodel.Conversation {
	if p == nil {
		return &r.App.Data.Unassigned
	}
	for _, current := range r.App.Data.Projects {
		if current.ID == p.ID && current.Host == p.Host {
			return &current.Conversations
		}
	}
	return nil
}

func (r *Runtime) createDraftIn(p *viewmodel.Project) *viewmodel.Conversation {
	r.drafts++
	cv := &viewmodel.Conversation{Node: r.controller.Target().String(), ID: fmt.Sprintf("draft/%d", r.drafts), Updated: time.Now(), Created: int(^uint(0) >> 1)}
	if p != nil {
		cv.Node = p.Host
	}
	if r.openDrafts == nil {
		r.openDrafts = map[string]bool{}
	}
	r.openDrafts[cv.ID] = true
	if list := r.draftList(p); list != nil {
		*list = append([]*viewmodel.Conversation{cv}, *list...)
	}
	r.invalidateSidebar()
	return cv
}

// draftSubmitted reports whether a draft's session is being created on any
// Node, or a creation of it has an unknown outcome.
func (r *Runtime) draftSubmitted(cv *viewmodel.Conversation) bool {
	root := r.localRuntime()
	submitted := func(owner *Runtime) bool {
		_, captured := owner.conversationCreations[cv.ID]
		return captured || owner.conversationCreating[cv.ID]
	}
	if submitted(root) {
		return true
	}
	for _, bound := range root.bindings {
		if submitted(bound) {
			return true
		}
	}
	return false
}

func (r *Runtime) removeDraft(id string) {
	r = r.localRuntime()
	release := func(owner *Runtime) {
		if pending := owner.conversationCreations[id]; pending != nil {
			pending.releaseAdmission()
			delete(owner.conversationCreations, id)
			delete(owner.conversationCreating, id)
			owner.discardOutgoing(id)
		}
	}
	release(r)
	for _, bound := range r.bindings {
		release(bound)
	}
	remove := func(list []*viewmodel.Conversation) []*viewmodel.Conversation {
		out := list[:0]
		for _, cv := range list {
			if cv.ID != id {
				out = append(out, cv)
			}
		}
		return out
	}
	r.App.Data.Unassigned = remove(r.App.Data.Unassigned)
	for _, p := range r.App.Data.Projects {
		p.Conversations = remove(p.Conversations)
	}
	delete(r.openDrafts, id)
	r.applyConversationData(r.App.Data)
	r.App.ForgetSession(id)
}

func (r *Runtime) applyConversationData(data *viewmodel.Data) {
	app := r.App
	previous, selected := app.Data, app.Sidebar.Selected
	focused := app.FocusedConversation()
	target := panes.Target{Kind: panes.Session, ID: focused}
	var peers []panes.Target
	var terminals []shell.WorkspaceTerminal
	if focused != "" && data.Find(focused) == nil {
		if cv := previous.Find(focused); cv == nil || !unsentDraft(cv) {
			// Applying the data prunes the vanished pane, possibly dissolving its split.
			layout := app.Prefs()
			workspace := panes.Workspace{Groups: layout.Panes}
			peers, terminals = workspace.Members(target), layout.WorkspaceTerminals
		}
	}
	app.ApplyData(data)
	// A background selection change would make the shell leave the current
	// resource page or terminal. Keep it until a conversation needs selection.
	app.Sidebar.Selected = selected
	r.invalidateSidebar()
	r.listSidebar()
	r.selectPendingSession()
	if app.Page != shell.ConversationPage || data.Find(app.Sidebar.Selected) != nil {
		return
	}
	defer r.fallBackSelection(app.Sidebar.Selected)
	for _, peer := range peers {
		if peer == target {
			continue
		}
		switch peer.Kind {
		case panes.Session:
			if previous.Find(peer.ID) != nil && data.Find(peer.ID) != nil {
				app.Sidebar.Selected = peer.ID
				return
			}
		case panes.Terminal:
			if i := slices.IndexFunc(terminals, func(t shell.WorkspaceTerminal) bool { return t.ID == peer.ID }); i >= 0 {
				app.OpenWorkspaceTerminal(peer.ID, terminals[i].Title)
				return
			}
		}
	}
	if old := previous.Find(focused); old != nil && !unsentDraft(old) && focused == selected {
		project := previous.ProjectHolding(old)
		path := old.WorktreePath
		if project != nil && r.draftList(project) == nil {
			project, path = nil, ""
		}
		// Projection updates can temporarily hide a session during an unresolved
		// removal. Resume the location's draft without opening a permanent tab.
		r.openDraft(r.draftInWorktree(project, old.Node, path), project)
		return
	}
	r.ensureConversationSelection()
}

func (r *Runtime) ensureConversationSelection() {
	app := r.App
	selected := app.Sidebar.Selected
	if app.Page != shell.ConversationPage || app.Data.Find(selected) != nil {
		return
	}
	defer r.fallBackSelection(selected)
	focused := app.FocusedConversation()
	if focused == "" && selected != "" {
		// An independent terminal owns the main workspace.
		return
	}
	if app.Data.Find(focused) != nil {
		app.Sidebar.Selected = focused
	} else if ids := app.Sidebar.Order(); len(ids) > 0 {
		app.Sidebar.Selected = ids[0]
	} else {
		r.newDraft(nil)
	}
}

type sidebarCacheKey struct {
	data      *viewmodel.Data
	delivered uint64
	stateHash uint64
}

type sidebarCacheState struct {
	valid  bool
	key    sidebarCacheKey
	result *viewmodel.Data
}

func (r *Runtime) invalidateSidebar() {
	if root := r.localRuntime(); root != nil {
		root.sidebarCache.valid = false
	}
}

func sidebarOwnerHash(owner *Runtime) uint64 {
	snap := owner.snapshot()
	node := owner.controller.Target().String()
	h := catalogMixString(catalogHashOffset, node)
	h = catalogMixU64(h, snap.Cursor)
	h = catalogMixU64(h, uint64(len(snap.Sessions)))
	var admittedXOR uint64
	for _, session := range owner.admittedSessions {
		if isOwnedConversation(session) {
			eh := catalogMixString(catalogHashOffset, node)
			eh = catalogMixBytes(eh, session.ID[:])
			admittedXOR ^= eh
		}
	}
	return catalogMixU64(h, admittedXOR)
}

// isOwnedConversation reports whether a session belongs to a dedicated surface
// (plugin assistant, connection resource, or explicit association such as Bot
// or group chat) and therefore stays out of ordinary sidebar navigation.
func isOwnedConversation(session protocol.Session) bool {
	return session.Config.Assistant != nil || session.Config.Resource != nil || session.Association != nil
}

// listSidebar excludes drafts, resource/plugin assistants, and independently
// associated conversations from ordinary navigation. The shell keeps them in
// App.Data for embedded views and explicit session links.
func (r *Runtime) listSidebar() {
	root := r.localRuntime()
	stateHash := sidebarOwnerHash(root)
	var bindingsXOR uint64
	for id, owner := range root.bindings {
		bh := catalogMixString(catalogHashOffset, id)
		bh = catalogMixU64(bh, sidebarOwnerHash(owner))
		bindingsXOR ^= bh
	}
	stateHash = catalogMixU64(stateHash, uint64(len(root.bindings)))
	stateHash = catalogMixU64(stateHash, bindingsXOR)
	cacheKey := sidebarCacheKey{
		data:      r.App.Data,
		delivered: root.delivered,
		stateHash: stateHash,
	}
	if root.sidebarCache.valid && root.sidebarCache.key == cacheKey {
		r.App.Sidebar.Data = root.sidebarCache.result
		return
	}
	type key struct{ node, session string }
	owned := map[key]bool{}
	collect := func(owner *Runtime) {
		node := owner.controller.Target().String()
		add := func(session protocol.Session) {
			if isOwnedConversation(session) {
				owned[key{node, session.ID.String()}] = true
			}
		}
		for _, session := range owner.snapshot().Sessions {
			add(session)
		}
		// First admission may reach the mounted view before its snapshot.
		for _, session := range owner.admittedSessions {
			add(session)
		}
	}
	collect(root)
	for _, owner := range root.bindings {
		collect(owner)
	}
	excluded := func(cv *viewmodel.Conversation) bool {
		return unsentDraft(cv) || owned[key{cv.Node, cv.ID}]
	}
	data := r.App.Data
	listed := *data
	listed.Unassigned = slices.DeleteFunc(slices.Clone(data.Unassigned), excluded)
	hidden := len(listed.Unassigned) != len(data.Unassigned)
	listed.Projects = slices.Clone(data.Projects)
	for index, project := range listed.Projects {
		if slices.ContainsFunc(project.Conversations, excluded) {
			copied := *project
			copied.Conversations = slices.DeleteFunc(slices.Clone(project.Conversations), excluded)
			listed.Projects[index] = &copied
			hidden = true
		}
	}
	if !hidden {
		r.App.Sidebar.Data = data
		root.sidebarCache = sidebarCacheState{valid: true, key: cacheKey, result: data}
		return
	}
	r.App.Sidebar.Data = &listed
	root.sidebarCache = sidebarCacheState{valid: true, key: cacheKey, result: &listed}
}

func draftHasInput(comp *composer.State) bool {
	return comp != nil && (comp.Draft != "" || len(comp.Attachments) != 0 || len(comp.References) != 0 || comp.Dictation.Phase != composer.Idle)
}

// pruneDrafts drops abandoned New session drafts with no input to keep.
func (r *Runtime) pruneDrafts() {
	for id, discardable := range r.openDrafts {
		cv := r.App.Data.Find(id)
		if cv == nil {
			// The draft became its session, or was removed.
			delete(r.openDrafts, id)
			continue
		}
		if !discardable {
			continue
		}
		if r.draftSubmitted(cv) {
			// A failed first send can leave recovery input after the request
			// settles and the visible editor is cleared.
			r.openDrafts[id] = false
			continue
		}
		if id == r.App.Sidebar.Selected || r.draftsShown[id] {
			continue
		}
		comp := r.App.Composer(id)
		if draftHasInput(comp) {
			continue
		}
		layout := r.App.Prefs()
		workspace := panes.Workspace{Groups: layout.Panes}
		target := panes.Target{Kind: panes.Session, ID: id}
		if workspace.Group(target) >= 0 || slices.Contains(layout.Tabs, target) {
			continue
		}
		r.removeDraft(id)
		r.releaseDraftComposer(id)
	}
}

func (r *Runtime) releaseDraftComposer(id string) {
	if r.App == nil {
		return
	}
	r.releaseComposerMetadata(id, r.App.DropComposer(id))
}

func (r *Runtime) releaseComposerMetadata(id string, comp *composer.State) {
	release := func(owner *Runtime) {
		if comp != nil && comp.Host != "" && !strings.HasPrefix(id, "draft/") && owner.controller != nil && owner.controller.Target().String() != comp.Host {
			return
		}
		delete(owner.composerCatalogs, id)
		delete(owner.composerInitialized, id)
		delete(owner.composerObserved, id)
		delete(owner.composerObservedConfig, id)
		delete(owner.composerRevisions, id)
		owner.clearComposerBase(comp)
		delete(owner.sessionBases, comp)
		if owner.teams != nil {
			delete(owner.teams.composers, id)
		}
	}
	release(r)
	delete(r.localRuntime().usage.dictated, comp)
	for _, bound := range r.bindings {
		release(bound)
	}
}
