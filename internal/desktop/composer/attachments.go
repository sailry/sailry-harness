package composer

import (
	"cmp"
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The draft's files: chosen in the window's file picker, dropped on the surface or
// pasted, each a card in a row over the draft, a picture's showing its
// thumbnail, with its transfer's progress, Retry once it failed and Remove. A
// message carries up to MaxAttachments.

// seq numbers the attachments the composer makes.
var seq atomic.Int64

const pastedImageThumbnailEdge = 480

// add makes the draft's attachments of files and hands each to the backend.
// A batch that would pass the limit is refused whole, with the limit's toast
// (attach_drafts).
func (s *State) add(c *ui.Context, list []*Attachment, actions Actions) {
	if s.attachmentsLocked() {
		return
	}
	if len(list) > MaxAttachments-len(s.Attachments) {
		if c != nil {
			kit.Toast(c, kit.Failed, i18n.T(c, "chat_attachment_limit"))
		}
		return
	}
	defer s.Refresh(AttachmentsPart)
	for _, a := range list {
		a.ID = fmt.Sprintf("attachment-%d", seq.Add(1))
		s.Attachments = append(s.Attachments, a)
		actions.Upload(a)
	}
}

// attachPaths stages paths dropped on the surface or pasted. Their names and
// kinds come from the paths; the backend validates and reads supported files.
func (s *State) attachPaths(c *ui.Context, paths []string, actions Actions) {
	var list []*Attachment
	for _, path := range paths {
		list = append(list, &Attachment{Name: filepath.Base(path), Path: path, Mime: mimeOf(path)})
	}
	s.add(c, list, actions)
}

// pastedImages are the picture formats a paste attaches besides the PNG the
// system's own picture format is read as, with their file extensions.
var pastedImages = []struct {
	format    transfer.Format
	extension string
}{
	{transfer.PNG, "png"}, {"image/jpeg", "jpg"}, {"image/gif", "gif"}, {"image/webp", "webp"},
}

// paste attaches what was copied into the draft (paste_attachments): copied
// file paths and a copied picture, named Image N by its place among the draft's
// files, its thumbnail decoded from it. Copied files come with their names as
// text, so they attach whatever text the clipboard has; a picture attaches only
// when the clipboard has no text, which is the draft's otherwise. It reports
// whether it took the paste.
func (s *State) paste(c *ui.Context, text string, actions Actions) bool {
	if s.attachmentsLocked() {
		return false
	}
	sv := c.Clipboard()
	offered := sv.Formats()
	var list []*Attachment
	if slices.Contains(offered, transfer.FileList) {
		if paths, err := sv.Data(transfer.FileList).Files(); err == nil {
			for _, path := range paths {
				list = append(list, &Attachment{Name: filepath.Base(path), Path: path, Mime: mimeOf(path)})
			}
		}
	}
	if len(list) == 0 && text == "" {
		for _, image := range pastedImages {
			if !slices.Contains(offered, image.format) {
				continue
			}
			data, err := sv.Data(image.format).Read(image.format)
			if err != nil || len(data) == 0 {
				continue
			}
			// Number pasted images after collecting the supported formats.
			a := &Attachment{Name: "." + image.extension, Mime: string(image.format), Size: int64(len(data)), Data: data}
			if b, err := ui.DecodeBitmapScaled(data, pastedImageThumbnailEdge); err == nil {
				a.Image = b
			}
			list = append(list, a)
			break
		}
	}
	if len(list) == 0 {
		return false
	}

	for _, a := range list {
		if a.Data != nil {
			a.Name = i18n.T(c, "chat_clipboard_image", "count", len(s.Attachments)+1) + a.Name
		}
	}
	s.add(c, list, actions)
	return true
}

// mimeOf guesses a file's type from its extension, for its icon and kind.
func mimeOf(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".pdf":
		return "application/pdf"
	case ".md", ".markdown":
		return "text/markdown"
	case ".go", ".rs", ".ts", ".js", ".py", ".swift", ".c", ".h":
		return "text/x-source"
	case ".json":
		return "application/json"
	case ".txt", ".log":
		return "text/plain"
	}
	return "application/octet-stream"
}

