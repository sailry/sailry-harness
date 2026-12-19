package shell

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
)

type splitOption struct {
	item   kit.CommandItem
	pane   *WorkspacePane
	create func() (string, bool)
}

func (a *App) splitOptions(c *ui.Context, from panes.Target) ([]panes.Kind, map[panes.Kind]splitOption) {
	kinds := []panes.Kind{panes.Session}
	options := map[panes.Kind]splitOption{
		panes.Session: {item: kit.CommandItem{ID: string(panes.Session), Label: i18n.T(c, "workspace_new_session"), Icon: icons.Chat}},
	}
	for kind, pane := range a.workspacePanes {
		if pane.Beside == nil {
			continue
		}
		if label, create := pane.Beside(a, c, from.ID); label != "" && create != nil {
			kinds = append(kinds, kind)
			options[kind] = splitOption{item: kit.CommandItem{ID: string(kind), Label: label, Icon: pane.Icon}, pane: pane, create: create}
		}
	}
	slices.Sort(kinds[1:])
	return kinds, options
}
