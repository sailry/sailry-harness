package live

import (
	"fmt"
	"sort"
	"strings"
	"time"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (p *workspaceProject) readDiff(relative, scope string) {
	if p.turnView != nil {
		if relative != "" && relative != ":changes" && p.panel.Git.UsesFileDiff(relative) {
			p.readFile(relative)
			p.readTurnHunks(relative)
		}
		return
	}
	if p.git.ReadDiff != nil {
		p.git.ReadDiff(relative, scope)
	}
}

// readSessionResources reloads every session resource after a session change
// or a refresh.
func (p *workspaceProject) readSessionResources() {
	if p.session == (protocol.SessionID{}) {
		return
	}
	p.readArtifacts(p.session, nil, nil)
	if state, ok := p.runtime.conversationState(p.session); ok {
		p.readPageResources(state.Snapshot.Page)
	}
}

// readPageResources loads checkpoint summaries for newly observed completed runs.
func (p *workspaceProject) readPageResources(page protocol.ConversationPage) {
	if page.Session == (protocol.SessionID{}) {
		return
	}
	cp := p.pageCheckpoints(page)
	contiguous := page.NextBefore == nil || cp.cursor == *page.NextBefore
	for _, run := range page.Runs {
		if contiguous && run.Joined == nil && checkpointRunFinished(run.Status) {
			cp.covered = max(cp.covered, run.Sequence)
		}
		p.readRunResources(page.Session, run)
	}
}

// Rewrites invalidate both the summary and outstanding reads. Appending a
// turn leaves the structural revision unchanged.
func (p *workspaceProject) pageCheckpoints(page protocol.ConversationPage) *workspaceCheckpoints {
	cp := p.sessionCheckpoints(page.Session)
	if page.Revision != 0 && cp.revision != 0 && page.Revision != cp.revision {
		delete(p.checkpointSessions, page.Session)
		cp = p.sessionCheckpoints(page.Session)
		if p.session == page.Session {
			p.data.Checkpoints = nil
		}
	}
	if page.Revision != 0 {
		cp.revision = page.Revision
	}
	return cp
}

// covered is a contiguous prefix, not just the most recent turn seen. If new
// turns filled the entire head page while away, page only as far as the overlap.
func (p *workspaceProject) ensureCheckpointHistory(session protocol.SessionID, page protocol.ConversationPage) {
	if p.session != session || page.Session != session || session == (protocol.SessionID{}) {
		return
	}
	cp := p.pageCheckpoints(page)
	if cp.scanning || cp.historyFailed {
		return
	}
	if page.NextBefore == nil || cp.cursor == *page.NextBefore {
		return
	}
	head, overlap := cp.boundary(page)
	if overlap {
		cp.covered = max(cp.covered, head)
		cp.cursor = *page.NextBefore
		return
	}
	cp.scanning = true
	p.readOlderResources(session, page.NextBefore, cp, head, *page.NextBefore)
}

func (cp *workspaceCheckpoints) boundary(page protocol.ConversationPage) (head uint64, overlap bool) {
	for i := range page.Runs {
		run := &page.Runs[i]
		if run.Joined != nil {
			continue
		}
		if checkpointRunFinished(run.Status) {
			head = max(head, run.Sequence)
		}
		if page.NextBefore != nil && run.Turn == *page.NextBefore && run.Sequence > 0 && run.Sequence <= cp.covered {
			overlap = true
		}
	}
	return
}

// overviewChanges returns the session's stable file change summary for the
// overview card:
//  1. On a dedicated (non-main) Git worktree with live uncommitted changes,
//     use the worktree's net Git diff (captures all turns, subagents, and
//     shell edits without scroll-dependent drift).
//  2. Otherwise (committed worktree, shared main branch, or non-Git folder),
//     aggregate all non-undone checkpoints stored for this session across its
//     full history rather than only the currently scrolled transcript window.
func (p *workspaceProject) overviewChanges(session protocol.SessionID) []composer.OverviewChange {
	if p == nil {
		return nil
	}
	if !p.owner.Main && p.statusKnown && p.status.Kind != protocol.RepositoryKindDirectory {
		if p.turnView == nil && len(p.data.Changes) > 0 {
			out := make([]composer.OverviewChange, 0, len(p.data.Changes))
			for _, ch := range p.data.Changes {
				out = append(out, composer.OverviewChange{
					Path:    ch.Path,
					Added:   ch.Added,
					Removed: ch.Removed,
				})
			}
			return out
		}
		if p.git.Changes != nil {
			if live := ui.Untrack(p.git.Changes); live != nil && len(live.Recent) > 0 {
				out := make([]composer.OverviewChange, 0, len(live.Recent))
				for _, ch := range live.Recent {
					out = append(out, composer.OverviewChange{
						Path:    ch.Path,
						Added:   ch.Added,
						Removed: ch.Removed,
					})
				}
				return out
			}
		}
	}
	checkpoints := p.cachedCheckpoints(session)
	if checkpoints == nil {
		return nil
	}
	if !checkpoints.dirty || checkpoints.scanning {
		return checkpoints.overview
	}
	if (checkpoints.failed || checkpoints.historyFailed) && checkpoints.overview != nil {
		return checkpoints.overview
	}
	if len(p.loading) != 0 && p.checkpointReadsPending(checkpointReadPrefix(session)) {
		return checkpoints.overview
	}
	// Non-nil even when all changes were undone, so the empty result is reusable.
	out := []composer.OverviewChange{}
	at := map[string]int{}
	// checkpoints.history is newest-first; iterate oldest-first so each file's
	// Turn points to the latest turn that modified it.
	for idx := len(checkpoints.history) - 1; idx >= 0; idx-- {
		cp := checkpoints.history[idx]
		files, loaded := checkpoints.changes[cp.ID]
		if !loaded || len(files) == 0 {
			continue
		}
		undone := checkpoints.undone(cp.ID, p.owner.ID)
		if undone[""] {
			continue
		}
		for _, f := range files {
			if undone[f.Path] {
				continue
			}
			pos, seen := at[f.Path]
			if !seen {
				pos = len(out)
				at[f.Path] = pos
				out = append(out, composer.OverviewChange{Path: f.Path})
			}
			out[pos].Turn = cp.ID
			out[pos].Added += f.Added
			out[pos].Removed += f.Removed
		}
	}
	checkpoints.dirty = false
	checkpoints.overview = out
	return out
}

// The conversation only needs checkpoint badges for loaded turns. A full
// historical inventory belongs to the history and changes views.
func (p *workspaceProject) readCheckpointHistory(page protocol.ConversationPage) {
	app := p.runtime.App
	if page.NextBefore == nil {
		return
	}
	root := p.runtime.localRuntime()
	if app.ResourceCheckpointHistory() && root.shownResourceWorkspace() == p ||
		app.Page == shell.ConversationPage && app.PanelOpen && (app.Panel.Active.Kind == panel.History || app.Panel.Active.Kind == panel.Changes) {
		p.ensureCheckpointHistory(p.session, page)
	}
}

// resourcesLoading reports whether the session's checkpoints or documents
// are being read, so their tab shows a spinner instead of its empty state.
func (p *workspaceProject) resourcesLoading(kind panel.Kind) bool {
	session := p.session.String() + "/"
	prefixes := []string{checkpointReadPrefix(p.session), "older-resources/" + session}
	if kind == panel.Documents {
		prefixes = []string{"artifacts/" + p.session.String()}
	}
	for key := range p.loading {
		for _, prefix := range prefixes {
			if strings.HasPrefix(key, prefix) {
				return true
			}
		}
	}
	return false
}
func (p *workspaceProject) sessionResourcesFrame() {
	if p.session == (protocol.SessionID{}) {
		return
	}
	state, ok := p.runtime.conversationState(p.session)
	if !ok {
		return
	}
	p.readCheckpointHistory(state.Snapshot.Page)
	var signature strings.Builder
	for _, run := range state.Snapshot.Page.Runs {
		signature.WriteString(run.Turn.String())
		signature.WriteString(string(run.Status))
	}
	for _, artifact := range state.Snapshot.Artifacts.Items {
		fmt.Fprintf(&signature, "%s/%d", artifact.ID.String(), artifact.Revision)
	}
	value := signature.String()
	if value != p.resourceSignature {
		p.resourceSignature = value
		p.readArtifacts(p.session, nil, nil)
		p.readPageResources(state.Snapshot.Page)
	}
}
func (p *workspaceProject) readOlderResources(session protocol.SessionID, before *protocol.TurnID, cp *workspaceCheckpoints, head uint64, cursor protocol.TurnID) {
	key := fmt.Sprintf("older-resources/%s/%d/%s", session.String(), cp.revision, before.String())
	p.read(key, protocol.Command{Kind: "read_conversation", Data: protocol.CommandReadConversationPayload{Session: session, Before: before, Limit: 100, CheckpointsOnly: true}}, func(c *ui.Context, out protocol.Output) {
		cp.scanning = false
		if p.checkpointSessions[session] != cp || !p.selectedSession(session) {
			return
		}
		history, ok := detail[protocol.ConversationHistory](out.Data)
		page := history.Page
		if !ok || page.Session != session || page.Revision != cp.revision || page.NextBefore != nil && *page.NextBefore == *before {
			cp.historyFailed = true
			return
		}
		p.readPageResources(page)
		if _, overlap := cp.boundary(page); page.NextBefore != nil && !overlap {
			cp.scanning = true
			p.readOlderResources(session, page.NextBefore, cp, head, cursor)
			return
		}
		cp.covered, cp.cursor = max(head, cp.covered), cursor
	}, func(*ui.Context, error) { cp.scanning = false; cp.historyFailed = true })
}
func checkpointRunFinished(status protocol.ConversationStatus) bool {
	return status != protocol.ConversationStatusQueued && status != protocol.ConversationStatusRunning && status != protocol.ConversationStatusStopping
}

func (p *workspaceProject) readRunResources(session protocol.SessionID, run protocol.ConversationRun) {
	if run.Worktree != p.owner.ID {
		return
	}
	if !checkpointRunFinished(run.Status) {
		return
	}
	checkpoints := p.sessionCheckpoints(session)
	if checkpoints.runs[run.Turn] == run.Status {
		return
	}
	checkpoints.runs[run.Turn] = run.Status
	title := run.Turn.String()
	if run.Input != nil && strings.TrimSpace(run.Input.Message.Text) != "" {
		title, _, _ = strings.Cut(run.Input.Message.Text, "\n")
		title = strings.Clone(title)
	}
	started := time.Time{}
	if run.StartedMs != nil {
		started = time.UnixMilli(*run.StartedMs)
	}
	p.readCheckpointPage(session, run.Turn, title, started, nil, nil)
}
func (p *workspaceProject) readArtifacts(session protocol.SessionID, after *protocol.ArtifactID, accumulated []protocol.ArtifactSummary) {
	key := "artifacts/" + session.String()
	if after != nil {
		key += "/" + after.String()
	}
	p.read(key, protocol.Command{Kind: "list_artifacts", Data: protocol.CommandListArtifactsPayload{Session: session, After: after, Limit: 64}}, func(c *ui.Context, out protocol.Output) {
		page, ok := detail[protocol.ArtifactPage](out.Data)
		if !ok || p.session != session {
			return
		}
		accumulated = append(accumulated, page.Items...)
		if page.NextAfter != nil {
			p.readArtifacts(session, page.NextAfter, accumulated)
			return
		}
		documents := []viewmodel.Document{}
		loaded := map[string]viewmodel.Document{}
		for _, old := range p.data.Documents {
			loaded[old.ID] = old
			if _, artifact := p.artifacts[old.ID]; !artifact {
				documents = append(documents, old)
			}
		}
		previous := p.artifacts
		p.artifacts = map[string]protocol.ArtifactSummary{}
		for _, artifact := range accumulated {
			if artifact.Kind != protocol.ArtifactKindDocument {
				continue
			}
			id := artifact.ID.String()
			p.artifacts[id] = artifact
			document := viewmodel.Document{ID: id, Title: artifact.Title, Text: artifact.Summary}
			if old, ok := previous[id]; ok && old.Revision == artifact.Revision {
				if value, exists := loaded[id]; exists {
					document.Text = value.Text
				}
			} else {
				delete(p.documents, id)
			}
			documents = append(documents, document)
		}
		p.data.Documents = documents
	})
}
func (p *workspaceProject) readDocument(id string) {
	artifact, exists := p.artifacts[id]
	if !exists {
		return
	}
	session := p.session
	revision := artifact.Revision
	if cached, ok := p.documents[id]; ok && cached == revision {
		return
	}
	p.documents[id] = revision
	p.read("artifact/"+id, protocol.Command{Kind: "read_artifact", Data: protocol.CommandReadArtifactPayload{ID: artifact.ID, Revision: &revision, Session: &session}}, func(c *ui.Context, out protocol.Output) {
		value, ok := detail[protocol.ArtifactContent](out.Data)
		if !ok {
			return
		}
		p.runtime.storeDocument(id, session, value)
		p.runtime.async(func() {
			text, err := htmltomarkdown.ConvertString(value.Html)
			p.runtime.enqueue(func(c *ui.Context) {
				if err != nil {
					p.runtime.reportKeys(c, err, "workspace_action_failed", "workspace_changed", "workspace_action_unknown")
					return
				}
				if p.session != session {
					return
				}
				for i := range p.data.Documents {
					if p.data.Documents[i].ID == id {
						p.data.Documents[i].Text = text
					}
				}
			})
		})
	})
}
func (p *workspaceProject) readCheckpointPage(session protocol.SessionID, turn protocol.TurnID, title string, started time.Time, before *protocol.CheckpointID, accumulated []protocol.ConversationCheckpointFile) {
	checkpoints := p.sessionCheckpoints(session)
	key := checkpointReadPrefix(session) + fmt.Sprint(checkpoints.revision) + "/" + turn.String()
	if before != nil {
		key += "/" + before.String()
	}
	p.read(key, protocol.Command{Kind: "list_file_checkpoints", Data: protocol.CommandListFileCheckpointsPayload{Session: session, Turn: turn, Before: before, Limit: 100}}, func(c *ui.Context, out protocol.Output) {
		if p.checkpointSessions[session] != checkpoints {
			return
		}
		value, ok := detail[protocol.ConversationCheckpointPage](out.Data)
		if !ok || value.Session != session || value.Turn != turn {
			checkpoints.failed = true
			return
		}
		for _, file := range value.Files {
			// The transcript and undo actions only need identifiers and paths.
			file.Outcome = protocol.RequestOutcome{}
			file.Before = nil
			file.After = protocol.ConversationCheckpointVersion{}
			accumulated = append(accumulated, file)
		}
		if value.Next != nil {
			p.readCheckpointPage(session, turn, title, started, value.Next, accumulated)
			return
		}
		checkpoints.recordFiles(turn.String(), accumulated)
		files := []string{}
		for _, file := range accumulated {
			if file.Worktree != p.owner.ID {
				continue
			}
			files = append(files, file.Path)
		}
		if len(files) == 0 {
			return
		}
		checkpoint := viewmodel.Checkpoint{ID: turn.String(), Turn: title, Time: started, Files: files}
		checkpoints.record(checkpoint)
		p.readCheckpointFigures(session, turn)
		if !p.selectedSession(session) {
			return
		}
		p.data.Checkpoints = checkpoints.history
		if relative := p.panel.Git.Change(); relative != "" && relative != ":changes" {
			p.readTurnHunks(relative)
		}
	}, func(*ui.Context, error) { checkpoints.failed = true })
}
func (p *workspaceProject) restore(_ *ui.Context, id string) {
	p.restoreTurn(p.session, id, "", func(bool) {})
}
func (p *workspaceProject) hunkReviewTurn(relative string) (protocol.TurnID, bool) {
	if selected, exists := p.reviewTurns[relative]; exists {
		return selected, true
	}
	checkpoints := p.checkpointSessions[p.session]
	if checkpoints == nil {
		return protocol.TurnID{}, false
	}
	for _, checkpoint := range p.data.Checkpoints {
		for _, file := range checkpoints.files[checkpoint.ID] {
			if file.Path == relative && file.Worktree == p.owner.ID {
				return file.Turn, true
			}
		}
	}
	return protocol.TurnID{}, false
}
func (p *workspaceProject) readTurnHunks(relative string) {
	session := p.session
	turn, found := p.hunkReviewTurn(relative)
	if !found {
		return
	}
	// Completed turns have immutable patches. Repainting a visible diff must
	// not start another database read after its previous read has settled.
	if review, ok := p.hunks[relative]; ok && review.Session == session && review.Turn == turn && review.Worktree == p.owner.ID && review.Path == relative {
		return
	}
	// A project is reused across sessions and turn reviews. A pending read
	// must neither suppress its successor nor replace a newer review.
	key := "hunks/" + session.String() + "/" + turn.String() + "/" + relative
	p.read(key, protocol.Command{Kind: "read_turn_hunks", Data: protocol.CommandReadTurnHunksPayload{Session: session, Turn: turn, Path: relative}}, func(c *ui.Context, out protocol.Output) {
		current, found := p.hunkReviewTurn(relative)
		if !found || current != turn || p.session != session {
			return
		}
		if value, ok := detail[protocol.ConversationCheckpointHunkReview](out.Data); ok && value.Session == session && value.Turn == turn && value.Worktree == p.owner.ID && value.Path == relative {
			p.hunks[relative] = value
			if git, ok := p.git.State.(interface{ GitDiffChanged(string) }); ok {
				git.GitDiffChanged(relative)
			}
		}
	})
}
func (p *workspaceProject) applyCheckpointHunk(c *ui.Context, relative string, displayed viewmodel.Hunk, action string) bool {
	review, exists := p.hunks[relative]
	matched := workspaceHunkMatch(displayed, review.Hunks)
	turn, found := p.hunkReviewTurn(relative)
	invalidReview := !exists || !found || review.Turn != turn || review.Path != relative || review.Session != p.session || review.Worktree != p.owner.ID || matched < 0
	if invalidReview && p.turnView == nil {
		return false
	}
	source, loaded := p.files[relative]
	if !loaded {
		p.readFile(relative)
	}
	if invalidReview || !loaded || source.Revision == nil || source.Truncated {
		p.runtime.reportKeys(c, &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "hunk source is not loaded"}, "workspace_action_failed", "workspace_changed", "workspace_action_unknown")
		return true
	}
	operation := protocol.ConversationCheckpointHunkOperationReject
	if action == "stage" {
		operation = protocol.ConversationCheckpointHunkOperationStage
	}
	selection := protocol.ConversationCheckpointHunkSelection{Session: p.session, Turn: review.Turn, Worktree: p.owner.ID, Path: relative, Hunk: review.Hunks[matched].ID, Operation: operation, ExpectedRevision: *source.Revision}
	if operation == protocol.ConversationCheckpointHunkOperationStage {
		selection.ExpectedIndex = p.status.IndexRevision
		selection.ExpectedHead = p.status.Head
	}
	p.runtime.executeScoped("hunk/"+relative, protocol.Command{Kind: "apply_turn_hunk", Data: selection}, func(c *ui.Context, out protocol.Output, err error) {
		if err != nil {
			p.runtime.reportKeys(c, err, "workspace_action_failed", "workspace_changed", "workspace_action_unknown")
			return
		}
		p.refresh()
		kit.Toast(c, kit.Done, i18n.T(c, "workspace_completed"))
	})
	return true
}

