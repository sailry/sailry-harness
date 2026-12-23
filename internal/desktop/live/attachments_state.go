package live

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
	"golang.org/x/sync/semaphore"
)

type NativeFileActions struct {
	LocalNode protocol.NodeID
	PickFiles func(func([]string))
	// PickFilesOf picks files of the given types only.
	PickFilesOf    func(view.FileTypes, func([]string))
	PickFile       func(func([]string))
	SaveFile       func(string, func(string))
	OpenLocal      func(string)
	CopyImage      func([]byte, string)
	RevealLocal    func(string)
	RenderDocument func(context.Context, protocol.ArtifactSummary, string, func([]byte, error))
	DocumentView   func(*ui.Context, documentSource) bool
	saveFilePicker func(string, func(string))
}
type attachmentRecord struct {
	cancel            context.CancelFunc
	running, removing bool
	retired           bool // The product card is gone; only transfer cleanup may continue.
	conversation      string
	worktree          protocol.WorktreeID
	ready             *protocol.Attachment
	pending           *protocol.Request
	expected          protocol.AttachmentSpec
	composer          *composer.State
}
type attachmentDescriptor struct {
	publication      string
	session          protocol.SessionID
	worktree         protocol.WorktreeID
	path, name, mime string
	remoteURL        string
	revision         *string
	attachment       *protocol.Attachment
	image            *protocol.ConversationImage
	artifact         *protocol.ArtifactSummary
}
type attachmentImageState struct {
	layout  map[string]*ui.Signal[uint64]
	ctx     context.Context
	cancel  context.CancelFunc
	images  map[string]*attachmentThumbnail
	sources map[string]attachmentDescriptor
	facts   map[string]attachmentImageFacts
	visible map[string]bool
	// loading cancels thumbnail reads when no visible placement needs them.
	loading map[string]context.CancelFunc
	failed  map[string]bool // transient reads wait for a refresh or a reconnected Node
	missing map[string]bool // pictures that cannot show: gone or past the limits
	// digests records the bytes a remote thumbnail showed; copy and save of
	// that picture must read the same bytes.
	digests map[string]string
	viewer  *attachmentViewerImage
}

type attachmentImageFacts struct {
	width, height int
	revision      string
}
type attachmentState struct {
	ctx                    context.Context
	cancel                 context.CancelFunc
	native                 NativeFileActions
	items                  map[*composer.Attachment]*attachmentRecord
	files                  map[string]attachmentDescriptor
	publications           map[string]*attachmentPublication
	retry                  *ui.Signal[*publicationRetry]
	previews               map[string]attachmentDescriptor
	previewContent         map[string]protocol.ArtifactContent
	previewRichDocs        map[string]richDocumentPayload
	previewDocuments       map[string]*documentPreview
	documents              map[string]*attachmentDocumentImage
	slots                  chan struct{}
	saving                 bool
	imageSessions          map[string]*attachmentImageState
	recent                 []recentThumbnail
	imageConnected         bool
	imageSlots             chan struct{}
	gifBudget              *semaphore.Weighted
	thumbnailPixels        int
	thumbnailBudgetBlocked bool
	mu                     sync.Mutex
	closed                 bool
	players                map[*ui.VideoPlayer]func()
	remoteHTTP             *http.Client
	temporary              map[string]func()
}