// size is a byte count as the attachments' metadata says it.
func size(c *ui.Context, n int64) string {
	switch {
	case n < 1024:
		return i18n.T(c, "chat_attachment_bytes", "value", n)
	case n < 1024*1024:
		return i18n.T(c, "chat_attachment_kibibytes", "value", fmt.Sprintf("%.1f", float64(n)/1024))
	}
	return i18n.T(c, "chat_attachment_mebibytes", "value", fmt.Sprintf("%.1f", float64(n)/(1024*1024)))
}

// status is the line under a card's name while it travels or failed, "" once
// it is ready.
func status(c *ui.Context, a *Attachment) string {
	switch a.Status {
	case Preparing:
		return i18n.T(c, "files_upload_preparing")
	case Sending:
		return i18n.T(c, "files_upload_sending")
	case Publishing:
		return i18n.T(c, "files_upload_publishing")
	case Failed:
		if a.Error != "" {
			return i18n.T(c, a.Error)
		}
		return i18n.T(c, "chat_attachment_unknown")
	case Uncertain:
		return i18n.T(c, "chat_attachment_unknown")
	case Removing:
		return i18n.T(c, "chat_attachment_removing")
	}
	return ""
}

type attachmentViewer struct {
	kit.Viewer[*Attachment]
	originalFor *Attachment
	original    *ui.Bitmap
}

func (v *attachmentViewer) releaseOriginal() {
	if v.original != nil {
		v.original.Update(image.NewRGBA(image.Rectangle{}))
	}
	v.originalFor, v.original = nil, nil
}

func (v *attachmentViewer) close() {
	v.releaseOriginal()
	v.Viewer.Close()
}

func (s *State) viewerImage(a *Attachment) ui.ImageSource {
	v := &s.view
	if v.originalFor != a {
		v.releaseOriginal()
		v.originalFor = a
		w, h := ui.ImageSize(a.Image)
		if len(a.Data) > 0 && a.ImageRevision == "" && max(w, h) == pastedImageThumbnailEdge {
			v.original, _ = ui.DecodeBitmap(a.Data)
		}
	}
	if v.original != nil {
		return v.original
	}
	if s.attachmentCallbacks != nil && s.attachmentCallbacks.ViewerImage != nil {
		return s.attachmentCallbacks.ViewerImage(a)
	}
	return a.Image
}

// attachmentDisplay captures the fields that determine a card's contents.
// Progress has separate bindings on the draft, and the queue receives
// fresh attachment records even on unrelated deliveries.
type attachmentDisplay struct {
	name, mime, path, err, revision string
	size                            int64
	status                          AttachmentStatus
	image                           ui.ImageSource
}

func (a *Attachment) display() attachmentDisplay {
	return attachmentDisplay{a.Name, a.Mime, a.Path, a.Error, a.ImageRevision, a.Size, a.Status, a.Image}
}

