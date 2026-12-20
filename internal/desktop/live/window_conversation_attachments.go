package live

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (m *windowDockedConversation) attachmentTarget(c *ui.Context) *conversationActions {
	target := m.target()
	if target == nil {
		return nil
	}
	x := &conversationActions{r: m.runtime, c: c, cv: target, comp: m.runtime.App.ComposerOn(target.Node, target.ID)}
	if x.readonly() || x.attachmentsLocked() {
		return nil
	}
	return x
}

func (m *windowDockedConversation) replaceProductAttachments(files []view.ProductAttachment) error {
	// target can initialize this mount's draft before the first render. It
	// checks the mount and window lifetimes before selecting anything.
	x := m.attachmentTarget(nil)
	if x == nil || x.cv != m.draft || !unsentDraft(x.cv) || x.r.draftSubmitted(x.cv) ||
		x.comp.AttachmentEditsLocked() || x.comp.Host != x.cv.Node || (m.project != nil && x.comp.Project != m.project.String()) {
		return errors.New("conversation draft cannot accept attachments")
	}
	return stageProductAttachments(x, files)
}

func (m *windowDockedConversation) replaceSessionProductAttachments(id protocol.SessionID, files []view.ProductAttachment) error {
	// Check the mount before resolving a target: a stale request must not
	// select matching history, create a replacement draft or change focus.
	if id == (protocol.SessionID{}) || m.session != id || !m.explicitSession || m.spec.ReadOnly || m.readOnlyHistory ||
		!m.available() || !m.canFocusSession(id) {
		return errors.New("conversation cannot accept attachments")
	}
	// Existing composers hold display/location defaults (including paths or
	// branch names), not authoritative scope IDs. canFocusSession checks the
	// session's project and association; uploadAttachment uses its worktree.
	x := m.attachmentTarget(nil)
	if x == nil || m.session != id || x.cv.ID != id.String() || x.cv == m.draft || x.comp.AttachmentEditsLocked() {
		return errors.New("conversation cannot accept attachments")
	}
	return stageProductAttachments(x, files)
}

func stageProductAttachments(x *conversationActions, files []view.ProductAttachment) error {
	previous := make(map[string]*composer.Attachment)
	manual := len(x.comp.Attachments)
	for _, card := range x.comp.Attachments {
		if card.ProductKey != "" {
			previous[card.ProductKey] = card
			manual--
		}
	}
	if len(files) > composer.MaxAttachments-manual {
		return fmt.Errorf("a message supports up to %d attachments", composer.MaxAttachments)
	}

	// Validate the entire batch before copying or retiring anything. The byte
	// budget applies to this selection, just as for the native picker.
	seen := make(map[string]bool, len(files))
	media := make([]string, len(files))
	remaining := attachmentMaximum
	for i, file := range files {
		if strings.TrimSpace(file.Key) == "" || seen[file.Key] {
			return fmt.Errorf("missing or duplicate product attachment key at position %d", i+1)
		}
		seen[file.Key] = true
		if len(file.Data) == 0 {
			return fmt.Errorf("product attachment at position %d has no data", i+1)
		}
		if len(file.Data) > remaining {
			return fmt.Errorf("selection exceeds %d MiB", attachmentMaximum>>20)
		}
		remaining -= len(file.Data)
		media[i] = file.MediaType
		if media[i] == "" {
			media[i] = "application/octet-stream"
		}
		spec := protocol.AttachmentSpec{Name: file.Name, MediaType: media[i], Size: uint64(len(file.Data))}
		name := strings.TrimSpace(file.Name)
		if name == "" || name == "." || name == ".." || !spec.ValidMetadata() {
			return fmt.Errorf("invalid product attachment filename or media type at position %d", i+1)
		}
	}

	ordered := make([]*composer.Attachment, 0, len(files))
	var added []*composer.Attachment
	for i, file := range files {
		card := previous[file.Key]
		if card != nil && card.Name == file.Name && card.Mime == media[i] && bytes.Equal(card.Data, file.Data) {
			if x.r.attachments != nil {
				if record := x.r.attachments.items[card]; record != nil && !record.removing {
					ordered = append(ordered, card)
					delete(previous, file.Key)
					continue
				}
			}
		}
		card = &composer.Attachment{ProductKey: file.Key, Name: file.Name, PickedName: file.Name, Mime: media[i], Size: int64(len(file.Data)), Data: bytes.Clone(file.Data)}
		added = append(added, card)
		ordered = append(ordered, card)
	}
	for _, card := range previous {
		x.r.retireProductAttachment(x.comp, card)
	}
	if len(added) > 0 {
		x.comp.AttachPicked(nil, added, productAttachmentActions{x})
	}
	// Keep the product selection in the requested order without disturbing the
	// relative order or identity of the other cards.
	x.comp.Attachments = append(slices.DeleteFunc(x.comp.Attachments, func(card *composer.Attachment) bool {
		return card.ProductKey != ""
	}), ordered...)
	x.r.wake()
	return nil
}

