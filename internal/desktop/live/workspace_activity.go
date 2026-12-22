package live

import (
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) draftWorkspaceSession(id string) (protocol.Session, bool) {
	if !strings.HasPrefix(id, "draft/") || r.pluginComposerView(id) == nil {
		return protocol.Session{}, false
	}
	comp := r.App.Composer(id)
	project := comp.Project
	if project == "" {
		// The draft's row may sit under another Host's project: that project
		// is not this Host's.
		if owner := r.App.Data.ProjectOf(id); owner != nil && (owner.Host == "" || owner.Host == r.controller.Target().String()) {
			project = owner.ID
			comp.Project = project
		}
	}
	if project == "" {
		return protocol.Session{}, false
	}
	var selected *protocol.Worktree
	for _, tree := range r.snapshot().Worktrees {
		if tree.Project == nil || tree.Project.String() != project {
			continue
		}
		if selected == nil && tree.Main {
			copy := tree
			selected = &copy
		}
		if tree.Path == comp.Worktree {
			copy := tree
			selected = &copy
			break
		}
	}
	for _, tree := range r.workspace.admitted {
		if tree.Project != nil && tree.Project.String() == project && tree.Path == comp.Worktree {
			copy := tree
			selected = &copy
			break
		}
	}
	if selected == nil {
		return protocol.Session{}, false
	}
	comp.Worktree = selected.Path
	return protocol.Session{Worktree: selected.ID, Project: selected.Project}, true
}
func (r *Runtime) projectWorkspaceComposer(cv *viewmodel.Conversation, comp *composer.State, ctx *composer.Context) {
	if r.workspace == nil {
		r.initWorkspace()
	}
	worktreeActions := r.localRuntime().worktreeActions
	ctx.NoWorktreeCreate = worktreeActions.Create == nil
	r.projectWorkspaceLocations()
	session, ok := r.session(cv.ID)
	if !ok {
		session, ok = r.draftWorkspaceSession(cv.ID)
	}
	var p *workspaceProject
	if ok {
		if worktree, found := r.workspaceWorktree(session.Worktree); found {
			p = r.workspaceFor(worktree)
		}
	}
	if p == nil {
		ctx.Repository = composer.Repository{Kind: composer.Unavailable}
		comp.ActivityCallbacks = nil
		return
	}
	if r.controller.Connected() {
		if !p.statusKnown {
			p.inspectGit()
		}
		if session.ID != (protocol.SessionID{}) {
			if state, observed := r.conversationState(session.ID); observed && state.Connected {
				p.readPageResources(state.Snapshot.Page)
			}
		}
	}
	for index := range ctx.Projects {
		for _, project := range r.App.Data.Projects {
			if project.ID == ctx.Projects[index].ID && project.Host == ctx.Projects[index].Host {
				ctx.Projects[index].Worktrees = nil
				for _, tree := range project.Worktrees {
					ctx.Projects[index].Worktrees = append(ctx.Projects[index].Worktrees, composer.Worktree{Branch: tree.Path, Main: tree.Main})
				}
			}
		}
	}
	ctx.Repository = composer.Repository{Kind: composer.Inspecting}
	if p.repositoryUnavailable || p.git.Inspect == nil {
		ctx.Repository.Kind = composer.Unavailable
	}
	if p.statusKnown {
		kind := composer.Git
		if p.status.Kind == protocol.RepositoryKindDirectory {
			kind = composer.Directory
		}
		ctx.Repository = composer.Repository{Kind: kind, Branch: branchLabel(p.status.Branch, p.status.Head)}
		// A new conversation's start page shows no status strip: the
		// worktree's changes belong to the conversations working in it.
		switch {
		case unsentDraft(cv):
		case p.git.Badge != nil:
			ctx.Activity.ResourceBadge = p.git.Badge()
		case p.git.Changes != nil:
			// The host publishes inspect results through the window queue.
			// Project a snapshot; never subscribe the whole session to Git.
			ctx.Activity.Changes = ui.Untrack(p.git.Changes)
		}
		if kind == composer.Git && p.git.Checkout != nil && session.Project != nil {
			if ctx.NoWorktreeCreate {
				ctx.PackageBranch = true
				ctx.CheckoutKey = func() any {
					git := r.gitComposerContext(cv.ID, comp, session, p, !ctx.Readonly)
					return struct {
						workspace            *workspaceProject
						composer             *composer.State
						id, base             string
						draft, enabled, fork bool
					}{p, comp, cv.ID, git.Base, git.Draft, git.Enabled, git.ForkBase != nil}
				}
				ctx.CheckoutControl = func(c *ui.Context, inMenu bool) {
					p.git.Checkout(c, inMenu, r.gitComposerContext(cv.ID, comp, session, p, !ctx.Readonly))
				}
			} else if worktreeActions.BranchOptions != nil && session.ID != (protocol.SessionID{}) {
				ctx.WorktreeOptions = func(c *ui.Context, menu *kit.Menu) {
					if refs, ok := p.git.State.(interface{ ObserveGitRefs() }); ok {
						refs.ObserveGitRefs()
					}
					git := r.gitComposerContext(cv.ID, comp, session, p, !ctx.Readonly)
					if git.ForkBase != nil && git.Enabled {
						worktreeActions.BranchOptions(c, menu, p.data.Repo.Branches, git.ForkBase)
					}
				}
			}
		}
	}
	id := cv.ID
	comp.ActivityCallbacks = &composer.ActivityCallbacks{WorktreeEnabled: func() bool { return r.canMoveWorkspace(id, comp) }, Worktree: func(c *ui.Context, path string) {
		workspace := p.workflowConversationWorkspace(id, comp)
		if selectLocation := r.localRuntime().worktreeActions.Select; selectLocation != nil {
			selectLocation(workspace, c, path)
		} else if tree, ok := p.registeredLocation(path); ok && workspace.CanSelectLocation() {
			workspace.SelectLocation(c, tree)
		}
	}, WorktreeLabel: func(relative string) string {
		for _, project := range r.App.Data.Projects {
			if project.ID != comp.Project || project.Host != "" && project.Host != r.controller.Target().String() {
				continue
			}
			for _, tree := range project.Worktrees {
				if tree.Path == relative && tree.Branch != "" {
					return tree.Branch
				}
			}
		}
		return relative
	}}
	checkpoints := p.checkpointSessions[session.ID]
	if checkpoints == nil {
		return
	}
	for index := range cv.Turns {
		turn := &cv.Turns[index]
		changes, loaded := checkpoints.changes[turn.ID]
		if !loaded {
			turn.Reply.Changes = nil
			continue
		}
		turn.Reply.Changes = &conversation.Changes{Files: changes, Undone: checkpoints.undone(turn.ID, p.owner.ID)}
	}
}