func workspaceHunkMatch(displayed viewmodel.Hunk, reviews []protocol.ConversationCheckpointHunk) int {
	wanted := viewmodel.DiffHunkFingerprint(displayed)
	if wanted == "" {
		return -1
	}
	matched := -1
	for index, review := range reviews {
		hunks := viewmodel.ParseDiff(review.Text)
		if len(hunks) == 1 && viewmodel.DiffHunkFingerprint(hunks[0]) == wanted {
			if matched >= 0 {
				return -1
			}
			matched = index
		}
	}
	return matched
}
func (p *workspaceProject) readCheckpointFigures(session protocol.SessionID, turn protocol.TurnID) {
	cp := p.sessionCheckpoints(session)
	key := checkpointReadPrefix(session) + fmt.Sprint(cp.revision) + "/" + turn.String() + "/diff"
	if p.loading[key] {
		return
	}
	p.loading[key] = true
	p.runtime.executeScoped("workspace-read/"+p.owner.ID.String()+"/"+key, protocol.Command{Kind: "read_turn_diff", Data: protocol.CommandReadTurnDiffPayload{Session: session, Turn: turn, StatsOnly: true}}, func(c *ui.Context, out protocol.Output, err error) {
		delete(p.loading, key)
		if p.checkpointSessions[session] != cp {
			return
		}
		if err != nil {
			cp.failed = true
			if faultCode(err) != protocol.ErrorCodeBusy {
				p.runtime.reportKeys(c, err, "workspace_action_failed", "workspace_changed", "workspace_action_unknown")
			}
			return
		}
		value, ok := detail[protocol.ConversationCheckpointTurnDiff](out.Data)
		if !ok || value.Session != session || value.Turn != turn {
			cp.failed = true
			return
		}
		cp.recordChanges(turn.String(), workspaceTurnSummary(value))
	})
}

