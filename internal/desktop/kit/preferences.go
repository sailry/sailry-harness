package kit

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Preferences are presentation choices shared by controls in one window.
type Preferences struct {
	ToastSeconds    uint64
	MessageTextSize uint8
}

func (p Preferences) withDefaults() Preferences {
	if p.ToastSeconds == 0 {
		p.ToastSeconds = 5
	}
	if p.MessageTextSize == 0 {
		p.MessageTextSize = RowFont
	}
	return p
}

// SetPreferences keeps preferences on the window root, including its overlays.
// It must run before rendering controls or draining asynchronous UI outcomes.
func SetPreferences(c *ui.Context, p Preferences) {
	setWindowPreferences(c, p.withDefaults())
}

// ToastDuration is the selected timeout for an ordinary expiring toast.
func ToastDuration(c *ui.Context) time.Duration {
	if current := windowPreferences[c]; current != nil {
		return time.Duration(current.toast.Get()) * time.Second
	}
	return time.Duration(Preferences{}.withDefaults().ToastSeconds) * time.Second
}

// MessageTextSize is the size of a conversation's text in DIPs: the user
// and assistant bodies, and the transcript's rows, which derive theirs
// from it.
func MessageTextSize(c *ui.Context) float32 {
	if current := windowPreferences[c]; current != nil {
		return float32(current.size.Get())
	}
	return float32(Preferences{}.withDefaults().MessageTextSize)
}