// branchLabel is the branch, or the short head of a detached checkout.
func branchLabel(branch, head *string) string {
	if label := workspaceString(branch); label != "" {
		return label
	}
	value := workspaceString(head)
	return value[:min(7, len(value))]
}

func (r *Runtime) projectWorkspaceLocations() {
	snapshot := r.snapshot()
	var host [2 * len(snapshot.Node)]byte
	hex.Encode(host[:], snapshot.Node[:])
	readLocations := r.localRuntime().projectLocations
	for _, tree := range snapshot.Worktrees {
		delete(r.workspace.admitted, tree.ID)
	}
	for _, project := range r.App.Data.Projects {
		if project.Host != "" && project.Host != string(host[:]) {
			continue
		}
		id, err := protocol.ParseProjectID(project.ID)
		if err != nil {
			continue
		}
		var main *workspaceProject
		for _, tree := range snapshot.Worktrees {
			if tree.Main && tree.Project != nil && *tree.Project == id {
				main = r.workspaceFor(tree)
				break
			}
		}
		if main == nil {
			continue
		}
		if readLocations != nil && !main.locationsLoaded {
			main.locationsLoaded = true
			readLocations(main.projectLocationReader())
		}

		// A live status takes precedence even for a path not yet listed.
		labels := make(map[string]string)
		var mainStatus bool
		for _, cached := range r.workspace.projects {
			if !cached.statusKnown || cached.owner.Project == nil || *cached.owner.Project != id {
				continue
			}
			label := branchLabel(cached.status.Branch, cached.status.Head)
			labels[cached.owner.Path] = label
			if cached.owner.Main {
				project.Branch, mainStatus = label, true
			}
		}
		projectWorktreeLabels(project, main.worktrees.Entries, labels, mainStatus)
	}
}

