package live

import (
	"context"
	"errors"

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
	x := &conversationActions{r: m.runtime, c: c, cv: target, comp: m.runtime.App.Composer(target.ID)}
	if x.readonly() || x.attachmentsLocked() {
		return nil
	}
	return x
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
	ctx, cancel := context.WithCancel(m.runtime.ctx)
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
				paths = []string{p}
			}
		}
		var batch pickedBatch
		if err == nil {
			batch, err = collectPicked(ctx, mode, paths, capacity)
		}
		h.post(func(c *ui.Context) {
			if ctx.Err() != nil {
				return
			}
			m.pickCancel = nil
			cancel()
			current := m.attachmentTarget(c)
			if current == nil || current.cv.ID != id || current.comp != x.comp || current.comp.Project != project || current.comp.Worktree != tree {
				return
			}
			now, _ := current.r.session(id)
			if now.ID != session.ID || now.Worktree != session.Worktree {
				return
			}
			if err == nil && len(batch.cards) > composer.MaxAttachments-len(current.comp.Attachments) {
				err = errors.New("attachment capacity changed")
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
	m.pickCancel = nil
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