func (r *Runtime) initAttachments() {
	ctx, cancel := context.WithCancel(r.ctx)
	r.attachments = &attachmentState{ctx: ctx, cancel: cancel, items: map[*composer.Attachment]*attachmentRecord{}, files: map[string]attachmentDescriptor{}, publications: map[string]*attachmentPublication{}, previews: map[string]attachmentDescriptor{}, previewContent: map[string]protocol.ArtifactContent{}, previewRichDocs: map[string]richDocumentPayload{}, documents: map[string]*attachmentDocumentImage{}, slots: make(chan struct{}, 2), imageSessions: map[string]*attachmentImageState{}, imageSlots: make(chan struct{}, 2), temporary: map[string]func(){}}
	if r.parent != nil && r.parent.attachments != nil {
		r.attachments.imageSlots = r.parent.attachments.imageSlots
		r.attachments.gifBudget = r.parent.attachments.gifBudget
	} else {
		r.attachments.gifBudget = semaphore.NewWeighted(gifWindowBudget)
		r.attachments.retry = ui.NewSignal[*publicationRetry](nil)
	}
	if r.App != nil && r.App.Panel != nil {
		r.bindArtifactCallbacks()
	}
}
func (r *Runtime) closeAttachments() {
	state := r.attachments
	if state == nil {
		return
	}
	r.dismissPublicationRetry(protocol.SessionID{})
	state.cancel()
	for card, record := range state.items {
		if record.retired {
			r.removeDraftAttachment(card, record)
		}
	}
	for _, cache := range state.imageSessions {
		state.releaseImageSession(cache)
	}
	clear(state.imageSessions)
	state.clearRecentThumbnails()
	for _, document := range state.documents {
		state.releaseThumbnail(document.thumbnail)
	}
	clear(state.documents)
	state.mu.Lock()
	state.closed = true
	players := state.players
	state.players = nil
	remoteHTTP := state.remoteHTTP
	release := state.temporary
	state.temporary = map[string]func(){}
	state.mu.Unlock()
	for _, stop := range players {
		stop()
	}
	if remoteHTTP != nil {
		remoteHTTP.CloseIdleConnections()
	}
	for _, close := range release {
		close()
	}
}
func (r *Runtime) SetNativeFileActions(actions NativeFileActions) {
	if r.attachments == nil {
		r.initAttachments()
	}
	// The save panel waits for the user by running the event loop. Opened
	// from a frame, such as a menu's chosen item, that nested loop rebuilds
	// the frame it is inside and the window stops responding. It opens off
	// the frame instead, and the choice returns to the next one. Bound
	// runtimes receive the parent's wrapped action.
	if save := actions.SaveFile; save != nil && r.parent == nil && actions.saveFilePicker == nil {
		actions.saveFilePicker = save
		actions.SaveFile = func(name string, selected func(string)) {
			go save(name, func(path string) { r.enqueue(func(*ui.Context) { selected(path) }) })
		}
	}
	r.attachments.native = actions
	for _, bound := range r.bindings {
		bound.SetNativeFileActions(actions)
	}
}
func attachmentKey(session, id string) string { return session + "\x00" + id }
func (r *Runtime) bindComposerAttachments(x *conversationActions) {
	if r.attachments == nil {
		return
	}
	r.projectDraftAttachmentImages(x)
	callbacks := &composer.AttachmentCallbacks{Locked: x.attachmentsLocked, Remove: x.Discard, Image: func(action kit.ImageAction, a *composer.Attachment) { r.draftImageAction(x, action, a) }}
	callbacks.ViewerImage = func(a *composer.Attachment) ui.ImageSource {
		if a.ImageRevision != "" {
			return r.attachmentViewerSource(x.cv.ID, a.ID, a.ImageRevision, a.Image)
		}
		return a.Image
	}
	callbacks.Pick = func() { r.chooseAttachments(x) }
	callbacks.Drop = func(paths []string) { r.attachEntries(x, paths) }
	callbacks.FolderDrop = x.bindFolderDrop
	x.comp.SetAttachmentCallbacks(callbacks)
}

// The picker and native drops name paths on this machine. Only paths
// inside a local conversation's own worktree can become workspace links.
func (x *conversationActions) localAttachmentRoot() string {
	r := x.r
	if r != r.localRuntime() {
		return ""
	}
	if session, ok := r.session(x.cv.ID); ok {
		for _, tree := range r.snapshot().Worktrees {
			if tree.ID == session.Worktree {
				return tree.Path
			}
		}
		return ""
	}
	if filepath.IsAbs(x.comp.Worktree) {
		return x.comp.Worktree
	}
	for _, project := range r.App.Data.Projects {
		if project.ID == x.comp.Project && project.Host == x.cv.Node {
			return project.Path
		}
	}
	return ""
}