// Compare final labels before replacing the worktrees. The previous slice
// may still be shared by another view, so never edit it in place.
func projectWorktreeLabels(project *viewmodel.Project, entries []protocol.GitWorktree, labels map[string]string, mainStatus bool) {
	previous := project.Worktrees
	n := len(entries)
	if n == 0 {
		n = len(previous)
	}
	var next []viewmodel.Worktree
	if n != len(previous) {
		next = make([]viewmodel.Worktree, n)
	}
	for i := range n {
		var row viewmodel.Worktree
		if len(entries) == 0 {
			row = previous[i]
		} else {
			tree := &entries[i]
			row = viewmodel.Worktree{Branch: branchLabel(tree.Branch, tree.Head), Path: tree.Path, Main: tree.Main}
		}
		if label, ok := labels[row.Path]; ok {
			row.Branch = label
		} else {
			if row.Branch == "" {
				row.Branch = row.Path
			}
			labels[row.Path] = row.Branch
		}
		if row.Main && len(entries) != 0 && !mainStatus {
			project.Branch = row.Branch
		}
		if next == nil && row != previous[i] {
			next = make([]viewmodel.Worktree, n)
			copy(next, previous[:i])
		}
		if next != nil {
			next[i] = row
		}
	}
	if next != nil {
		project.Worktrees = next
	}
	for _, cv := range project.Conversations {
		if label, ok := labels[cv.WorktreePath]; ok {
			cv.Worktree = label
		}
	}
}

// workspaceTurnReview retains the user's latest navigation intent while a
// turn diff loads. Repeating a pending turn may select another file of it.
type workspaceTurnReview struct {
	turn protocol.TurnID
	path string
}

func (r *Runtime) ensureSessionWorkspace(session protocol.Session) *workspaceProject {
	if r.workspace == nil {
		r.initWorkspace()
	}
	worktree, found := r.workspaceWorktree(session.Worktree)
	if !found {
		return nil
	}
	p := r.workspace.projects[worktree.ID]
	if p == nil {
		p = r.workspaceFor(worktree)
	}
	p.owner = worktree
	if p.session != session.ID {
		p.session = session.ID
		p.turnView = nil
		p.reviewTarget = nil
		p.reviewTurns = map[string]protocol.TurnID{}
	}
	return p
}

