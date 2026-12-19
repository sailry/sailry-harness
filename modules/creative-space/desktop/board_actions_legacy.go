//go:build !mygo1

package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
)

func (t *canvasTab) groupAction(c *ui.Context) {
	// Reserve a stable slot so selecting or undoing cards never shifts the
	// import, text or undo targets under a pointer between successive clicks.
	if t.canGroup() {
		kit.IconButton(c.Key("group"), icons.Cards, i18n.T(c, "creative_group"), 28, false).Disabled(t.importing).OnClick(func() { t.group(c) })
	} else if n := t.node(t.selected); n != nil && n.Kind == "frame" {
		kit.IconButton(c.Key("ungroup"), icons.Cards, i18n.T(c, "creative_ungroup"), 28, false).Disabled(t.importing).OnClick(t.ungroup)
	} else {
		kit.IconButton(c.Key("group"), icons.Cards, i18n.T(c, "creative_group"), 28, false).Disabled(true)
	}
}
