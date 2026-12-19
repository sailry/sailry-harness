package controls

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/style"
)

// SecretInputProps configures a masked single-line password input with an
// inline visibility toggle.
type SecretInputProps = kit.SecretInputProps

// Field renders a labeled form field with optional hint text.
func Field(c *ui.Context, key any, label, hint string, control func()) {
	kit.Field(c, key, label, hint, control)
}

// Danger renders Kit's destructive action button.
func Danger(c *ui.Context, label string) ui.Element {
	return kit.Danger(c, label)
}

// LoaderIn renders Kit's square chasing-cell loading indicator in a specific color.
func LoaderIn(c *ui.Context, size float32, color style.Color) ui.Element {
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
func TableCell(c *ui.Context, rowHeight float32, last bool, background ...func(ui.Rect) style.Color) ui.Element {
	return kit.TableCell(c, rowHeight, last, background...)
}
