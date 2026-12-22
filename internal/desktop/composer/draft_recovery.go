package composer

import (
	"slices"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

type savedDraft struct {
	text, host  string
	references  []Reference
	attachments []*Attachment
}

type draftRecovery struct {
	drafts   []*savedDraft
	open     bool
	outgoing []*Attachment
	pending  func() bool
}

// KeepFailedDraft keeps a rejected send's input, not the settings it would
// have run with. A newer draft is left in place.
func (s *State) KeepFailedDraft(m Message, restoreNow bool) {
	text := m.draftText
	if text == "" {
		text = m.Text
	}
	d := &savedDraft{text: text, host: m.draftHost, references: slices.Clone(m.References), attachments: slices.Clone(m.Attachments)}
	if restoreNow && s.draftEmpty() && d.onHost(s.Host) {
		s.applyDraft(d)
		return
	}
	s.recovery.drafts = append(s.recovery.drafts, d)
	s.Refresh(ActivityPart)
}

// Idle reports whether the composer holds no user draft, attachments,
// recovery entries, active run, dictation or open popovers.
func (s *State) Idle() bool {
	if s == nil {
		return true
	}
	for _, open := range s.act.badges {
		if *open {
			return false
		}
	}
	return !s.in.approvals && !s.in.question && !s.in.receipts && s.in.asked == "" &&
		!s.act.progress && !s.act.commands && !s.act.children &&
		!s.pluginEdit.composing && s.pluginEdit.pending == nil &&
		s.Draft == "" && len(s.Attachments) == 0 && len(s.References) == 0 &&
		!s.Running && !s.Stoppable && s.Dictation.Phase == Idle &&
		len(s.recovery.drafts) == 0 && len(s.recovery.outgoing) == 0 && s.recovery.pending == nil &&
		!s.picker && !s.settings && (s.projectPicker == nil || !s.projectPicker.pending) &&
		!s.queueOpen && s.queue.editing == "" && s.queue.text == "" && !s.queue.saving && !s.queue.loading &&
		len(s.view.Images) == 0
}

// ClearLiveCallbacks drops closures and surface callbacks held for the
// controller before a retained composer leaves view.
func (s *State) ClearLiveCallbacks() {
	if s == nil {
		return
	}
	s.pluginControls = nil
	s.pluginCommand = nil
	s.statusCallbacks = nil
	s.ActivityCallbacks = nil
	s.Metrics = nil
	s.Indicator = nil
	s.SelectTeam = nil
	s.attachmentCallbacks = nil
	s.referenceChildren = nil
	s.referencePickerOpen = nil
	s.view.close()
}

// HoldOutgoingAttachments keeps the staged files valid even if a newer draft
// removes one of their cards or reference chips while admission is pending.
func (s *State) HoldOutgoingAttachments(files []*Attachment, pending func() bool) {
	if len(files) == 0 {
		pending = nil
	}
	s.recovery.outgoing, s.recovery.pending = slices.Clone(files), pending
}

func (s *State) ReleaseCommittedAttachment(a *Attachment) {
	if slices.Contains(s.view.Images, a) {
		s.view.close()
	}
	r := &s.recovery
	if i := slices.Index(r.outgoing, a); i >= 0 {
		r.outgoing = slices.Delete(r.outgoing, i, i+1)
		if len(r.outgoing) == 0 {
			r.outgoing, r.pending = nil, nil
		}
	}
}

func (s *State) holdsDraftAttachment(a *Attachment) bool {
	r := &s.recovery
	return r.pending != nil && r.pending() && slices.Contains(r.outgoing, a) ||
		slices.ContainsFunc(r.drafts, func(d *savedDraft) bool { return slices.Contains(d.attachments, a) })
}

func (s *State) draftEmpty() bool {
	return s.Draft == "" && len(s.References) == 0 && len(s.Attachments) == 0
}

func (d *savedDraft) onHost(host string) bool {
	return len(d.attachments) == 0 || d.host == "" || d.host == host
}

func (s *State) applyDraft(d *savedDraft) {
	s.Draft, s.References, s.Attachments = d.text, d.references, d.attachments
	s.referenceDraft = ""
	if slices.ContainsFunc(d.references, func(r Reference) bool { return r.chipStarts != nil }) {
		s.referenceDraft = d.text
	}
	s.ref = refState{}
	s.caret = utf8.RuneCountInString(d.text)
	s.Refresh(DraftPart, AttachmentsPart)
}

func (s *State) draftRecovery(c *ui.Context, ctx *Context) {
	r := &s.recovery
	ui.Watch(func() uint64 { return s.observe(ActivityPart) }, func(_, _ uint64) {
		if r.pending != nil && !r.pending() {
			r.outgoing, r.pending = nil, nil
		}
	})
	drafts := ui.NewMemoFunc(func() []*savedDraft {
		s.observe(ActivityPart)
		return slices.Clone(r.drafts)
	}, slices.Equal[[]*savedDraft])
	ui.Dynamic(func() {
		s.draftList(c, ctx, drafts.Get())
	})
}

func (s *State) draftList(c *ui.Context, ctx *Context, drafts []*savedDraft) {
	r := &s.recovery
	if len(drafts) == 0 {
		r.open = false
		return
	}
	label := i18n.T(c, "chat_restore_draft")
	trigger := chip(c, label, r.open, func() {
		ui.Icon(icons.Restore).Style(style.FontSize(14))
		chipText(c, label)
	}).HasPopup(ui.PopupDialog)
	open := activityToggle(trigger, &r.open)
	kit.Popover(c, trigger, open, func(panel ui.Element) {
		panel.Style(style.Width(344), style.Padding(12), style.Gap(8)).Children(func() {
			ui.ScrollView().Style(style.MaxHeight(240), style.Gap(8)).Children(func() {
				for _, d := range drafts {
					ui.Column().Style(style.Gap(4)).Children(func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Text(d.text).Style(style.FontSize(kit.RowFont), style.Grow(1), style.MinWidth(0), style.MaxLines(3)).Selectable()
							blocked := func() bool {
								return ctx.Readonly || s.attachmentsLocked() || s.Dictation.Phase != Idle || !s.draftEmpty() || !d.onHost(s.Host)
							}
							reason := ui.NewMemo(func() string {
								s.observe(ActivityPart)
								s.observe(DraftPart)
								s.observe(AttachmentsPart)
								s.observe(RunPart)
								s.observe(LocationPart)
								if !s.draftEmpty() {
									return i18n.T(c, "queue_draft_present")
								}
								if blocked() {
									return i18n.T(c, "chat_restore_unavailable")
								}
								return ""
							})
							ui.Dynamic(func() {
								hint := reason.Get()
								kit.IconButtonHint(c, icons.Restore, label, hint, 28, false).Disabled(hint != "").OnClick(func() {
									if i := slices.Index(r.drafts, d); i >= 0 && !blocked() {
										s.applyDraft(d)
										r.drafts = slices.Delete(r.drafts, i, i+1)
										open.Set(false)
										s.Focus()
										s.Refresh(ActivityPart)
									}
								})
							})
						})
						if len(d.attachments) > 0 {
							ui.Dynamic(func() { s.strip(c, d.attachments, nil).Style(style.NoShrink(true)) })
						}
					})
				}
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 8})
}
