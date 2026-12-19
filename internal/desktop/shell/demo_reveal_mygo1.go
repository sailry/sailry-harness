//go:build mygo1

package shell

import (
	"github.com/egoist/mygo/style"
)

// DemoReveal scrolls the demo's transcript of that conversation to the turn
// at index; nothing without the demo. Like DemoConversation it also answers
// while the window's own stage is back on the fields, where a package
// mounted over a demo conversation asks for it.
func (a *App) DemoReveal(id string, index int) {
	if a.demo == nil || a.demo.messages == nil {
		return
	}
	a.demo.messages.List(id).ScrollTo(index, style.Center)
}