func (r *Runtime) openWorkspaceChange(x *conversationActions, relative string) {
	session, ok := r.session(x.cv.ID)
	if !ok {
		return
	}
	if x.resourceSource != nil {
		p := r.ensureSessionWorkspace(session)
		if p == nil {
			return
		}
		p.turnView = nil
		p.reviewTarget = nil
		p.reviewTurns = map[string]protocol.TurnID{}
		p.resetWorkingChanges()
		p.panel.DiffOpen(relative, "all")
		tab := panel.Tab{Kind: panel.Changes, ID: relative}
		if r.App.OpenScopedPanel(x.resourceSource.host, func(ps *panel.State) {
			r.App.SetModulePanelProject(x.resourceSource.host, p.panel)
			ps.BindProject(p.panel)
			ps.Show(tab)
		}) {
			x.resourceSource.track(tab)
		}
		return
	}
	r.App.Sidebar.Selected = x.cv.ID
	r.workspaceFrame(nil)
	p := r.workspace.projects[session.Worktree]
	if p == nil {
		return
	}
	p.turnView = nil
	p.reviewTarget = nil
	p.reviewTurns = map[string]protocol.TurnID{}
	p.resetWorkingChanges()
	p.panel.DiffOpen(relative, "all")
	r.App.ShowConversationTab(x.cv.ID, panel.Tab{Kind: panel.Changes, ID: relative})
}
func (r *Runtime) reviewWorkspaceTurn(x *conversationActions, turn, path string) {
	session, ok := r.session(x.cv.ID)
	if !ok {
		return
	}
	id, err := protocol.ParseTurnID(turn)
	if err != nil {
		return
	}
	source := x.resourceSource
	var p *workspaceProject
	if source != nil {
		p = r.ensureSessionWorkspace(session)
	} else {
		r.App.Sidebar.Selected = x.cv.ID
		r.workspaceFrame(nil)
		p = r.workspace.projects[session.Worktree]
	}
	if p == nil {
		return
	}
	p.reviewTarget = &workspaceTurnReview{turn: id, path: path}
	key := "review-turn/" + session.ID.String() + "/" + turn
	// A click is an explicit retry, not a frame-driven refresh. Keep the
	// in-flight guard so repeated clicks still share the latest target.
	delete(p.failedReads, key)
	p.read(key, protocol.Command{Kind: "read_turn_diff", Data: protocol.CommandReadTurnDiffPayload{Session: session.ID, Turn: id}}, func(c *ui.Context, out protocol.Output) {
		value, ok := detail[protocol.ConversationCheckpointTurnDiff](out.Data)
		if !ok || p.session != session.ID || p.reviewTarget == nil || p.reviewTarget.turn != id {
			return
		}
		if source != nil {
			if !r.resourceSourceAlive(source) {
				return
			}
		} else if r.App.Sidebar.Selected != session.ID.String() || r.selectedRuntime() != r {
			return
		}
		changes := workspaceTurnFiles(value)
		p.sessionCheckpoints(session.ID).recordChanges(turn, workspaceTurnSummary(value))
		p.turnView = &id
		p.data.Changes = changes
		if git, ok := p.git.State.(interface{ GitReviewChanged() }); ok {
			git.GitReviewChanged()
		}
		clear(p.reviewTurns)
		for _, file := range changes {
			p.reviewTurns[file.Path] = id
		}
		target := p.reviewTarget.path
		if target == "" {
			target = ":changes"
		}
		if target != ":changes" {
			p.panel.DiffOpen(target, "all")
		} else {
			p.panel.Git.Show(target)
		}
		tab := panel.Tab{Kind: panel.Changes, ID: target}
		if source != nil {
			if r.App.OpenScopedPanel(source.host, func(ps *panel.State) {
				r.App.SetModulePanelProject(source.host, p.panel)
				ps.BindProject(p.panel)
				ps.Show(tab)
			}) {
				source.track(tab)
			}
			return
		}
		r.App.ShowConversationTab(session.ID.String(), tab)
	})
}

// The transcript keeps only the path and totals. The review tab owns diff lines.
func workspaceTurnSummary(value protocol.ConversationCheckpointTurnDiff) []conversation.ChangedFile {
	changes := make([]conversation.ChangedFile, 0, len(value.Files))
	for _, file := range value.Files {
		changes = append(changes, conversation.ChangedFile{Path: file.Path, Added: int(file.Additions), Removed: int(file.Deletions)})
	}
	return changes
}
func workspaceTurnFiles(value protocol.ConversationCheckpointTurnDiff) []viewmodel.FileChange {
	changes := make([]viewmodel.FileChange, 0, len(value.Files))
	for _, file := range value.Files {
		change := viewmodel.FileChange{
			Path: file.Path, Status: "M", Unstaged: "M", Hunks: viewmodel.ParseDiff(file.Text),
			Diff:  viewmodel.DiffState{Scope: "all", Binary: file.Binary, Partial: file.Truncated},
			Added: int(file.Additions), Removed: int(file.Deletions),
		}
		changes = append(changes, change)
	}
	return changes
}
func (r *Runtime) undoWorkspaceTurn(x *conversationActions, turn, relative string) {
	session, ok := r.session(x.cv.ID)
	if !ok {
		return
	}
	r.App.Sidebar.Selected = x.cv.ID
	r.workspaceFrame(nil)
	p := r.workspace.projects[session.Worktree]
	if p == nil {
		return
	}
	target := relative
	if target == "" {
		target = x.cv.Title
	}
	r.enqueue(func(c *ui.Context) {
		// Opening History keeps the existing confirmation visible without inventing a new surface.
		r.App.ShowConversationTab(session.ID.String(), panel.Tab{Kind: panel.History})
		p.panel.Confirm("turn_changes_undo_all", target, func(done func(bool)) { p.restoreTurn(session.ID, turn, relative, done) }, "workspace_restore_confirm")
	})
}

