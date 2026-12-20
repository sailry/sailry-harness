package testing

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
)

// BindWorkspaceLayout seeds the window's layout and records user changes in
// the fixture preferences. The bindings and watches belong to this UI scope.
func BindWorkspaceLayout(c *ui.Context, split *bool, share *float32) {
	if split != nil {
		kit.BindDiffSplit(c, preference(split))
	}
	if share != nil {
		*share = panel.ClampListShare(*share)
		panel.BindListShare(c, preference(share))
	}
}

func preference[T comparable](value *T) *ui.Signal[T] {
	signal := ui.NewSignal(*value)
	ui.Watch(signal.Get, func(next, _ T) { *value = next })
	return signal
}
