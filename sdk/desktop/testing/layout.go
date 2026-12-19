//go:build !mygo1

package testing

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
)

func BindWorkspaceLayout(c *ui.Context, split *bool, share *float32) {
	kit.BindDiffSplit(c, split)
	if share != nil {
		panel.BindListShare(c, share)
	}
}