// undone reads the card's state from the Node's checkpoint list: a file is
// undone once every change the turn made to it was restored, and the turn
// (the empty path) once every file is. It is the same after a restart, a
// session switch and on another controller.
func (c *workspaceCheckpoints) undone(turn string, worktree protocol.WorktreeID) map[string]bool {
	// Most turns have no restored files. Avoid building and then deleting
	// a map for every such turn on every overview frame.
	files := c.files[turn]
	if !slices.ContainsFunc(files, func(f protocol.ConversationCheckpointFile) bool {
		return f.Worktree == worktree && f.Restored
	}) {
		return nil
	}
	var out map[string]bool
	all := false
	for _, file := range files {
		if file.Worktree != worktree {
			continue
		}
		if out == nil {
			out, all = map[string]bool{}, true
		}
		if restored, seen := out[file.Path]; !seen || restored {
			out[file.Path] = file.Restored
		}
	}
	for path, restored := range out {
		if !restored {
			delete(out, path)
			all = false
		}
	}
	if all {
		out[""] = true
	}
	return out
}

func (c *workspaceCheckpoints) markRestored(turn, relative string, worktree protocol.WorktreeID) {
	for i := range c.files[turn] {
		file := &c.files[turn][i]
		if file.Worktree == worktree && (relative == "" || file.Path == relative) {
			file.Restored = true
			c.dirty = true
		}
	}
}

func (p *workspaceProject) restoreTurn(session protocol.SessionID, turn, relative string, done func(bool)) {
	checkpoints := p.checkpointSessions[session]
	commands := []protocol.Command{}
	if checkpoints != nil {
		for _, file := range checkpoints.files[turn] {
			if file.Worktree == p.owner.ID && (relative == "" || file.Path == relative) {
				commands = append(commands, protocol.Command{Kind: "restore_file_checkpoint", Data: protocol.CommandRestoreFileCheckpointPayload{Session: session, Checkpoint: file.ID, Worktree: p.owner.ID}})
			}
		}
	}
	if len(commands) == 0 {
		p.runtime.enqueue(func(c *ui.Context) {
			p.workspaceError(c, protocol.ErrorCodeNotFound, "turn checkpoints are unavailable")
		})
		done(false)
		return
	}
	// The Node answers a file that is already restored as restored, so an Undo
	// repeated after a failure, a session switch or a restart continues where
	// the earlier one stopped and then marks the card.
	encoded, err := json.Marshal(commands)
	if err != nil {
		done(false)
		return
	}
	key := string(encoded)
	batch := p.restoreBatches[key]
	if batch == nil {
		batch = &fileBatch{}
		if p.restoreBatches == nil {
			p.restoreBatches = map[string]*fileBatch{}
		}
		p.restoreBatches[key] = batch
	}
	p.fileCommandsFinish(batch, commands, done, func() {
		delete(p.restoreBatches, key)
		// The Node answered every restore; its list says the same when read again.
		if current := p.cachedCheckpoints(session); current != nil {
			current.markRestored(turn, relative, p.owner.ID)
		}
		p.refresh()
	})
}
func (r *Runtime) projectWorktree(project *viewmodel.Project, relative string) (protocol.Worktree, bool) {
	matches := func(worktree protocol.Worktree) bool {
		return worktree.Project != nil && worktree.Project.String() == project.ID &&
			(relative == "" && worktree.Main || relative != "" && worktree.Path == relative)
	}
	for _, worktree := range r.snapshot().Worktrees {
		if matches(worktree) {
			return worktree, true
		}
	}
	for _, worktree := range r.workspace.admitted {
		if matches(worktree) {
			return worktree, true
		}
	}
	return protocol.Worktree{}, false
}
