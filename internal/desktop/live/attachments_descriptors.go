package live

import (
	"bytes"
	"context"
	"image"
	"io"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
	_ "golang.org/x/image/tiff"
)

func (r *Runtime) attachmentDescriptor(session, id string) (attachmentDescriptor, bool) {
	if r.attachments == nil {
		return attachmentDescriptor{}, false
	}
	value, ok := r.attachments.files[attachmentKey(session, id)]
	return value, ok
}
func (r *Runtime) registerConversationAttachment(session string, attachment protocol.Attachment) {
	id, err := protocol.ParseSessionID(session)
	if r.attachments == nil || err != nil && (!strings.HasPrefix(session, "draft/") || attachment.Spec.Worktree != (protocol.WorktreeID{})) {
		return
	}
	if current := r.attachments.files[attachmentKey(session, attachment.ID.String())]; current.attachment != nil && *current.attachment == attachment {
		return
	}
	value := attachment
	r.attachments.files[attachmentKey(session, attachment.ID.String())] = attachmentDescriptor{session: id, worktree: attachment.Spec.Worktree, name: attachment.Spec.Name, mime: attachment.Spec.MediaType, attachment: &value}
}
func (r *Runtime) registerWorkspaceFile(session, id string, worktree protocol.WorktreeID, path string, revision *string) {
	owner, err := protocol.ParseSessionID(session)
	if err != nil || r.attachments == nil {
		return
	}
	r.attachments.files[attachmentKey(session, id)] = attachmentDescriptor{session: owner, worktree: worktree, path: path, name: path, revision: cloneAttachmentRevision(revision)}
}
func cloneAttachmentRevision(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

type attachmentPart struct{ entry, part int }

func (r *Runtime) trackTranscriptAttachment(session protocol.SessionID, key string) {
	if feed := r.conversationFeeds[session]; feed != nil {
		if feed.sources == nil {
			feed.sources = map[string]attachmentDescriptor{}
		}
		feed.sources[key] = r.attachments.files[key]
	}
}

// Run status and queue edits change controls, not the origin of a Markdown
// embed. Queue attachments are reconciled separately below.
func sameTranscriptSources(a, b protocol.ConversationPage) bool {
	if a.Session != b.Session || len(a.Entries) != len(b.Entries) || len(a.Runs) != len(b.Runs) || len(a.Entries) > 0 && &a.Entries[0] != &b.Entries[0] {
		return false
	}
	for i, run := range a.Runs {
		next := b.Runs[i]
		if run.Turn != next.Turn || run.Worktree != next.Worktree || run.Revision != next.Revision || !sameAttachmentFact(run.Joined, next.Joined) ||
			(run.Input == nil) != (next.Input == nil) || run.Input != nil && !slices.Equal(run.Input.Attachments, next.Input.Attachments) {
			return false
		}
	}
	return true
}

func inputAttachments(input *protocol.ConversationSentInput) []protocol.Attachment {
	if input == nil {
		return nil
	}
	return input.Attachments
}

// The Client drops the temporary run input when its user entry arrives.
// Keep its source only when every attachment is carried by that same turn.
func inputPublished(turn protocol.TurnID, files []protocol.Attachment, added []protocol.ConversationEntry) bool {
	for _, entry := range added {
		if entry.Turn != turn || entry.Author != "user" {
			continue
		}
		for _, part := range entry.Parts {
			if part.Kind != "attachment" {
				continue
			}
			file, ok := detail[protocol.Attachment](part.Data)
			if !ok || len(files) == 0 || files[0] != file {
				return false
			}
			files = files[1:]
		}
		return len(files) == 0
	}
	return false
}

// An entry append changes the page and control facts, but the client shares
// existing immutable parts. Keep lazy Markdown registrations for that prefix.
// A replacement, page eviction or worktree change still invalidates them.
// Do not use this weaker check to cache page contents.
func retainsTranscriptSources(a, b protocol.ConversationPage) bool {
	if sameTranscriptSources(a, b) {
		return true
	}
	if a.Session != b.Session || len(b.Entries) < len(a.Entries) || len(b.Runs) < len(a.Runs) {
		return false
	}
	return retainsRuns(a.Runs, b.Runs, b.Entries[len(a.Entries):]) &&
		slices.EqualFunc(a.Entries, b.Entries[:len(a.Entries)], sameTranscriptEntry)
}

func sameTranscriptEntry(old, next protocol.ConversationEntry) bool {
	if old.ID != next.ID || old.Turn != next.Turn || old.Author != next.Author || len(old.Parts) != len(next.Parts) {
		return false
	}
	// A replacement snapshot can detach every unchanged part. Shared
	// entries take the pointer fast path on ordinary publications.
	return len(old.Parts) == 0 || &old.Parts[0] == &next.Parts[0] || equalProtocolValue(reflect.ValueOf(old.Parts), reflect.ValueOf(next.Parts))
}

func retainsRuns(previous, current []protocol.ConversationRun, added []protocol.ConversationEntry) bool {
	// An admitted run can precede its input by several publications. A
	// run on an existing root introduces no new resolver on its own.
	for _, run := range current[len(previous):] {
		if run.Joined != nil || !slices.ContainsFunc(previous, func(old protocol.ConversationRun) bool { return old.Worktree == run.Worktree }) {
			return false
		}
	}
	for i, run := range previous {
		next := current[i]
		if run.Turn != next.Turn || run.Worktree != next.Worktree || !sameAttachmentFact(run.Joined, next.Joined) {
			return false
		}
		old, files := inputAttachments(run.Input), inputAttachments(next.Input)
		if len(old) != 0 && !slices.Equal(old, files) && (len(files) != 0 || !inputPublished(run.Turn, old, added)) {
			return false
		}
	}
	return true
}

// An appended image can satisfy a pending Markdown reference, but cannot
// change the source of an existing tile unless it reuses its attachment ID.
func (feed *conversationFeed) retainsAppendedSources(page protocol.ConversationPage, parts []attachmentPart) bool {
	return retainsTranscriptSources(feed.boundPage, page) && feed.compatibleAppends(page, parts, len(feed.boundPage.Entries))
}

func (feed *conversationFeed) compatibleAppends(page protocol.ConversationPage, parts []attachmentPart, start int) bool {
	old := feed.boundPage
	// A queue item, the admitted input and its user entry can coexist
	// briefly. Sharing a bare attachment is safe only for identical metadata.
	// A tool image instead has an entry-specific download address.
	compatible := func(file protocol.Attachment, image bool) bool {
		old, exists := feed.sources[attachmentKey(page.Session.String(), file.ID.String())]
		return file.ID != (protocol.AttachmentID{}) && (!exists || !image && old.image == nil && old.attachment != nil && *old.attachment == file)
	}
	for i, run := range page.Runs {
		if run.Input == nil || i < len(old.Runs) && slices.Equal(inputAttachments(old.Runs[i].Input), run.Input.Attachments) {
			continue
		}
		for _, file := range run.Input.Attachments {
			if !compatible(file, false) {
				return false
			}
		}
	}
	for _, source := range parts {
		if source.entry < start {
			continue
		}
		part := page.Entries[source.entry].Parts[source.part]
		switch part.Kind {
		case "attachment":
			v, ok := detail[protocol.Attachment](part.Data)
			if !ok || !compatible(v, false) {
				return false
			}
		case "image":
			v, ok := detail[protocol.ConversationImage](part.Data)
			if !ok || !compatible(v.Attachment, true) {
				return false
			}
		case "tool_result":
			v, ok := detail[protocol.ConversationPartToolResultPayload](part.Data)
			if !ok {
				return false
			}
			for _, image := range v.Images {
				if !compatible(image.Attachment, true) {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

// A frame can merge a read_turn gap or an older page and a new live
// delivery. Match the retained entries in order, without treating the
// entire size difference as a prepend. A changed source still invalidates
// the binding. Older images must not shadow a mounted attachment or tool reference.
func (feed *conversationFeed) retainsHistorySources(page protocol.ConversationPage, parts []attachmentPart) bool {
	old := feed.boundPage
	extra := len(page.Runs) - len(old.Runs)
	if extra < 0 || len(page.Entries) <= len(old.Entries) || len(old.Runs) == 0 || old.Session != page.Session {
		return false
	}
	runs := slices.IndexFunc(page.Runs[:extra+1], func(r protocol.ConversationRun) bool { return r.Turn == old.Runs[0].Turn })
	if runs < 0 {
		return false
	}
	if runs > 0 {
		known := map[protocol.WorktreeID]bool{}
		for _, run := range old.Runs {
			known[run.Worktree] = true
		}
		for _, run := range page.Runs[:runs] {
			if !known[run.Worktree] || run.Joined != nil || run.Input != nil && len(run.Input.Attachments) != 0 {
				return false
			}
		}
	}
	fresh := func(id protocol.AttachmentID) bool {
		_, found := feed.sources[attachmentKey(page.Session.String(), id.String())]
		return id != (protocol.AttachmentID{}) && !found
	}
	var references map[string]bool
	compatible := func(entry protocol.ConversationEntry, index int) bool {
		part := entry.Parts[index]
		valid := func(image protocol.ConversationImage) bool {
			return image.Entry != "" && image.Entry == entry.ID && image.Part == uint64(index) && fresh(image.Attachment.ID)
		}
		switch part.Kind {
		case "attachment":
			v, ok := detail[protocol.Attachment](part.Data)
			return ok && fresh(v.ID)
		case "image":
			v, ok := detail[protocol.ConversationImage](part.Data)
			return ok && valid(v)
		case "tool_result":
			v, ok := detail[protocol.ConversationPartToolResultPayload](part.Data)
			if !ok {
				return false
			}
			for _, image := range v.Images {
				if !valid(image) {
					return false
				}
				if v.ID != nil {
					if references == nil {
						references = map[string]bool{}
					}
					references[toolImageReference(*v.ID, image.Index)] = true
				}
			}
			return true
		}
		return false
	}
	// attachmentParts follows entry order. Skip sources already bound
	// to the retained entries and check only the newly merged entries.
	start := 0
	for _, entry := range old.Entries {
		for start < len(page.Entries) && page.Entries[start].Sequence < entry.Sequence {
			for len(parts) > 0 && parts[0].entry == start {
				if !compatible(page.Entries[start], parts[0].part) {
					return false
				}
				parts = parts[1:]
			}
			start++
		}
		if start == len(page.Entries) || page.Entries[start].Sequence != entry.Sequence || !sameTranscriptEntry(entry, page.Entries[start]) {
			return false
		}
		for len(parts) > 0 && parts[0].entry == start {
			parts = parts[1:]
		}
		start++
	}
	// Markdown resolves the first matching call/index in transcript order.
	// A distinct attachment can still replace that reference on prepend.
	if len(references) != 0 {
		for _, entry := range old.Entries {
			for _, part := range entry.Parts {
				if part.Kind != "tool_result" {
					continue
				}
				result, ok := detail[protocol.ConversationPartToolResultPayload](part.Data)
				if !ok || result.ID == nil {
					continue
				}
				for _, image := range result.Images {
					if references[toolImageReference(*result.ID, image.Index)] {
						return false
					}
				}
			}
		}
	}
	page.Runs = page.Runs[runs:]
	return retainsRuns(old.Runs, page.Runs, page.Entries[start:]) && feed.compatibleAppends(page, parts, start)
}

func (r *Runtime) bindTranscriptPage(id protocol.SessionID, p *preparedConversation) {
	if feed := r.conversationFeeds[id]; feed != nil {
		if p.controls != nil && feed.bound == p.controls {
			return
		}
		page := p.state.Snapshot.Page
		if feed.bound == nil || !feed.retainsAppendedSources(page, p.attachments) && !feed.retainsHistorySources(page, p.attachments) {
			r.replaceTranscriptAttachmentSources(id)
			feed.resourceRevision++
			feed.roots = nil
		} else if r.attachments != nil {
			// Re-register all remaining static sources, including a former
			// queue attachment that is also present in a sent input.
			for _, item := range feed.boundPage.Queue.Items {
				for _, a := range item.Attachments {
					key := attachmentKey(id.String(), a.ID.String())
					if old, ok := feed.sources[key]; ok && old == r.attachments.files[key] {
						delete(r.attachments.files, key)
						delete(feed.sources, key)
					}
				}
			}
		}
		feed.bound, feed.boundPage = p.controls, page
		feed.pageRevision++
	}
	r.bindAttachmentSources(id.String(), p.state.Snapshot.Page, p.attachments)
}

func (r *Runtime) replaceTranscriptAttachmentSources(session protocol.SessionID) {
	if feed := r.conversationFeeds[session]; feed != nil {
		for key, source := range feed.sources {
			if r.attachments != nil && r.attachments.files[key] == source {
				delete(r.attachments.files, key)
			}
		}
		feed.sources, feed.bound, feed.boundPage = nil, nil, protocol.ConversationPage{}
		feed.waitingImages = nil
	}
}

func attachmentParts(page protocol.ConversationPage) []attachmentPart {
	var parts []attachmentPart
	for i, entry := range page.Entries {
		for j, part := range entry.Parts {
			switch part.Kind {
			case "attachment", "image":
			case "tool_result":
				v, ok := detail[protocol.ConversationPartToolResultPayload](part.Data)
				if !ok || len(v.Images) == 0 && (v.Summary == nil || !v.Summary.Published || !v.Summary.HasDetails) {
					continue
				}
			default:
				continue
			}
			parts = append(parts, attachmentPart{i, j})
		}
	}
	return parts
}

func (r *Runtime) bindAttachmentSources(session string, page protocol.ConversationPage, parts []attachmentPart) {
	if r.attachments == nil {
		return
	}
	owner, err := protocol.ParseSessionID(session)
	if err != nil {
		return
	}
	registerAttachment := func(attachment protocol.Attachment) {
		r.registerConversationAttachment(session, attachment)
		r.trackTranscriptAttachment(owner, attachmentKey(session, attachment.ID.String()))
	}
	feed := r.conversationFeeds[owner]
	registerImage := func(value protocol.ConversationImage, call *string) {
		attachment := value.Attachment
		key := attachmentKey(session, attachment.ID.String())
		if current := r.attachments.files[key].image; current == nil || *current != value {
			r.attachments.files[key] = attachmentDescriptor{session: owner, worktree: attachment.Spec.Worktree, name: attachment.Spec.Name, mime: attachment.Spec.MediaType, attachment: &attachment, image: &value}
			if feed != nil && len(feed.waitingImages) != 0 && call != nil {
				ref := toolImageReference(*call, value.Index)
				if pending := feed.waitingImages[ref]; pending != nil {
					delete(feed.waitingImages, ref)
					pending.ready.Set(true)
				}
			}
		}
		r.trackTranscriptAttachment(owner, key)
	}
	for _, source := range parts {
		part := page.Entries[source.entry].Parts[source.part]
		switch part.Kind {
		case "attachment":
			if value, ok := detail[protocol.Attachment](part.Data); ok {
				registerAttachment(value)
			}
		case "image":
			if value, ok := detail[protocol.ConversationImage](part.Data); ok {
				registerImage(value, nil)
			}
		case "tool_result":
			if value, ok := detail[protocol.ConversationPartToolResultPayload](part.Data); ok {
				for _, image := range value.Images {
					registerImage(image, value.ID)
				}
			}
		}
	}
	for _, run := range page.Runs {
		if run.Input != nil {
			for _, attachment := range run.Input.Attachments {
				registerAttachment(attachment)
			}
		}
	}
	for _, queued := range page.Queue.Items {
		for _, attachment := range queued.Attachments {
			registerAttachment(attachment)
		}
	}
}
func (r *Runtime) openAttachmentFile(x *conversationActions, file conversation.File) {
	descriptor, ok := r.attachmentDescriptor(x.cv.ID, file.ID)
	if !ok {
		r.report(x.c, fileActionFault(protocol.ErrorCodeNotFound, "file source is unavailable"), "workspace_changed")
		return
	}
	if descriptor.path != "" {
		file.Editable = file.Editable && descriptor.artifact == nil
	}
	r.openCapturedFilePreview(x.cv.ID, file, descriptor, x.resourceSource)
}
func (r *Runtime) prepareAttachmentDownload(ctx context.Context, descriptor attachmentDescriptor) (protocol.StreamID, uint64, string, error) {
	download, err := r.prepareAttachmentTransfer(ctx, descriptor, 0)
	return download.stream, download.size, download.digest, err
}

type attachmentDownloadStream struct {
	stream           protocol.StreamID
	size             uint64
	digest           string
	originalRevision string
	derived          bool
}

func (r *Runtime) prepareAttachmentTransfer(ctx context.Context, descriptor attachmentDescriptor, thumbnailEdge uint32) (attachmentDownloadStream, error) {
	var command protocol.Command
	if descriptor.image != nil {
		command = protocol.Command{Kind: "download_image", Data: &protocol.CommandDownloadImagePayload{Session: descriptor.session, Image: *descriptor.image, ThumbnailEdge: thumbnailEdge}}
	} else if descriptor.attachment != nil {
		command = protocol.Command{Kind: "download_attachment", Data: &protocol.CommandDownloadAttachmentPayload{Worktree: descriptor.attachment.Spec.Worktree, Attachment: descriptor.attachment.ID, ThumbnailEdge: thumbnailEdge}}
	} else {
		command = protocol.Command{Kind: "download_file", Data: &protocol.CommandDownloadFilePayload{Worktree: descriptor.worktree, Path: descriptor.path, ThumbnailEdge: thumbnailEdge}}
	}
	output, err := r.controller.Do(ctx, command)
	if err != nil {
		return attachmentDownloadStream{}, err
	}
	invalid := func(stream protocol.StreamID, code protocol.ErrorCode, message string) (attachmentDownloadStream, error) {
		if stream != (protocol.StreamID{}) {
			r.cancelAttachmentStream(stream)
		}
		return attachmentDownloadStream{}, fileActionFault(code, message)
	}
	var download attachmentDownloadStream
	var thumbnail *protocol.ThumbnailTransfer
	if descriptor.attachment != nil {
		value, ok := detail[protocol.AttachmentDownload](output.Data)
		if output.Kind != "attachment_download" || !ok {
			return invalid(value.Stream, protocol.ErrorCodeInvalidRequest, "download descriptor is invalid")
		}
		if value.Attachment != *descriptor.attachment || value.Attachment.Spec.Size > math.MaxInt64 {
			return invalid(value.Stream, protocol.ErrorCodeRevisionConflict, "download source changed")
		}
		download.stream, download.size, download.originalRevision = value.Stream, value.Attachment.Spec.Size, value.Attachment.Spec.Revision
		thumbnail = value.Thumbnail
	} else {
		value, ok := detail[protocol.FileDownload](output.Data)
		if output.Kind != "file_download" || !ok {
			return invalid(value.Stream, protocol.ErrorCodeInvalidRequest, "download descriptor is invalid")
		}
		// A card records either the content revision or the source stamp.
		if value.Worktree != descriptor.worktree || value.Path != descriptor.path || value.Size > math.MaxInt64 {
			return invalid(value.Stream, protocol.ErrorCodeRevisionConflict, "download source changed")
		}
		if descriptor.revision != nil && value.Revision != *descriptor.revision && value.Stamp != *descriptor.revision {
			empty, conflict := invalid(value.Stream, protocol.ErrorCodeRevisionConflict, "download source changed")
			if descriptor.publication != "" && thumbnailEdge == 0 && value.Thumbnail == nil && value.Stream != (protocol.StreamID{}) {
				return empty, &publishedVersionChange{error: conflict, digest: value.Revision}
			}
			return empty, conflict
		}
		download.stream, download.size, download.originalRevision = value.Stream, value.Size, value.Revision
		thumbnail = value.Thumbnail
	}
	download.digest = download.originalRevision
	if thumbnail != nil {
		if thumbnailEdge == 0 || thumbnail.Size == 0 || thumbnail.Size > protocol.MaxThumbnailBytes || download.originalRevision == "" {
			return invalid(download.stream, protocol.ErrorCodeInvalidRequest, "download thumbnail descriptor is invalid")
		}
		download.size, download.digest, download.derived = thumbnail.Size, thumbnail.Revision, true
	}
	return download, nil
}

type imageDownloadSink struct {
	data  []byte
	limit uint64
}

func (s *imageDownloadSink) Write(data []byte) (int, error) {
	if uint64(len(s.data))+uint64(len(data)) > s.limit {
		return 0, fileActionFault(protocol.ErrorCodeInvalidRequest, "image exceeds its transfer limit")
	}
	// The transfer descriptor gives the exact, bounded size. Wait for a
	// valid chunk so an unopened or cancelled stream costs no buffer.
	if s.data == nil && len(data) != 0 {
		s.data = make([]byte, 0, s.limit)
	}
	s.data = append(s.data, data...)
	return len(data), nil
}
func (*imageDownloadSink) Close() error { return nil }
func (r *Runtime) readAttachmentImage(ctx context.Context, descriptor attachmentDescriptor) ([]byte, string, error) {
	if descriptor.remoteURL != "" {
		data, _, err := r.readRemoteImage(ctx, descriptor)
		return data, "", err
	}
	download, err := r.prepareAttachmentTransfer(ctx, descriptor, 0)
	if err != nil {
		return nil, "", err
	}
	data, err := r.receiveAttachmentImage(ctx, download)
	return data, download.originalRevision, err
}

type thumbnailRequest uint8

const (
	thumbnailFacts thumbnailRequest = iota
	thumbnailStill
	thumbnailGallery
	thumbnailPlayback
)

// Gallery cells are typically 100 DIPs wide. Reserve and decode at their
// own resolution, including on older Nodes that return the original image.
const galleryThumbnailEdge = 256

func (request thumbnailRequest) edge() int {
	if request == thumbnailGallery {
		return galleryThumbnailEdge
	}
	return attachmentThumbnailEdge
}

func (d attachmentDescriptor) gifSource() bool {
	return strings.EqualFold(d.mime, "image/gif") || strings.EqualFold(filepath.Ext(d.name), ".gif") || strings.EqualFold(filepath.Ext(d.path), ".gif")
}

func (r *Runtime) readAttachmentThumbnail(ctx context.Context, descriptor attachmentDescriptor, request thumbnailRequest) (*attachmentThumbnail, error) {
	if descriptor.remoteURL != "" {
		data, media, err := r.fetchRemoteImage(ctx, descriptor.remoteURL)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		thumb, err := decodeRemoteThumbnail(data, media)
		if err == nil && request == thumbnailPlayback {
			r.attachments.animateGIF(ctx, thumb, data)
		}
		return thumb, err
	}
	edge := uint32(request.edge())
	// Node derivatives contain only the first frame. Request the revision-checked original for GIF tiles.
	if request == thumbnailPlayback && descriptor.gifSource() {
		edge = 0
	}
	download, err := r.prepareAttachmentTransfer(ctx, descriptor, edge)
	if err != nil {
		return nil, err
	}
	data, err := r.receiveAttachmentImage(ctx, download)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	thumb, err := request.decodeThumbnail(data, download.originalRevision, download.derived)
	if err == nil && request == thumbnailPlayback && !download.derived {
		r.attachments.animateGIF(ctx, thumb, data)
	}
	return thumb, err
}

func (r *Runtime) receiveAttachmentImage(ctx context.Context, download attachmentDownloadStream) ([]byte, error) {
	// Old Nodes ignore thumbnail_edge and describe an original stream.
	// That compatibility path is bounded by the existing original limits.
	if download.size > attachmentMaximum {
		r.cancelAttachmentStream(download.stream)
		return nil, fileActionFault(protocol.ErrorCodeInvalidRequest, "image exceeds its transfer limit")
	}
	sink := &imageDownloadSink{limit: download.size}
	if err := r.controller.Download(ctx, download.stream, download.size, download.digest, sink, nil); err != nil {
		return nil, err
	}
	return sink.data, nil
}
func (r *Runtime) attachmentImageAction(x *conversationActions, action kit.ImageAction, image conversation.Image) {
	descriptor, ok := r.attachmentDescriptor(x.cv.ID, image.ID)
	if !ok {
		r.report(x.c, fileActionFault(protocol.ErrorCodeNotFound, "image source is unavailable"), "workspace_changed")
		return
	}
	if image.OriginalRevision != "" {
		if descriptor.attachment != nil && descriptor.attachment.Spec.Revision != image.OriginalRevision {
			r.downloadOutcome(x.c, fileActionFault(protocol.ErrorCodeRevisionConflict, "image source changed"))
			return
		}
		if descriptor.path != "" && descriptor.revision == nil {
			descriptor.revision = &image.OriginalRevision
		}
	}
	if descriptor.remoteURL != "" && action != kit.ImageOpen {
		// Copy and save act on the picture shown, not whatever the address
		// serves now.
		digest := r.attachmentImages(x.cv.ID).digests[attachmentKey(x.cv.ID, image.ID)]
		if digest == "" {
			digest = image.OriginalRevision
		}
		if digest == "" {
			r.downloadOutcome(x.c, fileActionFault(protocol.ErrorCodeBusy, "image is still loading"))
			return
		}
		descriptor.revision = &digest
	}
	r.attachmentImageDescriptorAction(x.c, action, descriptor)
}
func (r *Runtime) attachmentImageDescriptorAction(c *ui.Context, action kit.ImageAction, descriptor attachmentDescriptor) {
	switch action {
	case kit.ImageSave:
		r.chooseAttachmentDestination(descriptor)
	case kit.ImageOpen:
		if descriptor.remoteURL != "" {
			if ui.SafeToOpen(descriptor.remoteURL) {
				c.OpenURL(descriptor.remoteURL)
			}
			return
		}
		r.openExternalAttachment(descriptor, false)
	case kit.ImageCopy:
		native := r.attachments.native
		if native.CopyImage == nil {
			r.report(c, fileActionFault(protocol.ErrorCodeUnavailable, "image clipboard is unavailable"), "workspace_changed")
			return
		}
		r.async(func() {
			var data []byte
			var media string
			var err error
			if descriptor.remoteURL != "" {
				data, media, err = r.readRemoteImage(r.attachments.ctx, descriptor)
			} else {
				data, _, err = r.readAttachmentImage(r.attachments.ctx, descriptor)
				media = descriptor.mime
			}
			r.enqueue(func(c *ui.Context) {
				if err != nil {
					r.downloadOutcome(c, err)
					return
				}
				native.CopyImage(data, media)
			})
		})
	}
}
func (r *Runtime) draftImageAction(x *conversationActions, action kit.ImageAction, a *composer.Attachment) {
	if record := r.attachments.items[a]; record != nil && record.ready != nil {
		r.attachmentImageAction(x, action, conversation.Image{ID: record.ready.ID.String(), Name: a.Name})
		return
	}
	if action == kit.ImageCopy && len(a.Data) > 0 && r.attachments.native.CopyImage != nil {
		r.attachments.native.CopyImage(a.Data, a.Mime)
		return
	}
	if a.Path != "" && action == kit.ImageOpen && r.attachments.native.OpenLocal != nil {
		r.attachments.native.OpenLocal(a.Path)
		return
	}
	if len(a.Data) > 0 {
		r.localImageAction(a, action)
		return
	}
	r.report(x.c, fileActionFault(protocol.ErrorCodeBusy, "image upload is still preparing"), "workspace_changed")
}

// Transcript layout reads facts; an actual tile in view requests pixels.
func (r *Runtime) resolveConversationImage(session string, image conversation.Image) conversation.Image {
	return r.resolveImageTile(session, image, thumbnailPlayback)
}

func (r *Runtime) resolveImageTile(session string, image conversation.Image, request thumbnailRequest) conversation.Image {
	if image.Source != nil || image.Missing || image.ID == "" {
		return image
	}
	if r.attachments == nil || !r.attachmentConversationVisible(session) {
		if !image.ThumbnailFactsOnly() {
			r.observePendingAttachment()
		}
		return image
	}
	cache := r.attachmentImages(session)
	key := attachmentKey(session, image.ID)
	descriptor, knownSource := r.attachments.files[key]
	if descriptor.artifact != nil {
		if image.ThumbnailFactsOnly() {
			return image
		}
		if thumbnail := r.projectDocumentThumbnail(session, image.ID, descriptor); thumbnail != nil {
			image.Source, image.Width, image.Height = thumbnail.Source, thumbnail.Width, thumbnail.Height
		}
		return image
	}
	if image.ThumbnailFactsOnly() {
		cache.observeLayout(key)
		request = thumbnailFacts
	}
	if thumbnail := r.resolveAttachmentImage(cache, key, request); thumbnail != nil && request != thumbnailFacts {
		image.Source = thumbnail.source()
		image.Animation = thumbnail.player
	} else if request != thumbnailFacts && !cache.missing[key] {
		// A slot or pixels can become available without a model update,
		// notably when closing the overview releases its own bindings.
		if !knownSource || cache.failed[key] || !r.attachments.imageConnected {
			r.observePendingAttachment()
		} else if cache.loading[key] == nil {
			r.observeThumbnailCapacity()
		}
	}
	if known, ok := cache.facts[key]; ok {
		image.Width, image.Height, image.OriginalRevision = known.width, known.height, known.revision
	}
	image.Missing = cache.missing[key]
	return image
}

func (r *Runtime) attachmentImages(session string) *attachmentImageState {
	state := r.attachments
	connected := r.controller.Connected()
	if connected && !state.imageConnected {
		for _, cache := range state.imageSessions {
			cache.cancel()
			cache.ctx, cache.cancel = attachmentSessionContext(state.ctx, cache.ctx)
			for key := range cache.loading {
				r.attachmentTileChanged(cache, key)
			}
			cache.loading = map[string]context.CancelFunc{}
			for key := range cache.failed {
				delete(cache.failed, key)
				cache.layoutChanged(key)
			}
		}
		for _, publication := range state.publications {
			if !publication.ready {
				publication.loading, publication.failed = false, false
			}
		}
		for _, document := range state.documents {
			document.loading, document.failed = false, false
		}
	}
	state.imageConnected = connected
	cache := state.imageSessions[session]
	if cache == nil {
		ctx, cancel := attachmentSessionContext(state.ctx, nil)
		cache = &attachmentImageState{ctx: ctx, cancel: cancel, images: map[string]*attachmentThumbnail{}, sources: map[string]attachmentDescriptor{}, facts: map[string]attachmentImageFacts{}, loading: map[string]context.CancelFunc{}, failed: map[string]bool{}, missing: map[string]bool{}}
		state.imageSessions[session] = cache
	}
	return cache
}

func (r *Runtime) markAttachmentTile(cache *attachmentImageState, key string) {
	if !r.observeAttachmentTile(cache, key) {
		cache.markProjectedTile(key)
	}
}

func (cache *attachmentImageState) markProjectedTile(key string) {
	if cache.visible == nil {
		cache.visible = map[string]bool{}
	}
	cache.visible[key] = true
}

func (r *Runtime) resolveAttachmentImage(cache *attachmentImageState, key string, request thumbnailRequest) *attachmentThumbnail {
	if request != thumbnailFacts {
		r.markAttachmentTile(cache, key)
	}
	return r.attachmentThumbnailFor(cache, key, request)
}

func (r *Runtime) attachmentThumbnailFor(cache *attachmentImageState, key string, request thumbnailRequest) *attachmentThumbnail {
	state := r.attachments
	descriptor, ok := state.files[key]
	if previous, tracked := cache.sources[key]; tracked && (!ok || !previous.sameImageSource(descriptor)) {
		state.releaseThumbnail(cache.images[key])
		delete(cache.images, key)
		if cancel := cache.loading[key]; cancel != nil {
			cancel()
			delete(cache.loading, key)
		}
		delete(cache.sources, key)
		delete(cache.facts, key)
		delete(cache.failed, key)
		delete(cache.missing, key)
		delete(cache.digests, key)
	}
	if source := cache.images[key]; source != nil {
		// A submitted attachment can share the composer's cached poster.
		if request != thumbnailPlayback || !source.gifPosterOnly {
			return source
		}
		state.releaseThumbnail(source)
		delete(cache.images, key)
	}
	if ok && len(state.recent) != 0 {
		if poster := r.restoreTabThumbnail(cache, key, descriptor, request); poster != nil {
			return poster
		}
	}
	if request == thumbnailFacts || !ok || cache.loading[key] != nil || cache.failed[key] || cache.missing[key] || descriptor.remoteURL == "" && !state.imageConnected {
		return nil
	}
	ctx, cancel := context.WithCancel(cache.ctx)
	if r.loadAttachmentThumbnail(ctx, request.edge(), func(finish attachmentThumbnailResult) {
		finish(r.readAttachmentThumbnail(ctx, descriptor, request))
	}, func(thumbnail *attachmentThumbnail, err error) bool {
		if ctx.Err() != nil {
			return false
		}
		delete(cache.loading, key)
		cancel()
		defer r.attachmentTileChanged(cache, key)
		if current, ok := state.files[key]; !ok || !descriptor.sameImageSource(current) {
			// Leave the old source associated with its facts so the next
			// lookup invalidates them before projecting the new source.
			return false
		}
		if err == nil {
			thumbnail.gifPosterOnly = request != thumbnailPlayback && descriptor.gifSource()
			width, height := thumbnail.size()
			facts := attachmentImageFacts{width, height, thumbnail.originalRevision}
			if cache.facts[key] != facts {
				cache.facts[key] = facts
				cache.layoutChanged(key)
			}
			cache.images[key] = thumbnail
			if thumbnail.digest != "" {
				if cache.digests == nil {
					cache.digests = map[string]string{}
				}
				cache.digests[key] = thumbnail.digest
			}
			return true
		}
		defer cache.layoutChanged(key)
		// Other failed reads wait for a refresh or reconnect, not another frame.
		if code := faultCode(err); code == protocol.ErrorCodeNotFound || code == protocol.ErrorCodeInvalidRequest || code == protocol.ErrorCodePermissionDenied {
			delete(cache.facts, key)
			cache.missing[key] = true
			delete(cache.digests, key)
		} else {
			cache.failed[key] = true
		}
		return false
	}) {
		cache.sources[key] = descriptor
		cache.loading[key] = cancel
	} else {
		cancel()
	}
	return nil
}

func (d attachmentDescriptor) sameImageSource(other attachmentDescriptor) bool {
	return d.session == other.session && d.worktree == other.worktree && d.path == other.path && d.remoteURL == other.remoteURL &&
		sameAttachmentFact(d.revision, other.revision) && sameAttachmentFact(d.attachment, other.attachment) && sameAttachmentFact(d.image, other.image)
}

func sameAttachmentFact[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func (state *attachmentState) takeImageSlot(ctx context.Context) bool {
	select {
	case state.imageSlots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func attachmentImageConfig(data []byte) (image.Config, error) {
	if len(data) > attachmentMaximum {
		return image.Config{}, fileActionFault(protocol.ErrorCodeInvalidRequest, "image exceeds its transfer limit")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return image.Config{}, err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > (64<<20)/config.Height {
		return image.Config{}, fileActionFault(protocol.ErrorCodeInvalidRequest, "image dimensions exceed the decoding limit")
	}
	return config, nil
}

func (request thumbnailRequest) decodeThumbnail(data []byte, revision string, derived bool) (*attachmentThumbnail, error) {
	config, err := attachmentImageConfig(data)
	if err != nil || derived && max(config.Width, config.Height) > request.edge() {
		return nil, fileActionFault(protocol.ErrorCodeInvalidRequest, "image thumbnail dimensions are invalid")
	}
	bitmap, err := ui.DecodeBitmapScaled(data, request.edge())
	if err != nil {
		return nil, fileActionFault(protocol.ErrorCodeInvalidRequest, "image could not be decoded")
	}
	return &attachmentThumbnail{bitmap: bitmap, originalRevision: revision}, nil
}

func decodeAttachmentBitmap(data []byte, maximumEdge ...int) (*ui.Bitmap, error) {
	config, err := attachmentImageConfig(data)
	if err != nil {
		return nil, err
	}
	if len(maximumEdge) > 0 && maximumEdge[0] > 0 {
		return ui.DecodeBitmapScaled(data, maximumEdge[0])
	}
	return decodeViewerBitmap(data, config)
}

// The viewer owns pixels until close and fetches a fresh original on reopen.
// Use the original dimensions to avoid keeping a second, encoded copy for
// MyGo's lazy re-decode path.
func decodeViewerBitmap(data []byte, config image.Config) (*ui.Bitmap, error) {
	return ui.DecodeBitmapScaled(data, max(config.Width, config.Height))
}
func (r *Runtime) projectDraftAttachmentImages(x *conversationActions) {
	cache := r.attachmentImages(x.cv.ID)
	for _, attachment := range x.comp.Attachments {
		if attachment.Image != nil && attachment.ImageRevision == "" || attachment.Status != composer.Ready || !strings.HasPrefix(attachment.Mime, "image/") {
			continue
		}
		attachment.Image, attachment.ImageRevision = nil, ""
		// Composer projection runs on model updates, not in the tile's owner.
		// Its frame mark must never subscribe a window or session to this image.
		key := attachmentKey(x.cv.ID, attachment.ID)
		cache.markProjectedTile(key)
		if thumbnail := r.attachmentThumbnailFor(cache, key, thumbnailStill); thumbnail != nil {
			attachment.Image, attachment.ImageRevision = thumbnail.source(), thumbnail.originalRevision
		}
	}
}

// pruneAttachmentImages runs after all panes have recorded their conversations.
func (r *Runtime) pruneAttachmentImages() {
	state := r.attachments
	if state == nil {
		return
	}
	r.pruneRecentThumbnails()
	for key, document := range state.documents {
		if document.visible || document.placement.mounted() {
			document.visible = false
			continue
		}
		if document.cancel != nil {
			document.cancel()
		}
		state.releaseThumbnail(document.thumbnail)
		delete(state.documents, key)
	}
	for session, cache := range state.imageSessions {
		id, err := protocol.ParseSessionID(session)
		if err == nil && r.conversationSeen[id] || r.localRuntime().draftsShown[session] {
			if viewer := cache.viewer; viewer != nil {
				if viewer.visible || viewer.placement.mounted() {
					viewer.visible = false
				} else {
					viewer.release()
					cache.viewer = nil
				}
			}
			r.pruneAttachmentMounts(cache)
			for key, thumbnail := range cache.images {
				if !cache.visible[key] {
					state.releaseThumbnail(thumbnail)
					delete(cache.images, key)
				}
			}
			// A row passed on the way, as an opened transcript goes to its
			// end, would read and decode a picture to drop it.
			for key, cancel := range cache.loading {
				if !cache.visible[key] {
					cancel()
					delete(cache.loading, key)
				}
			}
			if read := r.overviews[id]; read != nil {
				read.pruneThumbnails(cache)
			}
			for key := range cache.sources {
				if _, exists := state.files[key]; !exists {
					delete(cache.layout, key)
					delete(cache.facts, key)
					delete(cache.failed, key)
					delete(cache.missing, key)
					delete(cache.digests, key)
				}
				if _, known := cache.facts[key]; !known && cache.images[key] == nil && cache.loading[key] == nil && !cache.failed[key] && !cache.missing[key] {
					delete(cache.sources, key)
				}
			}
			clear(cache.visible)
			continue
		}
		r.keepTabThumbnails(id, cache)
		state.releaseImageSession(cache)
		delete(state.imageSessions, session)
	}
}

func (state *attachmentState) releaseImageSession(cache *attachmentImageState) {
	cache.cancel()
	if cache.viewer != nil {
		cache.viewer.release()
		cache.viewer = nil
	}
	for _, thumbnail := range cache.images {
		state.releaseThumbnail(thumbnail)
	}
	clear(cache.images)
}

func (r *Runtime) attachmentConversationVisible(session string) bool {
	id, err := protocol.ParseSessionID(session)
	return err == nil && r.conversationSeen[id] || r.App != nil && r.App.FocusedConversation() == session
}

var _ io.WriteCloser = (*imageDownloadSink)(nil)
