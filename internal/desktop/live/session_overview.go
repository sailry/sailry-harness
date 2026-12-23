package live

import (
	"context"
	"fmt"
	"maps"
	"math"
	"path"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// overviewLimit is how many asset groups one read of the overview asks for.
const overviewLimit = 20

// overviewRead owns a mounted session's header and composer projections. Its
// asset inventory belongs to one structural history revision, newest first.
type overviewRead struct {
	mounted     bool
	worktree    protocol.WorktreeID
	children    *liveChildProjection
	childModels map[protocol.SessionID]childModel
	approvals   map[string]approvalDetailProjection

	open bool
	// revision guards pagination; inventory also changes on canonical commits
	// that do not replace history. Draft and statistics frames affect neither.
	revision, inventory             uint64
	loaded                          bool
	loadedRevision, loadedInventory uint64
	groups                          []protocol.ConversationAssetsGroup
	before                          *uint64
	checkpoint                      string
	loading, failed                 bool
	// refreshing retains the last loaded inventory while history updates
	// trigger a background read. Initial reads, retries and paging stay visible.
	refreshing bool
	// generation names the read under way: a newer read or a close drops
	// an older one's result.
	generation uint64
	cancel     context.CancelFunc

	// Only mounted tiles own descriptors. Pixels and pending reads live in
	// the shared image cache and survive unrelated inventory updates.
	thumbnails       map[overviewThumbnailKey]overviewThumbnailBinding
	projection       *overviewProjection
	retryUnavailable bool
}

func (o *overviewRead) clearThumbnails() {
	for _, binding := range o.thumbnails {
		binding.release()
	}
	o.thumbnails = nil
}

func (o *overviewRead) cancelRead() {
	o.clearThumbnails()
	if o.cancel != nil {
		o.cancel()
		o.cancel = nil
	}
	o.generation++
	o.loading = false
}

// current reports whether the inventory covers the newest history.
func (o *overviewRead) current() bool {
	return o.loaded && o.loadedRevision == o.revision && o.loadedInventory == o.inventory
}

func (o *overviewRead) discardInventory() {
	o.clearThumbnails()
	o.projection = nil
	o.loaded, o.groups, o.before, o.checkpoint = false, nil, nil, ""
	o.loadedRevision, o.loadedInventory = 0, 0
}

func (r *Runtime) overviewReadFor(session protocol.SessionID) *overviewRead {
	if r.overviews == nil {
		r.overviews = map[protocol.SessionID]*overviewRead{}
	}
	read := r.overviews[session]
	if read == nil {
		read = &overviewRead{}
		r.overviews[session] = read
	}
	return read
}

// sessionOverview is the header's overview of conversation cv: the running
// subagents, the current turn's progress and cited pages from the
// transcript, and the Host's inventory of outputs and sources.
func (r *Runtime) sessionOverview(c *ui.Context, cv *viewmodel.Conversation) *composer.Overview {
	owner := r.conversationRuntime(cv, r.App.ComposerOn(cv.Node, cv.ID))
	if owner == nil {
		return &composer.Overview{}
	}
	if owner != r {
		return owner.sessionOverview(c, cv)
	}
	session, ok := r.session(cv.ID)
	if !ok {
		return &composer.Overview{}
	}
	read := r.overviewReadFor(session.ID)
	r.restoreInventory(session, read)
	view := &composer.Overview{Session: true}
	if catalog := r.composerCatalogs[cv.ID]; catalog != nil && catalog.meter.valid {
		view.Usage = catalog.meter.stats
	}
	connected := r.controller.Connected()
	var runs []protocol.ConversationRun
	var worktreeProject *workspaceProject
	if r.workspace != nil && session.Worktree != (protocol.WorktreeID{}) {
		worktreeProject = r.workspace.projects[session.Worktree]
	}
	if state, ready := r.conversationState(session.ID); ready {
		page := &state.Snapshot.Page
		runs = page.Runs
		roles := r.snapshot().Roles
		for target := range r.liveChildren(state) {
			child := target.Child
			if child.Run.Status != protocol.ConversationStatusRunning {
				continue
			}
			view.Children = append(view.Children, composer.OverviewChild{ID: target.Session.ID.String(),
				Name: liveChildTitle(page, target, c.Locale()), Status: "chat_running", Running: true, Avatar: childAvatar(roles, child)})
		}
		if page.Revision != 0 && (read.revision != page.Revision || read.inventory != state.InventoryVersion) {
			if read.revision != page.Revision {
				read.cancelRead()
			}
			read.failed = false
			read.revision, read.inventory = page.Revision, state.InventoryVersion
			if read.loaded && read.loadedRevision != read.revision {
				read.discardInventory()
			}
			if read.open && !read.current() {
				r.loadOverview(session.ID, read, false)
			}
		}
		if worktreeProject != nil && read.open {
			worktreeProject.ensureCheckpointHistory(session.ID, state.Snapshot.Page)
		}
	}
	if worktreeProject != nil {
		view.Changes = worktreeProject.overviewChanges(session.ID)
		if worktreeProject.git.Changes != nil {
			view.GitChanges = ui.Untrack(worktreeProject.git.Changes)
		}
	}
	// The current turn is the one running, or the last that started.
	current := -1
	for i := len(cv.Turns) - 1; i >= 0; i-- {
		status := cv.Turns[i].Reply.Status
		if cv.Turns[i].Compaction != nil || status == conversation.Queued {
			continue
		}
		if status.Active() {
			current = i
			break
		}
		if current < 0 {
			current = i
		}
	}
	if current >= 0 {
		turn := cv.Turns[current]
		view.Status = turn.Reply.Status
		view.Active = connected && turn.Reply.Status.Active()
		seen := map[string]bool{}
		cite := func(list []conversation.Citation) {
			for _, source := range list {
				if !seen[source.URI] {
					seen[source.URI] = true
					view.Citations = append(view.Citations, source)
				}
			}
		}
		for _, block := range turn.Reply.Blocks {
			if block.Kind == conversation.ProgressBlock {
				view.Steps = block.Steps
			}
			cite(block.Sources)
		}
		// Keep the session's latest progress visible across follow-up turns
		// that do not emit a new update_plan snapshot.
		if len(view.Steps) == 0 {
			for i := current - 1; i >= 0 && len(view.Steps) == 0; i-- {
				if cv.Turns[i].Compaction != nil {
					break
				}
				for j := len(cv.Turns[i].Reply.Blocks) - 1; j >= 0; j-- {
					if cv.Turns[i].Reply.Blocks[j].Kind == conversation.ProgressBlock && len(cv.Turns[i].Reply.Blocks[j].Steps) > 0 {
						view.Steps = cv.Turns[i].Reply.Blocks[j].Steps
						break
					}
				}
			}
		}
		cite(turn.Reply.Citations)
	}
	var delivery overviewDelivery
	if len(read.groups) != 0 {
		delivery = overviewDeliveryFor(runs, session.Activity.Run, cv.Turns, current)
	}
	projection := read.projectAssets(delivery)
	view.Output, view.Sources = projection.output, projection.sources
	view.Loading, view.Failed, view.More = read.loading && !read.refreshing, read.failed, read.loaded && read.before != nil && !read.loading
	if view.More {
		view.Before = *read.before
	}
	generation := read.generation
	view.Opened = func(open bool) {
		read.open = open
		if open {
			// Closing releases all readers, but the header may reuse this
			// same inventory before the next conversation publication.
			if read.projection == projection && read.current() {
				generation = read.generation
			}
			if !read.current() {
				r.loadOverview(session.ID, read, false)
			}
			if worktreeProject != nil {
				if state, ready := r.conversationState(session.ID); ready {
					worktreeProject.ensureCheckpointHistory(session.ID, state.Snapshot.Page)
				}
			}
			return
		}
		read.cancelRead()
	}
	view.Load = func(more bool) {
		if r.overviews[session.ID] == read && read.generation == generation && (!more || read.before != nil) {
			r.loadOverview(session.ID, read, more)
		}
	}
	view.OpenChild = func(id string) { r.openLiveChild(cv, id) }
	view.OpenSource = func(uri string) { r.openChatLink(c, cv.ID, uri) }
	view.ResolveThumbnail = func(id string, detail bool) *conversation.Image {
		if !read.open || r.overviews[session.ID] != read || r.attachments == nil || read.projection != projection {
			return nil
		}
		if row := projection.byID[id]; row != nil && row.picture {
			return r.overviewThumbnail(read, session.ID, row, detail)
		}
		return nil
	}
	view.OpenAsset = func(id string) {
		if r.overviews[session.ID] != read || read.projection != projection {
			return
		}
		if row := projection.byID[id]; row != nil {
			r.openOverviewAsset(session, *row)
		}
	}
	return view
}

// loadOverview reads the session's inventory: its first page, or the next
// one after what is loaded. A page read at another history revision than
// the one shown fails, as the rows would not belong together.
func (r *Runtime) loadOverview(session protocol.SessionID, read *overviewRead, more bool) {
	var before *uint64
	if more {
		before = read.before
	}
	r.loadOverviewPage(session, read, before, true)
}

func (r *Runtime) loadOverviewPage(session protocol.SessionID, read *overviewRead, before *uint64, canRestart bool) {
	if read.loading {
		return
	}
	inventory := read.inventory
	if before != nil {
		// Appending older groups does not refresh the already loaded head.
		inventory = read.loadedInventory
	}
	read.generation++
	generation := read.generation
	read.refreshing = read.loaded && before == nil && !read.failed
	read.loading, read.failed = true, false
	ctx, cancel := context.WithCancel(r.ctx)
	read.cancel = cancel
	checkpoint := read.checkpoint
	if !r.async(func() {
		defer cancel()
		page, err := r.readConversationAssets(ctx, session, before, checkpoint)
		r.enqueue(func(c *ui.Context) {
			if read.generation != generation {
				return
			}
			read.loading, read.cancel = false, nil
			if err == nil && (read.revision != 0 && read.revision != page.Revision || (before != nil || page.Delta) && read.loaded && read.loadedRevision != page.Revision) {
				err = fileActionFault(protocol.ErrorCodeRevisionConflict, "asset page belongs to another history revision")
			}
			if err != nil {
				paging := before != nil || page.NextBefore != nil
				code := faultCode(err)
				switch code {
				case protocol.ErrorCodePermissionDenied:
					read.discardInventory()
				case protocol.ErrorCodeNotFound, protocol.ErrorCodeWrongTarget, protocol.ErrorCodeRevisionConflict:
					read.discardInventory()
					if canRestart && (paging || code == protocol.ErrorCodeRevisionConflict && checkpoint != "") {
						r.loadOverviewPage(session, read, nil, false)
						return
					}
				}
				read.failed = true
				kit.Fail(c, kit.Failed, "chat_assets_failed", err)
				return
			}
			read.applyPage(page, before != nil)
			read.loaded, read.loadedRevision, read.loadedInventory = true, page.Revision, inventory
			if read.open && read.inventory != inventory {
				r.loadOverview(session, read, false)
			}
		})
	}) {
		read.cancelRead()
	}
}

func (o *overviewRead) applyPage(page protocol.ConversationAssetsPage, more bool) {
	if more || !page.Delta || len(page.Groups) > 0 {
		// Invalidate old callbacks immediately. Reconcile thumbnails against
		// the next delivered projection, not just the incoming page.
		o.projection = nil
		if !more {
			o.retryUnavailable = true
		}
	}
	o.checkpoint = page.Checkpoint
	if page.Delta {
		if len(page.Groups) != 0 {
			limit := max(overviewLimit, len(o.groups))
			keep := min(len(o.groups), max(0, limit-len(page.Groups)))
			groups := append(page.Groups, o.groups[:keep]...)
			if keep < len(o.groups) {
				cursor := groups[len(groups)-1].Sequence
				o.before = &cursor
			}
			o.groups = groups
		}
		return
	}
	if !more {
		o.groups = nil
	}
	o.groups = append(o.groups, page.Groups...)
	o.before = page.NextBefore
}

// A sparse history can span many empty physical pages. Leave the remaining
// cursor to Show earlier, bounding each automatic refresh even on older Nodes.
const overviewScanPages = 8

func (r *Runtime) readConversationAssets(ctx context.Context, session protocol.SessionID, before *uint64, checkpoint string) (protocol.ConversationAssetsPage, error) {
	result := protocol.ConversationAssetsPage{Session: session}
	for pages := 1; ; pages++ {
		token := checkpoint
		query := protocol.ConversationAssetsQuery{Before: before, Limit: uint16(overviewLimit - len(result.Groups)), Checkpoint: &token}
		output, err := r.controller.Do(ctx, protocol.Command{Kind: "list_conversation_assets", Data: protocol.CommandListConversationAssetsPayload{Session: session, Query: query}})
		if err != nil {
			return result, err
		}
		page, valid := detail[protocol.ConversationAssetsPage](output.Data)
		if !valid || output.Kind != "conversation_assets" || page.Session != session || page.Revision == 0 || len(page.Groups) > int(query.Limit) {
			return result, fileActionFault(protocol.ErrorCodeInvalidRequest, "conversation asset response is invalid")
		}
		if page.Delta {
			if before != nil || checkpoint == "" || page.NextBefore != nil {
				return result, fileActionFault(protocol.ErrorCodeInvalidRequest, "unexpected incremental asset response")
			}
			return page, nil
		}
		if before != nil && page.NextBefore != nil && *page.NextBefore >= *before {
			return result, fileActionFault(protocol.ErrorCodeInvalidRequest, "conversation asset cursor did not advance")
		}
		if result.Revision != 0 && result.Revision != page.Revision {
			return result, fileActionFault(protocol.ErrorCodeRevisionConflict, "conversation history changed while reading assets")
		}
		result.Revision, result.NextBefore, result.Checkpoint = page.Revision, page.NextBefore, page.Checkpoint
		result.Groups = append(result.Groups, page.Groups...)
		if len(result.Groups) >= overviewLimit || result.NextBefore == nil || pages == overviewScanPages {
			return result, nil
		}
		before = result.NextBefore
		checkpoint = result.Checkpoint
	}
}

// overviewAsset is a row of the inventory with what it opens.
type overviewAsset struct {
	view    composer.OverviewAsset
	group   protocol.ConversationAssetsGroup
	target  protocol.ConversationAssetsTarget
	picture bool
	// Workspace targets carry a path, not a revision. All publications of
	// that path read the same current file, even across different turns.
	publication uint64
}

type overviewDelivery struct {
	joined map[protocol.TurnID]protocol.TurnID
	hidden map[protocol.TurnID]bool
}

// Joined runs publish under their displayed reply. Restrict only turns we
// know about; older inventory pages can predate the loaded transcript.
func overviewDeliveryFor(runs []protocol.ConversationRun, summary *protocol.ConversationRun, turns []conversation.Turn, current int) overviewDelivery {
	d := overviewDelivery{hidden: make(map[protocol.TurnID]bool)}
	if summary != nil && (summary.Status == protocol.ConversationStatusRunning || summary.Status == protocol.ConversationStatusStopping) {
		d.hidden[summary.Turn] = true
	}
	for i := range runs {
		run := &runs[i]
		if run.Joined != nil {
			if d.joined == nil {
				d.joined = make(map[protocol.TurnID]protocol.TurnID)
			}
			d.joined[run.Turn] = *run.Joined
			continue
		}
		if run.Status == protocol.ConversationStatusCompleted || run.Status == protocol.ConversationStatusCancelled {
			delete(d.hidden, run.Turn)
		} else {
			d.hidden[run.Turn] = true
		}
	}
	// Unsynced still has no observed end, even with live indicators off.
	if current >= 0 {
		turn := &turns[current]
		if turn.Reply.Status != conversation.Completed && turn.Reply.Status != conversation.Cancelled {
			if id, err := protocol.ParseTurnID(turn.ID); err == nil {
				d.hidden[id] = true
			}
		}
	}
	return d
}

// The asset inventory changes on paging or delivery, not on animation frames.
// A projection also identifies the inventory that issued each click callback.
type overviewProjection struct {
	files           []string // Lazily derived from this worktree's inventory.
	delivery        overviewDelivery
	byID            map[string]*overviewAsset
	output, sources []composer.OverviewAsset
}

func (o *overviewRead) projectAssets(delivery overviewDelivery) *overviewProjection {
	if p := o.projection; p != nil && maps.Equal(p.delivery.joined, delivery.joined) && maps.Equal(p.delivery.hidden, delivery.hidden) {
		return p
	}
	rows := visibleOverviewAssets(o.groups, delivery)
	p := &overviewProjection{delivery: delivery, byID: make(map[string]*overviewAsset, len(rows))}
	for i := range rows {
		row := &rows[i]
		p.byID[row.view.ID] = row
		if row.group.Kind == protocol.ConversationAssetsKindArtifact {
			p.output = append(p.output, row.view)
		} else {
			p.sources = append(p.sources, row.view)
		}
	}
	o.projection = p
	for id, binding := range o.thumbnails {
		row := p.byID[id.asset]
		if row == nil || !row.picture {
			binding.release()
			delete(o.thumbnails, id)
			continue
		}
		// A new publication can reuse the same card, path and display time.
		// Notify its mounted readers even when the visible row is identical.
		cache := binding.state.imageSessions[binding.owner]
		if !binding.matches(row) {
			binding.release()
			delete(o.thumbnails, id)
		} else if o.retryUnavailable && cache != nil && (cache.failed[binding.key] || cache.missing[binding.key]) {
			delete(cache.failed, binding.key)
			delete(cache.missing, binding.key)
		} else {
			continue
		}
		if cache != nil && binding.state == binding.runtime.attachments {
			binding.runtime.attachmentTileChanged(cache, binding.key)
		}
	}
	o.retryUnavailable = false
	return p
}

func overviewAssets(groups []protocol.ConversationAssetsGroup) []overviewAsset {
	return visibleOverviewAssets(groups, overviewDelivery{})
}

// Keep the Host's newest-first window intact: a terminal event need not
// change its checkpoint. Sources are session-wide; only delivered outputs
// are distinct per turn, even when two turns published the same path.
func visibleOverviewAssets(groups []protocol.ConversationAssetsGroup, delivery overviewDelivery) []overviewAsset {
	type assetKey struct {
		kind               protocol.ConversationAssetsKind
		turn               protocol.TurnID
		worktree, identity string
	}
	var rows []overviewAsset
	seen := map[assetKey]bool{}
	type fileKey struct {
		worktree protocol.WorktreeID
		path     string
	}
	latest := map[fileKey]uint64{}
	for _, group := range groups {
		var turn protocol.TurnID
		if group.Kind == protocol.ConversationAssetsKindArtifact {
			turn = group.Turn
			if owner, ok := delivery.joined[turn]; ok {
				turn = owner
			}
			if delivery.hidden[turn] {
				continue
			}
		}
		for index, target := range group.Items {
			name, mime, identity := "", "", ""
			worktree := group.Worktree.String()
			switch target.Kind {
			case "attachment":
				value, ok := detail[protocol.Attachment](target.Data)
				if !ok {
					continue
				}
				name, mime, identity = value.Spec.Name, value.Spec.MediaType, "attachment/"+value.ID.String()
			case "image":
				value, ok := detail[protocol.ConversationImage](target.Data)
				if !ok {
					continue
				}
				name, mime = value.Attachment.Spec.Name, value.Attachment.Spec.MediaType
				identity = fmt.Sprintf("image/%s/%d/%d", value.Entry, value.Part, value.Index)
			case "document":
				value, ok := detail[protocol.ArtifactSummary](target.Data)
				if !ok {
					continue
				}
				name, mime, identity, worktree = value.Title, "text/html", "document/"+value.ID.String(), ""
			case "file":
				value, ok := detail[protocol.ConversationAssetsTargetFilePayload](target.Data)
				if !ok {
					continue
				}
				name, identity = value.Path, "file/"+value.Path
			default:
				continue
			}
			key := assetKey{group.Kind, turn, worktree, identity}
			if seen[key] {
				continue
			}
			seen[key] = true
			kind := attachmentFileKind(name, mime)
			row := overviewAsset{group: group, target: target, picture: target.Kind != "document" && kind == conversation.ImageFile}
			row.view = composer.OverviewAsset{Name: name, Picture: row.picture,
				Icon: conversation.FileIcon(conversation.File{Kind: kind})}
			if row.picture {
				// Keep selection and tile keys stable when a newer record replaces
				// this publication or a refreshed group changes item order.
				row.view.ID = fmt.Sprintf("%s/%s/%s/%s", key.kind, key.turn, key.worktree, key.identity)
				if target.Kind == "file" {
					file := fileKey{group.Worktree, name}
					if _, ok := latest[file]; !ok {
						latest[file] = group.Sequence
					}
					row.publication = latest[file]
				}
			} else {
				row.view.ID = fmt.Sprintf("%d-%d", group.Sequence, index)
			}
			if group.Kind == protocol.ConversationAssetsKindArtifact && group.TimestampMs > 0 {
				row.view.Time = time.UnixMilli(group.TimestampMs).Format("15:04")
			}
			if group.Kind == protocol.ConversationAssetsKindResource {
				// A source shows its last element, its path as the tooltip.
				row.view.Label = path.Base(strings.ReplaceAll(name, "\\", "/"))
			}
			rows = append(rows, row)
		}
	}
	return rows
}

func (row *overviewAsset) file(session protocol.SessionID) (conversation.File, attachmentDescriptor) {
	file := conversation.File{ID: "overview/" + row.view.ID, Path: row.view.Name}
	descriptor := attachmentDescriptor{session: session, worktree: row.group.Worktree, name: row.view.Name}
	switch row.target.Kind {
	case "attachment":
		value, _ := detail[protocol.Attachment](row.target.Data)
		descriptor.worktree, descriptor.mime, descriptor.attachment = value.Spec.Worktree, value.Spec.MediaType, &value
		file.Size = int64(min(value.Spec.Size, math.MaxInt64))
	case "image":
		value, _ := detail[protocol.ConversationImage](row.target.Data)
		attachment := value.Attachment
		descriptor.worktree, descriptor.mime, descriptor.attachment, descriptor.image = attachment.Spec.Worktree, attachment.Spec.MediaType, &attachment, &value
		file.Size = int64(min(attachment.Spec.Size, math.MaxInt64))
	case "document":
		value, _ := detail[protocol.ArtifactSummary](row.target.Data)
		if path.Ext(file.Path) == "" {
			file.Path += ".html"
		}
		descriptor.name, descriptor.mime, descriptor.artifact = file.Path, "text/html", &value
		file.Mime, file.Kind, file.Size = "text/html", conversation.MarkdownFile, int64(min(value.Size, math.MaxInt64))
	case "file":
		value, _ := detail[protocol.ConversationAssetsTargetFilePayload](row.target.Data)
		descriptor.path = value.Path
	}
	file.Mime = descriptor.mime
	return file, descriptor
}

type overviewThumbnailKey struct {
	asset  string
	detail bool
}

type overviewThumbnailBinding struct {
	runtime     *Runtime
	state       *attachmentState
	owner, key  string
	publication uint64
}

func (b overviewThumbnailBinding) matches(row *overviewAsset) bool {
	previous, ok := b.state.files[b.key]
	if !ok || b.runtime.attachments != b.state || b.publication != row.publication {
		return false
	}
	_, source := row.file(previous.session)
	return previous.sameImageSource(source)
}

func (b overviewThumbnailBinding) release() {
	delete(b.state.files, b.key)
	if cache := b.state.imageSessions[b.owner]; cache != nil && b.state == b.runtime.attachments {
		delete(cache.visible, b.key)
		b.runtime.resolveAttachmentImage(cache, b.key, thumbnailFacts)
	}
}

// Scrolls can change mounted cards without publishing a new overview.
// Retire descriptors, including failed reads, with their last visible reader.
func (o *overviewRead) pruneThumbnails(cache *attachmentImageState) {
	for id, binding := range o.thumbnails {
		key := binding.key
		if cache == nil || !cache.visible[key] {
			binding.release()
			delete(o.thumbnails, id)
		}
	}
}

func (r *Runtime) overviewThumbnail(read *overviewRead, session protocol.SessionID, row *overviewAsset, detail bool) *conversation.Image {
	if !row.picture {
		return nil
	}
	owner := session.String()
	// The selected image and its filmstrip tile can be mounted at once.
	slot := overviewThumbnailKey{row.view.ID, detail}
	id, request := "thumbnail/overview/"+row.view.ID, thumbnailGallery
	if detail {
		id, request = "thumbnail/detail/"+row.view.ID, thumbnailStill
	}
	if read.thumbnails == nil {
		read.thumbnails = make(map[overviewThumbnailKey]overviewThumbnailBinding)
	}
	if _, ok := read.thumbnails[slot]; !ok {
		key := attachmentKey(owner, id)
		_, descriptor := row.file(session)
		r.attachments.files[key] = descriptor
		read.thumbnails[slot] = overviewThumbnailBinding{runtime: r, state: r.attachments, owner: owner, key: key, publication: row.publication}
	}
	image := r.resolveImageTile(owner, conversation.Image{ID: id, Name: row.view.Name}, request)
	return &image
}

// openOverviewAsset opens pictures in the image viewer, other attachments,
// documents and output files in the panel, and source files in Files.
func (r *Runtime) openOverviewAsset(session protocol.Session, row overviewAsset) {
	file, descriptor := row.file(session.ID)
	if row.target.Kind == "file" && row.group.Kind == protocol.ConversationAssetsKindResource && !row.picture {
		r.openWorkspaceFile(session.ID, row.group.Worktree, file.Path)
		return
	}
	if r.attachments == nil {
		return
	}
	// The preview captures the descriptor directly and owns its lifetime.
	r.openCapturedFilePreview(session.ID.String(), file, descriptor)
}
