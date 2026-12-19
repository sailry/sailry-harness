//go:build !mygo1

package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Markdown renders read-only CommonMark with Kit's themed code blocks, tables, and links.
func Markdown(c *ui.Context, src string, props MarkdownProps) ui.Element {
	return kit.Markdown(c, src, props)
}

func SwitchRow(c *ui.Context, key any, title, description string, value *bool) bool {
	return kit.SwitchRow(c, key, title, description, value)
}

// FormSwitch renders a compact, rounded-bordered toggle field for forms and dialogs.
func FormSwitch(c *ui.Context, key any, title, description string, on *bool, disabled bool) bool {
	return kit.FormSwitch(c, key, title, description, on, disabled)
}

func SelectField(c *ui.Context, id string, chosen *string, props SelectProps) (ui.Element, bool) {
	return kit.SelectField(c, id, chosen, props)
}

// AvatarPicker is an editor's avatar button: the avatar as it looks now,
// opening a popover of generated pictures, Default and Shuffle, to choose
// from. Choosing sets *avatar; the editor's Save stores it.
func AvatarPicker(c *ui.Context, key any, avatar *string, props AvatarPickerProps) ui.Element {
	return kit.AvatarPicker(c, key, avatar, props)
}

// BotAvatarPicker is a Bot editor's avatar button, opening a moving
// preview, the shapes and the colors. Choosing sets *avatar.
func BotAvatarPicker(c *ui.Context, key any, avatar *string, props BotAvatarPickerProps) ui.Element {
	return kit.BotAvatarPicker(c, key, avatar, props)
}

// SidebarSearch draws a full-width filter with an inset clear and close action.
func SidebarSearch(c *ui.Context, query *string, open *bool, label, placeholder, closeLabel string) {
	kit.SidebarSearch(c, query, open, label, placeholder, closeLabel)
}

func Code(c *ui.Context, box ui.Element, text string, opts CodeOptions) { kit.Code(c, box, text, opts) }
func Diff(c *ui.Context, box ui.Element, old, next string, opts DiffOptions) {
	kit.Diff(c, box, old, next, opts)
}
func Command(c *ui.Context, key any, open *bool, query *string, index *int, items []CommandItem, props CommandProps, pick func(int)) {
	kit.Command(c, key, open, query, index, items, props, pick)
}
func AlertDialog(c *ui.Context, open *bool, title, message string, buttons ...string) int {
	return kit.AlertDialog(c, open, title, message, buttons...)
}

// Confirm asks through the system's dialog, as AlertDialog does, with the
// default, cancel and destructive buttons chosen. It returns the button
// pressed, -1 while the dialog waits.
func Confirm(c *ui.Context, open *bool, request Confirmation) int {
	return kit.Confirm(c, open, request)
}

func Segmented(c *ui.Context, key any, selected *int, options []string, props SegmentedProps) ui.Element {
	return kit.Segmented(c, key, selected, options, props)
}

// Dialog hosts module-owned content in the same modal surface as the Shell.
func Dialog(c *ui.Context, open *bool, content func(), options ...DialogOptions) ui.Element {
	return kit.Dialog(c, open, content, options...)
}

// BareDialog hosts custom-framed modal content (such as a brand-header auth
// sheet) over the Shell's modal backdrop with Escape and backdrop dismissal.
func BareDialog(c *ui.Context, open *bool, content func()) ui.Element {
	return kit.BareDialog(c, open, content)
}

// Popover shows content in a floating frosted panel anchored to anchor while
// *open is true; pressing outside or Escape closes it.
func Popover(c *ui.Context, anchor ui.Element, open *bool, content func()) ui.Element {
	return kit.Popover(c, anchor, open, content)
}

// FormDialog hosts a native module's fields inside the Shell's standard dialog.
// The Shell provides the backdrop, keyboard dismissal, header and action row.
func FormDialog(c *ui.Context, open *bool, title string, body, actions func()) {
	w, _ := c.Size()
	width := float32(380)
	if w > 0 {
		width = min(width, max(w-40-2*kit.DialogInset, 0))
	}
	kit.Dialog(c, open, func() {
		ui.Column(c.Key("form")).Width(width).Gap(12).Children(func() {
			kit.DialogHeader(c, title)
			body()
			if actions != nil {
				kit.DialogFooter(c, actions)
			}
		})
	})
}

// SecretInput renders a single-line secret field with a show/hide eye toggle.
func SecretInput(c *ui.Context, value *string, shown *bool, options SecretInputProps) ui.Element {
	return kit.SecretInput(c, value, shown, options)
}

// Breadcrumbs renders a clickable path breadcrumb track with ChevronRight
// separators and a subtle root hard-drive glyph for "/".
func Breadcrumbs(c *ui.Context, key any, segments []string, disabled bool, onSelect func(index int)) ui.Element {
	p := theme.Of(c)
	row := ui.Row(c.Key(key)).FillWidth().MinWidth(0).Clip().Gap(2).AlignItems(ui.Center).Disabled(disabled)
	row.Children(func() {
		for i, seg := range segments {
			idx := i
			if i > 0 {
				ui.Icon(c.Key(-i), icons.ChevronRight).FontSize(13).Shrink(0).TextColor(p.MutedForeground.Alpha(0.55))
			}
			isCurrent := i+1 == len(segments)
			tone := p.MutedForeground
			if isCurrent {
				tone = p.Foreground
			}
			b := kit.Ghost(c.Key(i), seg, false).Height(24).MinWidth(0).Shrink(1).Padding(0, 6).Gap(4).Disabled(disabled).Tooltip(seg)
			b.Children(func() {
				if i == 0 && seg == "/" {
					ui.Icon(c, icons.HardDrive).FontSize(13).Shrink(0).TextColor(tone)
				}
				ui.Text(c, seg).FontSize(kit.RowFont).TextColor(tone).MinWidth(0).SingleLine()
			})
			if onSelect != nil {
				b.OnClick(func() { onSelect(idx) })
			}
		}
	})
	return row
}
