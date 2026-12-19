//go:build mygo1

package kit

import "github.com/egoist/mygo/ui"

// Layer distinguishes panels belonging to the same anchor.
type Layer uint8

const (
	TipLayer Layer = iota
	PopoverLayer
	CardLayer
)

type layerKey struct {
	anchor uint64
	layer  Layer
}

// Anchored gives an attached panel an identity independent of other overlays.
func Anchored(panel, anchor ui.Element, l Layer) ui.Element {
	return panel.Key(layerKey{anchor.ID(), l})
}

// Overlay owners can be disjoint branches in one window. Retain each count
// only while the corresponding native layers are mounted.
type layers struct {
	popups, inside, modals int
}

var windowLayers = make(map[*ui.Context]*layers)

func layersOf(c *ui.Context) *layers {
	l := windowLayers[c]
	if l == nil {
		l = &layers{}
		windowLayers[c] = l
	}
	return l
}

func (l *layers) release(c *ui.Context) {
	if l.popups == 0 && l.modals == 0 {
		delete(windowLayers, c)
	}
}

func layer(c *ui.Context, content func()) {
	l := layersOf(c)
	l.popups++
	ui.OnCleanup(func() {
		l.popups--
		l.release(c)
	})
	l.inside++
	defer func() { l.inside-- }()
	content()
}

// TipsHidden suppresses background tips while allowing tips inside a popup.
func TipsHidden(c *ui.Context) bool {
	l := windowLayers[c]
	return l != nil && l.popups > 0 && l.inside == 0
}

// NoteModal registers a mounted modal, including ones built outside Kit.
func NoteModal(c *ui.Context) {
	l := layersOf(c)
	l.modals++
	ui.OnCleanup(func() {
		l.modals--
		l.release(c)
	})
}

// TakeModal guards native commands for the lifetime of a mounted modal.
// A retained dialog does not rebuild between successive commands.
func TakeModal(c *ui.Context) bool {
	l := windowLayers[c]
	return l != nil && l.modals > 0
}

// AlertDialog uses the first button for cancel and the last for default.
func AlertDialog(c *ui.Context, open *ui.Signal[bool], title, message string, answer func(int), buttons ...string) {
	Confirm(c, open, func() Confirmation {
		return Confirmation{Title: title, Message: message, Buttons: buttons, Default: len(buttons) - 1, Cancel: 0}
	}, answer)
}
