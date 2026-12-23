package composer

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// AttachmentCallbacks connect window-owned effects to the accepted draft
// cards. A nil Remove or Image keeps the preview's behavior.
type AttachmentCallbacks struct {
	// Pick opens the window's file picker in its multi-file mode for this
	// composer; the owner attaches what is chosen (AttachPaths). The composer
	// has no picker of its own: without Pick the attach button is disabled.
	Pick func()
	// Drop receives the full native selection, including directory paths.
	Drop func([]string)
	// FolderDrop binds the workspace tree's typed folder drag at mount.
	FolderDrop func(ui.Element, func(bool), func(Reference))
	Remove     func(*Attachment)
	Image      func(kit.ImageAction, *Attachment)
	// ViewerImage resolves the current gallery item while its viewer is open.
	ViewerImage func(*Attachment) ui.ImageSource
	// Locked holds attachment changes while the first message is admitted.
	Locked func() bool
}

func (s *State) SetAttachmentCallbacks(callbacks *AttachmentCallbacks) {
	s.attachmentCallbacks = callbacks
}

// openFiles asks the window for its file picker, from the attach button and
// the @ picker's Attach files entry.
func (s *State) openFiles(c *ui.Context, ctx *Context) {
	if s.canPickFiles(ctx) {
		s.attachmentCallbacks.Pick()
	}
}

// canPickFiles reports whether files can be chosen: not in a read-only
// conversation, and only where the window offers its picker.
func (s *State) canPickFiles(ctx *Context) bool {
	return !ctx.Readonly && !s.attachmentsLocked() && s.attachmentCallbacks != nil && s.attachmentCallbacks.Pick != nil
}

func (s *State) attachmentsLocked() bool {
	return s.attachmentCallbacks != nil && s.attachmentCallbacks.Locked != nil && s.attachmentCallbacks.Locked()
}

// AttachmentEditsLocked reports the composer lock to callers staging a batch.
func (s *State) AttachmentEditsLocked() bool { return s.attachmentsLocked() }

// SetReferenceChildren keeps an open page tied to its current shared listing.
func (s *State) SetReferenceChildren(children func(Reference) ([]Reference, bool)) {
	s.referenceChildren = children
}

func (s *State) SetReferencePickerOpen(open func()) {
	s.referencePickerOpen = open
}

func (s *State) AttachPaths(c *ui.Context, paths []string, actions Actions) {
	s.attachPaths(c, paths, actions)
}

func (s *State) AttachPicked(c *ui.Context, list []*Attachment, actions Actions) {
	s.add(c, list, actions)
}

func (s *State) DetachAttachment(a *Attachment) {
	if i := slices.Index(s.Attachments, a); i >= 0 {
		defer s.Refresh(AttachmentsPart)
		s.Attachments = slices.Delete(s.Attachments, i, i+1)
		if slices.Contains(s.view.Images, a) {
			s.view.close()
		}
	}
}

// AttachElement adds the attachments of an element picked in the browser,
// its picture and its page context, behind one chip named label at the end
// of the draft: all of them or, over the limit, none. They have no cards
// (Attachment.Chip) and leave when the chip is deleted (dropChipped).
func (s *State) AttachElement(c *ui.Context, id, label string, list []*Attachment, actions Actions) bool {
	if s.attachmentsLocked() {
		return false
	}
	if len(s.Attachments)+len(list) > MaxAttachments {
		kit.Toast(c, kit.Failed, i18n.T(c, "chat_attachment_limit"))
		return false
	}
	// A chip is found by its text: a second element of the same name is
	// numbered.
	name := label
	for n := 2; slices.ContainsFunc(s.References, func(r Reference) bool { return r.Label == name }); n++ {
		name = fmt.Sprintf("%s %d", label, n)
	}
	ref := Reference{ID: id, Kind: Element, Label: name}
	for _, a := range list {
		a.Chip = id
	}
	s.add(c, list, actions)
	s.References = append(s.References, ref)
	if s.Draft != "" && !strings.HasSuffix(s.Draft, " ") && !strings.HasSuffix(s.Draft, "\n") {
		s.Draft += " "
	}
	s.Draft += token(ref) + " "
	s.caret = len([]rune(s.Draft))
	s.focus = true
	s.ref = refState{}
	s.Refresh(DraftPart)
	return true
}

// dropChipped removes the attachments whose chip left the draft.
func (s *State) dropChipped(actions Actions) {
	for _, a := range slices.Clone(s.Attachments) {
		if a.Chip != "" && !slices.ContainsFunc(s.References, func(r Reference) bool { return r.ID == a.Chip }) {
			s.remove(a, actions)
		}
	}
}

// InsertFiles adds normal file-reference tokens; it never submits the draft.
func (s *State) InsertFiles(paths []string, prompt string) {
	if s.Draft != "" {
		s.Draft += "\n\n"
	}
	for _, path := range paths {
		ref := Reference{ID: path, Kind: File, Label: path, Icon: icons.File}
		if !slices.ContainsFunc(s.References, func(value Reference) bool { return value.Kind == File && value.ID == path }) {
			s.References = append(s.References, ref)
		}
		s.Draft += token(ref) + " "
	}
	if prompt != "" {
		s.Draft += "\n" + prompt
	}
	s.Draft = strings.TrimRight(s.Draft, " ")
	s.caret = len([]rune(s.Draft))
	s.focus = true
	s.ref = refState{}
	s.Refresh(DraftPart)
}

// AddReferenceChildren gives each dynamic page first refusal over its own rows.
func (s *State) AddReferenceChildren(children func(Reference) ([]Reference, bool)) {
	previous := s.referenceChildren
	s.referenceChildren = func(page Reference) ([]Reference, bool) {
		if rows, ok := children(page); ok {
			return rows, true
		}
		if previous != nil {
			return previous(page)
		}
		return nil, false
	}
}
