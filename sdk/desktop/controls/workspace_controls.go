package controls

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// SecretInputProps configures a masked single-line password input with an
// inline visibility toggle.
type SecretInputProps = kit.SecretInputProps

// SecretInput renders a single-line secret field with a show/hide eye toggle.
func SecretInput(c *ui.Context, value *string, shown *bool, options SecretInputProps) ui.Element {
	return kit.SecretInput(c, value, shown, options)
}

// Field renders a labeled form field with optional hint text.
func Field(c *ui.Context, key any, label, hint string, control func()) {
	kit.Field(c, key, label, hint, control)
}

// Danger renders Kit's destructive action button.
func Danger(c *ui.Context, label string) ui.Element {
	return kit.Danger(c, label)
}

// LoaderIn renders Kit's square chasing-cell loading indicator in a specific color.
func LoaderIn(c *ui.Context, size float32, color ui.Color) ui.Element {
	return kit.LoaderIn(c, size, color)
}

// Busy renders Kit's standard loading spinner.
func Busy(c *ui.Context) ui.Element { return kit.Busy(c) }

// BusySized renders Kit's loading spinner at a specific square size.
func BusySized(c *ui.Context, size float32) ui.Element { return kit.BusySized(c, size) }

// ToastDuration returns the standard display duration for toasts.
func ToastDuration(c *ui.Context) time.Duration { return kit.ToastDuration(c) }

// TableFrame frames a ui.Table with the Shell's border, radius, and subtle header tint.
func TableFrame(c *ui.Context, frame ui.Element) ui.Element { return kit.TableFrame(c, frame) }

// TableFlush styles a borderless ui.Table filling a panel with a subtle header tint.
func TableFlush(c *ui.Context, frame ui.Element) ui.Element { return kit.TableFlush(c, frame) }

// TableHeight returns the pixel height of a framed table showing rows rows.
func TableHeight(c *ui.Context, rows int, rowHeight float32) float32 {
	return kit.TableHeight(c, rows, rowHeight)
}

// TableCell builds a consistently padded, vertically centered table cell with a subtle divider.
func TableCell(c *ui.Context, rowHeight float32, last bool, background ...func(ui.Rect) ui.Color) ui.Element {
	return kit.TableCell(c, rowHeight, last, background...)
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
				label := ui.Text(c, seg).FontSize(13).TextColor(tone).MinWidth(0).SingleLine()
				if isCurrent {
					label.FontWeight(500)
				}
			})
			if onSelect != nil {
				b.OnClick(func() { onSelect(idx) })
			}
		}
	})
	return row
}