// attachments is Kit's AttachmentGroup, a row of cards scrolling sideways,
// its ends fading into the surface.
func (s *State) attachments(c *ui.Context, actions Actions) {
	kit.ImageViewer(c, &s.view.Viewer, func(a *Attachment) kit.ViewerItem {
		return kit.ViewerItem{Source: s.viewerImage(a), Name: a.Name}
	}, func(action kit.ImageAction, a *Attachment) {
		if s.attachmentCallbacks != nil && s.attachmentCallbacks.Image != nil {
			s.attachmentCallbacks.Image(action, a)
			return
		}
		kit.PreviewNotice(c)
	})
	ui.Watch(s.view.IsOpen, func(open, _ bool) {
		if !open {
			s.view.releaseOriginal()
		}
	})
	// Keep the scroll view while any cards remain. A transfer can finish
	// while another card owns a press, hover or tooltip.
	visible := func() []*Attachment {
		var list []*Attachment
		for _, a := range s.Attachments {
			if a.Chip == "" {
				list = append(list, a)
			}
		}
		return list
	}
	type card struct {
		file    *Attachment
		display attachmentDisplay
		locked  bool
	}
	cards := func() []card {
		s.observe(AttachmentsPart)
		locked := s.attachmentsLocked()
		items := make([]card, 0, len(s.Attachments))
		for _, a := range s.Attachments {
			if a.Chip == "" {
				items = append(items, card{a, a.display(), locked})
			}
		}
		return items
	}
	ui.Show(func() bool {
		s.observe(AttachmentsPart)
		return slices.ContainsFunc(s.Attachments, func(a *Attachment) bool { return a.Chip == "" })
	}, func() {
		ui.Dynamic(func() {
			attachmentStrip(c, func() {
				ui.For(cards, func(item card) *Attachment { return item.file }, func(item card) {
					edits := actions
					if item.locked {
						edits = nil
					}
					ui.Dynamic(func() { s.card(c, item.file, func() { s.showImage(item.file, visible()) }, edits) })
				})
			}).Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8, 2, 2, 2))
		})
	})
}

// strip is the row of list's cards. With actions nil the cards only show
// the files, as a queued message's editor does: no Retry or Remove.
func (s *State) strip(c *ui.Context, list []*Attachment, actions Actions) ui.Element {
	return attachmentStrip(c, func() {
		for _, a := range list {
			s.card(c, a, func() { s.showImage(a, list) }, actions)
		}
	})
}

func attachmentStrip(c *ui.Context, body func()) ui.Element {
	// A mask shows as much as its alpha: the stops between the faded ends
	// are opaque, as a theme's muted fill may be all but transparent.
	shown := theme.Of(c).Muted
	shown.A = 255
	return ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Gap(8)).Children(body).Mask(ui.Mask{Image: ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
		{Color: shown.Alpha(0), At: 0}, {Color: shown, At: 0.03}, {Color: shown, At: 0.97}, {Color: shown.Alpha(0), At: 1},
	}}})
}