type productAttachmentActions struct{ *conversationActions }

// The batch has already passed the UI-thread checks. A subsequent loss of the
// Node connection must surface as an upload failure, not an unstarted card.
func (x productAttachmentActions) Upload(card *composer.Attachment) {
	x.r.uploadAttachment(x.conversationActions, card)
}

func (m *windowDockedConversation) pickAttachments(h *windowViewHost, mode view.AttachmentPickMode, done func(view.AttachmentSelection, error)) bool {
	if mode > view.PickDirectory || m.pickCancel != nil {
		return false
	}
	x := m.attachmentTarget(nil)
	if x == nil {
		return false
	}
	id, project, tree := x.cv.ID, x.comp.Project, x.comp.Worktree
	session, _ := x.r.session(id)
	capacity := composer.MaxAttachments - len(x.comp.Attachments)
	ctx, cancel := context.WithCancel(h.runtime.localRuntime().ctx)
	m.pickToken++
	token := m.pickToken
	m.pickCancel = cancel
	if h.runtime.async(func() {
		var paths []string
		var err error
		switch mode {
		case view.PickSingleFile:
			paths, err = windowPick(h, ctx, func() func(func([]string)) {
				if a := h.runtime.attachments; a != nil {
					return a.native.PickFile
				}
				return nil
			})
		case view.PickMultipleFiles:
			paths, err = h.pickFiles(ctx)
		case view.PickDirectory:
			var p string
			p, err = h.pickFolder(ctx)
			if p != "" {
				paths = []string{filepath.Clean(p)}
			}
		}
		var batch pickedBatch
		if err == nil {
			batch, err = collectPicked(ctx, mode, paths, capacity)
		}
		h.post(func(c *ui.Context) {
			if m.pickToken == token {
				m.pickCancel = nil
			}
			cancel()
			if ctx.Err() != nil {
				return
			}
			current := m.attachmentTarget(c)
			if current == nil || current.cv.ID != id || current.comp != x.comp || current.comp.Project != project || current.comp.Worktree != tree {
				return
			}
			now, _ := current.r.session(id)
			if now.ID != session.ID || now.Worktree != session.Worktree {
				return
			}
			if err == nil && len(batch.cards) > composer.MaxAttachments-len(current.comp.Attachments) {
				err = sourceAttachmentFault("chat_attachment_limit", "too_many", protocol.ErrorCodeInvalidRequest, "attachment capacity changed")
				batch = pickedBatch{}
			}
			if err == nil && len(batch.cards) > 0 {
				current.comp.AttachPicked(c, batch.cards, current)
			}
			if done != nil {
				done(batch.AttachmentSelection, err)
			} else if err != nil {
				m.runtime.attachmentOutcome(c, err)
			}
		})
	}) {
		return true
	}
	cancel()
	if m.pickToken == token {
		m.pickCancel = nil
	}
	return false
}

func (m *windowDockedConversation) readyAttachments() ([]view.ComposerAttachment, bool) {
	x := m.attachmentTarget(nil)
	if x == nil || m.pickCancel != nil {
		return nil, false
	}
	session, _ := x.r.session(x.cv.ID)
	var refs []view.ComposerAttachment
	for _, a := range x.comp.Attachments {
		if x.r.attachments == nil {
			return nil, false
		}
		rec := x.r.attachments.items[a]
		if rec == nil || rec.ready == nil || rec.removing || a.Status != composer.Ready || rec.composer != x.comp || rec.conversation != x.cv.ID || rec.ready.Spec.Worktree != session.Worktree || rec.ready.ID == (protocol.AttachmentID{}) {
			return nil, false
		}
		value := rec.ready
		refs = append(refs, view.ComposerAttachment{Node: x.r.controller.Target(), Worktree: value.Spec.Worktree, ID: value.ID, Name: value.Spec.Name, RelativeName: a.PickedName, Revision: value.Spec.Revision, Size: value.Spec.Size})
	}
	return refs, true
}
