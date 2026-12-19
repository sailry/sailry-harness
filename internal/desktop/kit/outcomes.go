package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

// Outcome is what a toast tells of an operation.
type Outcome int

const (
	Done      Outcome = iota // it succeeded
	Failed                   // it failed: the draft stays
	Conflict                 // someone changed it first
	Uncertain                // its result is unknown, as after a timeout
)

// Toast tells an operation's outcome for the window's toast duration, as
// the reference's notifications do. Pages show outcomes only as toasts.
func Toast(c *ui.Context, outcome Outcome, message string) {
	t := ui.Toast{Title: message, Timeout: ToastDuration(c)}
	switch outcome {
	case Done:
		t.Type = "success"
	case Failed:
		t.Type = "error"
	case Conflict, Uncertain:
		t.Type = "warning"
	}
	c.AddToast(t)
}

// Message preserves the context toast's message identity and default look while
// applying this window's selected duration.
func Message(c *ui.Context, message string) {
	c.AddToast(ui.Toast{ID: message, Title: message, Timeout: ToastDuration(c)})
}

// Copied confirms a copy to the clipboard as a success. Copies in a row
// share the toast instead of stacking.
func Copied(c *ui.Context) {
	c.AddToast(ui.Toast{ID: "content_copied", Type: "success", Title: i18n.T(c, "content_copied"), Timeout: ToastDuration(c)})
}

// Error is an error toast with an optional title over the problem's detail.
// Views keep their content and drafts; the toast is the only place a failure
// shows.
func Error(c *ui.Context, title, detail string) {
	c.AddToast(ui.Toast{Type: "error", Title: title, Description: detail, Timeout: ToastDuration(c)})
}

// Notify is a neutral toast with an optional title over its detail.
func Notify(c *ui.Context, title, detail string) {
	if title == "" {
		title, detail = detail, ""
	}
	c.AddToast(ui.Toast{Type: "info", Title: title, Description: detail, Timeout: ToastDuration(c)})
}
