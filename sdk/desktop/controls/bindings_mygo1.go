//go:build mygo1

package controls

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Markdown keeps the same view mounted as its source changes.
func Markdown[V ui.StringValue](c *ui.Context, src V, props MarkdownProps) ui.Element {
	return kit.Markdown(c, src, props).Element
}

func Code[V ui.StringValue](c *ui.Context, box ui.Element, text V, opts CodeOptions) {
	kit.Code(c, box, text, opts)
}

func Diff[A, B ui.StringValue](c *ui.Context, box ui.Element, old A, next B, opts DiffOptions) {
	kit.Diff(c, box, old, next, opts)
}

// SwitchRow binds the switch to value. Observe value for changes.
func SwitchRow(c *ui.Context, key any, title, description string, value *ui.Signal[bool]) ui.Element {
	return kit.SwitchRow(c, key, title, description, value)
}

// FormSwitch returns the switch bound to on, inside a bordered form field.
func FormSwitch(c *ui.Context, key any, title, description string, on *ui.Signal[bool], disabled bool) ui.Element {
	return kit.FormSwitch(c, key, title, description, on, disabled)
}

// SelectField updates chosen when the user picks a different option.
func SelectField(c *ui.Context, id string, chosen *ui.Signal[string], props SelectProps) ui.Element {
	return kit.SelectField(c, id, chosen, props)
}

func Segmented(c *ui.Context, key any, selected *ui.Signal[int], options []string, props SegmentedProps) ui.Element {
	return kit.Segmented(c, key, selected, options, props)
}

// AvatarPicker updates the draft avatar; the editor's Save stores it.
func AvatarPicker(c *ui.Context, key any, avatar *ui.Signal[string], props AvatarPickerProps) ui.Element {
	return kit.AvatarPicker(c, key, avatar, props)
}

// BotAvatarPicker opens a moving preview and writes the chosen avatar.
func BotAvatarPicker(c *ui.Context, key any, avatar *ui.Signal[string], props BotAvatarPickerProps) ui.Element {
	return kit.BotAvatarPicker(c, key, avatar, props)
}

// SecretInput keeps the same editor mounted while shown changes.
func SecretInput(c *ui.Context, value *ui.Signal[string], shown *ui.Signal[bool], options SecretInputProps) *ui.TextInputElement {
	return kit.SecretInput(c, value, shown, options)
}

// SidebarSearch draws a full-width filter with an inset clear and close action.
func SidebarSearch(c *ui.Context, query *ui.Signal[string], open *ui.Signal[bool], label, placeholder, closeLabel string) {
	kit.SidebarSearch(c, query, open, label, placeholder, closeLabel)
}

// Command reads items while open. Read query in items to filter the rows.
func Command(c *ui.Context, key any, open *ui.Signal[bool], query *ui.Signal[string], index *ui.Signal[int], items func() []CommandItem, props CommandProps, pick func(int)) {
	kit.Command(c, key, open, query, index, items, props, pick)
}

// AlertDialog passes the chosen button index to answer after closing.
func AlertDialog(c *ui.Context, open *ui.Signal[bool], title, message string, answer func(int), buttons ...string) {
	kit.AlertDialog(c, open, title, message, answer, buttons...)
}

// Confirm observes request while open and answers only the current request.
func Confirm(c *ui.Context, open *ui.Signal[bool], request func() Confirmation, answer func(int)) {
	kit.Confirm(c, open, request, answer)
}

// Dialog passes the mounted panel to content for sizing and labeling.
func Dialog(c *ui.Context, open *ui.Signal[bool], content func(ui.Element), options ...DialogOptions) {
	kit.Dialog(c, open, content, options...)
}

// BareDialog leaves the close control to the module.
func BareDialog(c *ui.Context, open *ui.Signal[bool], content func(ui.Element)) {
	kit.BareDialog(c, open, content)
}

// Popover passes its mounted panel to content on each open.
func Popover(c *ui.Context, anchor ui.Element, open *ui.Signal[bool], content func(ui.Element)) {
	kit.Popover(c, anchor, open, content)
}

// FormDialog hosts the fields inside the Shell's standard dialog.
func FormDialog(c *ui.Context, open *ui.Signal[bool], title string, body, actions func()) {
	size := c.Size()
	kit.Dialog(c, open, func(panel ui.Element) {
		panel.Label(title)
		ui.Column().Key("form").Style(s.Gap(12), s.Width(func() float32 {
			if w := size.Get().Width; w > 0 {
				return min(380, max(w-40-2*kit.DialogInset, 0))
			}
			return 380
		})).Children(func() {
			kit.DialogHeader(c, title)
			body()
			if actions != nil {
				kit.DialogFooter(c, actions)
			}
		})
	})
}

// Breadcrumbs renders a clickable path with a drive glyph for the root.
func Breadcrumbs(c *ui.Context, key any, segments []string, disabled bool, onSelect func(index int)) ui.Element {
	row := ui.Row().Key(key).Style(s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip), s.Gap(2), s.Align(s.Center)).Disabled(disabled)
	return row.Children(func() {
		for i, seg := range segments {
			if i > 0 {
				ui.Icon(icons.ChevronRight).Key(-i).Style(s.FontSize(13), s.Shrink(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground.Alpha(.55) }))
			}
			current := i+1 == len(segments)
			b := kit.Ghost(c, seg, false).Key(i).Disabled(disabled).Tooltip(seg).Style(
				s.Height(24), s.MinWidth(0), s.Shrink(1), s.Padding(0, 6), s.Gap(4), s.TextColor(func() s.Color {
					if current {
						return theme.Of(c).Foreground
					}
					return theme.Of(c).MutedForeground
				}))
			b.Children(func() {
				if i == 0 && seg == "/" {
					ui.Icon(icons.HardDrive).Style(s.FontSize(13), s.Shrink(0))
				}
				ui.Text(seg).Style(s.FontSize(kit.RowFont), s.MinWidth(0), s.SingleLine(true))
			})
			if onSelect != nil {
				b.OnClick(func() { onSelect(i) })
			}
		}
	})
}