func checkpointReadPrefix(session protocol.SessionID) string {
	return "checkpoints/" + session.String() + "/"
}

func (r *Runtime) pruneWorkspaceCheckpoints() {
	if r.workspace == nil {
		return
	}
	for id, project := range r.workspace.projects {
		for session := range project.checkpointSessions {
			if r.conversationSeen[session] || id == r.workspace.selected && session == r.workspace.session {
				continue
			}
			prefix := checkpointReadPrefix(session)
			if project.checkpointReadsPending(prefix) || project.checkpointSessions[session].scanning {
				continue
			}
			cp := project.checkpointSessions[session]
			if !cp.failed && !cp.historyFailed && len(cp.runs) <= recentCheckpointLimit && cp.fileCount <= recentCheckpointLimit {
				r.workspace.recentOverview(session, id, true).checkpoints = cp
			}
			delete(project.checkpointSessions, session)
			if project.session == session {
				project.data.Checkpoints = nil
			}
			for key := range project.failedReads {
				if strings.HasPrefix(key, prefix) || strings.HasPrefix(key, "older-resources/"+session.String()+"/") {
					delete(project.failedReads, key)
				}
			}
		}
	}
}

func (p *workspaceProject) checkpointReadsPending(prefix string) bool {
	for key := range p.loading {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// Checkpoint reads are shared by a session's transcript and history, but a
// worktree's details panel only presents the selected session's history.
type workspaceCheckpoints struct {
	revision, covered                      uint64
	cursor                                 protocol.TurnID
	scanning, failed, historyFailed, dirty bool
	fileCount                              int
	runs                                   map[protocol.TurnID]protocol.ConversationStatus
	files                                  map[string][]protocol.ConversationCheckpointFile
	changes                                map[string][]conversation.ChangedFile
	history                                []viewmodel.Checkpoint
	// Publish once per batch. Readers keep the previous immutable slice while
	// older pages, checkpoints and line counts are still arriving.
	overview []composer.OverviewChange
}

func (p *workspaceProject) sessionCheckpoints(session protocol.SessionID) *workspaceCheckpoints {
	checkpoints := p.cachedCheckpoints(session)
	if checkpoints == nil {
		if p.checkpointSessions == nil {
			p.checkpointSessions = map[protocol.SessionID]*workspaceCheckpoints{}
		}
		checkpoints = &workspaceCheckpoints{runs: map[protocol.TurnID]protocol.ConversationStatus{}, files: map[string][]protocol.ConversationCheckpointFile{}, changes: map[string][]conversation.ChangedFile{}}
		p.checkpointSessions[session] = checkpoints
	}
	return checkpoints
}

func (c *workspaceCheckpoints) recordFiles(turn string, files []protocol.ConversationCheckpointFile) {
	c.dirty = true
	c.fileCount += len(files) - len(c.files[turn])
	c.files[turn] = files
}

func (c *workspaceCheckpoints) record(checkpoint viewmodel.Checkpoint) {
	c.dirty = true
	checkpoint.Added, checkpoint.Removed = checkpointTotals(c.changes[checkpoint.ID])
	for i := range c.history {
		if c.history[i].ID == checkpoint.ID {
			c.history[i] = checkpoint
			return
		}
	}
	c.history = append(c.history, checkpoint)
	sort.SliceStable(c.history, func(i, j int) bool { return c.history[i].Time.After(c.history[j].Time) })
}

func (c *workspaceCheckpoints) recordChanges(turn string, changes []conversation.ChangedFile) {
	c.dirty = true
	c.changes[turn] = changes
	for i := range c.history {
		if c.history[i].ID == turn {
			c.history[i].Added, c.history[i].Removed = checkpointTotals(changes)
			return
		}
	}
}

func checkpointTotals(changes []conversation.ChangedFile) (added, removed int) {
	for _, file := range changes {
		added += file.Added
		removed += file.Removed
	}
	return added, removed
}