// card is Kit's Attachment: a picture as its rounded thumbnail; a file as
// its icon tile beside its name and kind and size. A card shows its
// transfer's state: a spinner or the progress over the media, a red
// border with Retry once failed; Remove shows on hover. A picture opens
// the viewer over the current gallery; with actions nil the card has neither
// Retry nor Remove.
func (s *State) card(c *ui.Context, a *Attachment, open func(), actions Actions) {
	p := theme.Of(c)
	failed := a.Status == Failed || a.Status == Uncertain
	busy := a.Status == Preparing || a.Status == Sending || a.Status == Publishing || a.Status == Removing
	tip := status(c, a)
	if tip == "" {
		tip = a.Name
	}
	box := ui.Row().Style(style.NoShrink(true), style.Radius(p.Radius2xl()), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Background), style.Align(style.Center)).Label(a.Name)
	kit.Tooltip(c, box, tip)
	pose := style.Of(style.Opacity(0), style.Scale(.9))
	box.Style(style.Enter(pose), style.Exit(pose), ui.Animate(&ui.Transition{Opacity: true, Pose: true}))
	if failed {
		box.Style(style.BorderColor(p.Danger))
	}
	if a.Image != nil {
		box.Style(style.Padding(4))
	} else {
		box.Style(style.Padding(6, 12, 6, 6), style.Gap(8))
	}
	media := func(w, h float32) {
		ui.Box().Style(style.Width(w), style.Height(h), style.NoShrink(true), style.Radius(p.RadiusLg), style.Background(p.Muted), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			if a.Image != nil {
				kit.Image(c, a.Image, kit.ImageProps{Width: w, Height: h, Variant: kit.ImageBorderless, Alt: a.Name, OnOpen: open})
			} else {
				ui.Image(icons.FileTypeIcon(cmp.Or(a.Path, a.Name))).Fit(ui.Contain).Style(style.Width(24), style.Height(24))
			}
			if busy {
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Align(style.Center), style.Justify(style.Center), style.Background(p.Background.Alpha(0.6))).Children(func() {
					if a.Status == Sending {
						ui.Text(func() string {
							s.observe(AttachmentProgressPart)
							s.observe(AttachmentsPart)
							return fmt.Sprintf("%d%%", int(a.Progress*100))
						}).Style(style.FontSize(kit.CaptionFont))
					} else {
						kit.Busy(c).Label(tip)
					}
				})
			}
		})
	}
	box.Children(func() {
		if a.Image != nil {
			media(56, 56)
		} else {
			media(40, 40)
			ui.Column().Style(style.MaxWidth(180), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
				ui.Text(a.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
				line := status(c, a)
				if line == "" {
					kind := i18n.T(c, "chat_attachment_file")
					if a.Mime != "" && a.Mime != "application/octet-stream" {
						kind = a.Mime
					}
					line = i18n.T(c, "chat_attachment_metadata", "kind", kind, "size", size(c, a.Size))
				}
				t := ui.Text(line).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
				if failed {
					t.Style(style.TextColor(p.Danger))
				}
			})
		}
		if a.Status == Sending {
			ui.Box().Style(style.Position(style.Absolute), style.Left(8), style.Right(8), style.Bottom(2), style.Height(2), style.Radius(1), style.Background(p.Border)).
				Children(func() {
					ui.Box().Style(style.Width(func() style.Length {
						s.observe(AttachmentProgressPart)
						s.observe(AttachmentsPart)
						return style.Percent(a.Progress * 100)
					}), style.Height(style.Fill), style.Radius(1), style.Background(p.Primary))
				})
		}
		if actions == nil {
			return
		}
		corner := ui.Row().Style(style.Position(style.Absolute), style.Top(-6), style.Right(-6), style.Gap(2))
		hover := ui.NewSignal(false)
		box.OnHover(hover.Set)
		corner.Children(func() {
			if failed {
				round(c, p, "retry", icons.RotateCw, i18n.T(c, "chat_retry"), func() {
					actions.Upload(a)
					s.Refresh(AttachmentsPart)
				})
			}
			if a.Status != Removing && a.Status != Publishing {
				ui.Show(func() bool { return hover.Get() || failed }, func() {
					round(c, p, "remove", icons.Close, i18n.T(c, "chat_attachment_remove"), func() { s.remove(a, actions) })
				})
			}
		})
	})
}

// showImage opens the image viewer on a, stepping through the pictures
// of list, the draft's or a queued message's.
func (s *State) showImage(a *Attachment, list []*Attachment) {
	var shown []*Attachment
	at := 0
	for _, x := range list {
		if x == a {
			at = len(shown)
		}
		if x.Image != nil {
			shown = append(shown, x)
		}
	}
	s.view.Show(shown, at)
}

// round is a card's 20 DIP round action over its corner.
func round(c *ui.Context, p *theme.Palette, key string, icon *ui.SVG, label string, fn func()) {
	b := ui.ButtonBase().Label(label)
	kit.Tooltip(c, b, label)
	b.Style(style.Size(20), style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Background(p.Foreground), style.TextColor(p.Background), style.Hover(style.Background(p.Foreground.Alpha(.85))))
	b.Children(func() { ui.Icon(icon).Style(style.FontSize(12)) }).OnClick(fn)
}

// remove takes a file out of the active draft. A saved or outgoing draft can
// still own it, in which case detaching the card must not discard the file.
func (s *State) remove(a *Attachment, actions Actions) {
	if s.attachmentsLocked() {
		return
	}
	held := s.holdsDraftAttachment(a)
	if !held && s.attachmentCallbacks != nil && s.attachmentCallbacks.Remove != nil {
		s.attachmentCallbacks.Remove(a)
		return
	}
	s.DetachAttachment(a)
	if !held {
		actions.Discard(a)
	}
}
