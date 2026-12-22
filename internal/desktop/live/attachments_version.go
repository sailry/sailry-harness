package live

import (
	"encoding/hex"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A published card can refer to a legacy source stamp or a content
// revision. Only an otherwise valid response for the same worktree and
// file may offer a newer version. The rejected stream is already closed.
type publishedVersionChange struct {
	error
	digest string
}

func (change *publishedVersionChange) Unwrap() error { return change.error }

type publicationRetry struct {
	owner  *Runtime
	file   attachmentDescriptor
	action string
	digest string
	retry  func(attachmentDescriptor)
}

func (r *Runtime) pendingPublicationRetry() *ui.Signal[*publicationRetry] {
	if state := r.localRuntime().attachments; state != nil {
		return state.retry
	}
	return nil
}

func (r *Runtime) currentPublication(file attachmentDescriptor) bool {
	if r.attachments == nil || r.attachments.ctx.Err() != nil || file.publication == "" || file.revision == nil {
		return false
	}
	current, ok := r.attachmentDescriptor(file.session.String(), file.publication)
	return ok && current.publication == file.publication && current.session == file.session && current.worktree == file.worktree &&
		current.path == file.path && current.revision != nil && *current.revision == *file.revision
}

// Recheck the card on acceptance. Pin this one operation to the bytes
// identified by the Node and leave the historical card unchanged.
func (r *Runtime) offerPublicationRetry(file attachmentDescriptor, err error, action string, retry func(attachmentDescriptor)) bool {
	var change *publishedVersionChange
	if !errors.As(err, &change) || !r.currentPublication(file) {
		return false
	}
	if len(change.digest) != 64 {
		return false
	}
	if _, e := hex.DecodeString(change.digest); e != nil {
		return false
	}
	pending := r.pendingPublicationRetry()
	if pending == nil {
		return false
	}
	if old := pending.Peek(); old != nil {
		return old.owner == r && old.file.session == file.session && old.file.publication == file.publication && old.action == action
	}
	pending.Set(&publicationRetry{owner: r, file: file, action: action, digest: change.digest, retry: retry})
	return true
}

func (r *Runtime) dismissPublicationRetry(session protocol.SessionID) {
	if pending := r.pendingPublicationRetry(); pending != nil {
		if p := pending.Peek(); p != nil && p.owner == r && (session == (protocol.SessionID{}) || p.file.session == session) {
			pending.Set(nil)
		}
	}
}

func (r *Runtime) renderPublicationRetry(c *ui.Context) {
	pending := r.pendingPublicationRetry()
	if pending == nil {
		return
	}
	ui.DynamicOn(pending.Get, func(p *publicationRetry) {
		if p == nil {
			return
		}
		kit.Confirm(c, ui.NewSignal(true), func() kit.Confirmation {
			return kit.Confirmation{
				Title:   i18n.T(c, "files_use_current_version"),
				Message: strings.Join(strings.Fields(p.file.path), " "),
				Buttons: []string{i18n.T(c, "settings_cancel"), i18n.T(c, p.action)},
			}
		}, func(answer int) {
			if pending.Peek() != p {
				return
			}
			pending.Set(nil)
			if answer == 1 && p.owner.currentPublication(p.file) {
				updated := p.file
				updated.revision = cloneAttachmentRevision(&p.digest)
				updated.publication = ""
				p.retry(updated)
			}
		})
	})
}
