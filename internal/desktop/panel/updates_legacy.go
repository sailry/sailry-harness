//go:build !mygo1

package panel

import "github.com/egoist/mygo/ui"

// The frame-based build reads the current model on every pass.
type panelUpdates struct{}

func (*panelUpdates) notify() {}

type focusTarget = ui.Handle

func focusedWithin(c *ui.Context, el focusTarget) bool { return el.FocusWithin(c) }
func focusElement(c *ui.Context, el focusTarget)       { el.Focus(c) }
func revealLine(state *ui.ScrollState, y float32)      { state.Y = y }

func clipboardText(c *ui.Context) string { return c.ReadClipboard() }

func newFileScroll() ui.ScrollState { return ui.ScrollState{} }
