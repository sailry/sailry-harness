package shell

import (
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/panel"
)

// CloseDocument identifies the draft that a discard confirmation would lose.
// Each window owns its project editors, even when they show the same file.
type CloseDocument struct {
	Project *panel.Project
	Name    string
	Digest  [32]byte
}

// CloseRequest asks to close a window or quit the application. With unsaved
// documents the prompt offers Save all, Discard and Cancel. Otherwise it
// confirms the quit and warns about any local work that will stop.
type CloseRequest struct {
	// Documents are read again before discarding drafts and after saving.
	Documents      func() []CloseDocument
	StopsLocalWork bool
	// Save starts saving every unsaved document; Saving reports whether a
	// save is still under way. A failed save tells its own toast.
	Save    func()
	Saving  func() bool
	Proceed func()
}

type closing struct {
	CloseRequest
	shown  map[CloseDocument]bool
	names  []string
	open   bool
	saving bool
}

// closePoll is how often the prompt looks at saves under way, which another
// window's frames may finish.
const closePoll = 100 * time.Millisecond

// ConfirmClose opens the close prompt. A prompt already showing stays as it
// is, so repeated close requests ask once.
func (a *App) ConfirmClose(r CloseRequest) {
	if a.closing != nil && a.closing.open {
		return
	}
	a.closing = newClosePrompt(r, r.Documents())
	a.closeChanged()
}

func newClosePrompt(r CloseRequest, documents []CloseDocument) *closing {
	st := &closing{CloseRequest: r, shown: make(map[CloseDocument]bool, len(documents)), open: true}
	for _, document := range documents {
		st.shown[document] = true
		st.names = append(st.names, document.Name)
	}
	return st
}

// Closing reports whether the close prompt shows.
func (a *App) Closing() bool { return a.closing != nil && a.closing.open }