func (r *Runtime) chooseAttachments(x *conversationActions) {
	root := r.localRuntime()
	initial := x.localAttachmentRoot()
	root.App.Sidebar.ChooseFiles(x.c, root.controller.Target().String(), initial, func(paths []string) {
		r.attachEntries(x, paths)
	})
}

// File drops and the picker share a single admission step. A slow filesystem
// lookup must not send the selection to whichever pane happens to be focused.
func (r *Runtime) attachEntries(x *conversationActions, paths []string) {
	if len(paths) == 0 || x.readonly() || x.attachmentsLocked() {
		return
	}
	paths = slices.Clone(paths)
	id, comp := x.cv.ID, x.comp
	project, tree := comp.Project, comp.Worktree
	session, _ := r.session(id)
	capacity := composer.MaxAttachments - len(comp.Attachments)
	r.async(func() {
		batch, err := collectEntries(r.ctx, paths, capacity)
		r.enqueue(func(c *ui.Context) {
			if r.ctx.Err() != nil || r.App.DraftComposerOn(x.cv.Node, id) != comp || x.readonly() || x.attachmentsLocked() ||
				comp.Project != project || comp.Worktree != tree {
				return
			}
			now, _ := r.session(id)
			if now.ID != session.ID || now.Worktree != session.Worktree {
				return
			}
			if err == nil {
				actions := &conversationActions{r: r, c: c, cv: x.cv, comp: comp}
				err = actions.applyPicked(batch)
			}
			if err != nil {
				r.attachmentOutcome(c, err)
			}
		})
	})
}

func (x *conversationActions) applyPicked(batch pickedBatch) error {
	if len(batch.cards) > composer.MaxAttachments-len(x.comp.Attachments) {
		return sourceAttachmentFault("chat_attachment_limit", "too_many", protocol.ErrorCodeInvalidRequest, "attachment capacity changed")
	}
	if len(batch.folders) != 0 {
		root := x.localAttachmentRoot()
		for _, folder := range batch.folders {
			if !x.comp.InsertReference(pickedFolderReference(root, folder)) {
				return sourceAttachmentFault("files_upload_source", "draft_busy", protocol.ErrorCodeInvalidRequest, "the draft is being edited")
			}
		}
	}
	if len(batch.cards) != 0 {
		x.comp.AttachPicked(x.c, batch.cards, x)
	}
	return nil
}

func pickedFolderReference(root, folder string) composer.Reference {
	if rel, err := filepath.Rel(root, folder); err == nil && root != "" {
		path := filepath.ToSlash(rel)
		if len(path) <= 512 && core.CheckFilePath(path) == nil {
			return composer.Reference{ID: path, Kind: composer.Folder, Label: path, Icon: icons.Folder}
		}
	}
	// A local path outside the worktree is only a location hint. Keep its
	// full name in the draft, with a trailing separator to denote a folder.
	label := folder
	if !strings.HasSuffix(label, string(filepath.Separator)) {
		label += string(filepath.Separator)
	}
	return composer.Reference{ID: folder, Kind: composer.Folder, Label: label, Icon: icons.Folder}
}

func (r *Runtime) attachmentsCommitted(attachments []*composer.Attachment) {
	if r.attachments == nil {
		return
	}
	for _, attachment := range attachments {
		if record := r.attachments.items[attachment]; record != nil {
			if record.cancel != nil {
				record.cancel()
			}
			if record.ready != nil && record.worktree == (protocol.WorktreeID{}) {
				delete(r.attachments.files, attachmentKey(record.conversation, record.ready.ID.String()))
			}
			if record.composer != nil {
				record.composer.ReleaseCommittedAttachment(attachment)
			}
			delete(r.attachments.items, attachment)
		}
	}
}

