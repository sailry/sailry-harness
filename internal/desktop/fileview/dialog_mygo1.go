//go:build mygo1

package fileview

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type dialogFile struct {
	file conversation.File
	cb   Callbacks
}

func (d *dialogFile) image() conversation.Image {
	if d.file.Image != nil {
		return *d.file.Image
	}
	return conversation.Image{ID: d.file.ID, Name: d.file.Name()}
}

// UpdateDialog publishes a completed read and its available actions. A read
// finishing after dismissal must not reopen the preview.
func (v *View) UpdateDialog(f conversation.File, cb Callbacks) {
	if v.dialog != nil && v.dialog.Peek() != nil {
		v.dialog.Set(&dialogFile{f, cb})
	}
}

// Dialog mounts one preview per opening. Escape, the backdrop and the close
// button clear the owner's flag. A new opening mounts a fresh Dialog.
func Dialog(c *ui.Context, key any, v *View, f conversation.File, open *bool, cb Callbacks) {
	if !*open {
		return
	}
	current := ui.NewSignal(&dialogFile{f, cb})
	v.dialog = current
	ui.OnCleanup(func() {
		if v.dialog == current {
			v.dialog = nil
		}
	})
	dismiss := func(show, _ bool) {
		if !show && v.dialog == current {
			*open = false
			v.editor = nil
			current.Set(nil)
		}
	}
	type surface struct {
		picture bool
		id      string
	}
	ui.DynamicOn(func() surface {
		d := current.Get()
		if d != nil && d.file.Kind == conversation.ImageFile && (d.file.State == conversation.PreviewReady || d.file.State == conversation.PreviewLoading) {
			return surface{true, d.file.ID}
		}
		return surface{}
	}, func(mode surface) {
		if current.Peek() == nil {
			return
		}
		if mode.picture {
			// Only the picture changes as pixels arrive. Keep the mounted
			// viewer (zoom, rotation, pan) and resolve actions at click time.
			v.images.Show([]conversation.Image{current.Peek().image()}, 0)
			kit.ImageViewer(c, &v.images, func(_ conversation.Image) kit.ViewerItem {
				return viewerItem(current.Get().image())
			}, func(a kit.ImageAction, _ conversation.Image) {
				if d := current.Peek(); d != nil && d.cb.Image != nil {
					d.cb.Image(a, d.image())
				}
			})
			ui.Watch(v.images.IsOpen, dismiss)
			return
		}
		shown := ui.NewSignal(true)
		ui.Watch(shown.Get, dismiss)
		size := c.Size()
		kit.Dialog(c, shown, func(panel ui.Element) {
			panel.Key(key).Style(s.Width(func() float32 { return min(960, max(320, size.Get().Width-48)) }),
				s.Height(func() float32 { return min(720, max(240, size.Get().Height-48)) }), s.MinHeight(0))
			panel.OverlayShortcut(ui.Cmd, ui.KeyF, func() {
				if !c.ShortcutRepeated() {
					v.Find()
				}
			})
			ui.Row().Key("bar").Style(s.Width(s.Fill), s.Height(52), s.Shrink(0), s.PaddingStart(16), s.PaddingEnd(52),
				s.Gap(8), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Of(c).Border })).Children(func() {
				ui.DynamicOn(current.Get, func(d *dialogFile) {
					if d != nil {
						Title(c, d.file)
						Tools(c, d.file, d.cb)
					}
				})
			})
			ui.Column().Key("body").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.DynamicOn(current.Get, func(d *dialogFile) {
					if d != nil {
						Content(c, v, d.file.ID, d.file, d.cb)
					}
				})
			})
		}, kit.DialogOptions{Bleed: true})
	})
}
