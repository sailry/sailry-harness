package controls

import (
	"log/slog"

	"github.com/ELY-Open-Source/CrychicUI/code"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/kit/crychic"
)

type (
	CodeOptions    = kit.CodeOptions
	DiffOptions    = kit.DiffOptions
	CommandItem    = kit.CommandItem
	CommandProps   = kit.CommandProps
	Menu           = kit.Menu
	MenuOptions    = kit.MenuOptions
	SegmentedProps = kit.SegmentedProps
	SplitProps     = kit.SplitProps
)

const (
	SizeSmall = kit.SizeSmall
)

func Code(c *ui.Context, box ui.Element, text string, opts CodeOptions) { kit.Code(c, box, text, opts) }
func Diff(c *ui.Context, box ui.Element, old, next string, opts DiffOptions) {
	kit.Diff(c, box, old, next, opts)
}
func CommitGraph(c *ui.Context, label string, commits []code.GraphCommit) (ui.Element, bool) {
	return crychic.CommitGraph(c, label, commits)
}
func CommitGraphPad(c *ui.Context) float32              { return crychic.CommitGraphPad(c) }
func CommitGraphLanes(c *ui.Context, lanes int) float32 { return crychic.CommitGraphLanes(c, lanes) }
func CommitGraphRows(c *ui.Context) (float32, float32)  { return crychic.CommitGraphRows(c) }
func Command(c *ui.Context, key any, open *bool, query *string, index *int, items []CommandItem, props CommandProps, pick func(int)) {
	kit.Command(c, key, open, query, index, items, props, pick)
}
func AlertDialog(c *ui.Context, open *bool, title, message string, buttons ...string) int {
	return kit.AlertDialog(c, open, title, message, buttons...)
}

// Confirmation is a native confirmation: its buttons, the default and the
// cancelling one, and those that destroy something.
type Confirmation = kit.Confirmation

// Confirm asks through the system's dialog, as AlertDialog does, with the
// default, cancel and destructive buttons chosen. It returns the button
// pressed, -1 while the dialog waits.
func Confirm(c *ui.Context, open *bool, request Confirmation) int {
	return kit.Confirm(c, open, request)
}

func BusyAction(c *ui.Context, label string) ui.Element { return kit.BusyAction(c, label) }
func IconLook(c *ui.Context, b ui.Element, icon *ui.SVG, label, hint string, size float32, selected bool) {
	kit.IconLook(c, b, icon, label, hint, size, selected)
}
func Loader(c *ui.Context, size float32) ui.Element { return kit.Loader(c, size) }

// MenuOpen reports whether the MenuButton named id shows its menu.
func MenuOpen(c *ui.Context, id string) bool { return kit.MenuOpen(c, id) }

// OpenMenu opens or closes the MenuButton named id.
func OpenMenu(c *ui.Context, id string, open bool) { kit.OpenMenu(c, id, open) }

// MenuMark is the side of the left slot a Menu item's Mark draws in.
const MenuMark = kit.MenuMark

func MenuButton(c *ui.Context, id string, look func(ui.Element), build func(*Menu), options ...MenuOptions) ui.Element {
	return kit.MenuButton(c, id, look, build, options...)
}
func Primary(c *ui.Context, label string, disabled bool) ui.Element {
	return kit.Primary(c, label, disabled)
}
func Secondary(c *ui.Context, label string) ui.Element { return kit.Secondary(c, label) }

// SecondaryIcon is Secondary with a leading icon before its label.
func SecondaryIcon(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return kit.SecondaryIcon(c, icon, label)
}
func Segmented(c *ui.Context, key any, selected *int, options []string, props SegmentedProps) ui.Element {
	return kit.Segmented(c, key, selected, options, props)
}
func SplitButton(c *ui.Context, id, label, more string, props SplitProps, build func(*Menu)) ui.Element {
	return kit.SplitButton(c, id, label, more, props, build)
}
func Tooltip(c *ui.Context, anchor ui.Element, text string) { kit.Tooltip(c, anchor, text) }
func Demo(c *ui.Context) bool                               { return kit.Demo(c) }
func PreviewNotice(c *ui.Context)                           { kit.PreviewNotice(c) }

const (
	Failed    = kit.Failed
	Conflict  = kit.Conflict
	Uncertain = kit.Uncertain
)

func RecordFailure(operation string, outcome Outcome, err error, attrs ...slog.Attr) {
	kit.RecordFailure("desktop", operation, outcome, err, attrs...)
}

const (
	Positive = kit.Positive
	Negative = kit.Negative
)