func (r *Runtime) adoptDraftAttachments(draft string, session protocol.Session, attachments []*composer.Attachment) {
	if r.attachments == nil {
		return
	}
	for _, a := range attachments {
		record := r.attachments.items[a]
		if record == nil || record.ready == nil {
			continue
		}
		delete(r.attachments.files, attachmentKey(draft, record.ready.ID.String()))
		attachment := *record.ready
		attachment.Spec.Worktree = session.Worktree
		r.registerConversationAttachment(session.ID.String(), attachment)
	}
}
func (r *Runtime) attachmentOutcome(c *ui.Context, err error) {
	key := "files_upload_failed"
	var sourceError *attachmentSourceError
	if errors.As(err, &sourceError) {
		key = sourceError.key
	}
	if errors.Is(err, context.Canceled) || faultCode(err) == protocol.ErrorCodeCancelled {
		kit.Notify(c, "", i18n.T(c, "files_upload_cancelled"))
		return
	}
	if sourceError == nil || sourceError.reason == "" {
		r.reportKeys(c, err, key, "files_upload_changed", "chat_attachment_unknown")
		return
	}
	outcome, toastKey := outcomeKey(err, key, "files_upload_changed", "chat_attachment_unknown")
	kit.Toast(c, outcome, i18n.T(c, toastKey))
	attrs := []slog.Attr{slog.String("reason", sourceError.reason), slog.String("cause_code", "attachment_"+sourceError.reason)}
	if sourceError.reason == "directory" || sourceError.reason == "special_source" || sourceError.reason == "too_large" || sourceError.reason == "too_many" || sourceError.reason == "not_directory" || sourceError.reason == "invalid_path" || sourceError.reason == "draft_busy" {
		attrs = append(attrs, slog.String("area", "desktop"), slog.String("operation", key),
			slog.String("phase", logging.Failed), slog.String("code", string(faultCode(err))), slog.String("detail", err.Error()))
		logging.Emit(slog.LevelWarn, attrs...)
		return
	}
	kit.RecordFailure("desktop", key, outcome, err, attrs...)
}
func (r *Runtime) removeDraftAttachment(attachment *composer.Attachment, record *attachmentRecord) {
	record.composer.DetachAttachment(attachment)
	if record.ready != nil && record.worktree == (protocol.WorktreeID{}) {
		delete(r.attachments.files, attachmentKey(record.conversation, record.ready.ID.String()))
	}
	delete(r.attachments.items, attachment)
}
func (r *Runtime) attachmentFileAction(x *conversationActions, file conversation.File, action conversation.FileAction) {
	switch action {
	case conversation.RequestEdit:
		descriptor, ok := r.attachmentDescriptor(x.cv.ID, file.ID)
		if !ok || descriptor.path == "" || !file.Editable {
			r.report(x.c, fileActionFault(protocol.ErrorCodeUnavailable, "file edit source is unavailable"), "workspace_changed")
			return
		}
		session, ok := r.session(x.cv.ID)
		if !ok || session.Worktree != descriptor.worktree {
			r.report(x.c, fileActionFault(protocol.ErrorCodeRevisionConflict, "file edit source belongs to another workspace"), "workspace_changed")
			return
		}
		x.comp.InsertFiles([]string{descriptor.path}, i18n.T(x.c, "artifact_edit_prompt"))
	case conversation.Download:
		r.downloadFileCard(x, file, false)
	case conversation.OpenExternal:
		r.downloadFileCard(x, file, true)
	case conversation.Reveal:
		r.revealFileCard(x, file)
	case conversation.ExportDocumentHTML:
		r.exportDocument(x, file, false)
	case conversation.ExportDocumentImage:
		r.exportDocument(x, file, true)
	}
}
