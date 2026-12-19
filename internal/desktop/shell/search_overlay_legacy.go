//go:build !mygo1

package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// searchOverlay is the search: a dialog 480 wide, the query over the rows of
// the folder, 36 DIPs each, under 28 DIP headings. Up and Down move, Enter
// opens a folder or runs the row. A folder has no back row: Backspace on an
// empty query goes back to the root, and Escape clears the query, then goes
// back to the root, then closes. The dialog has no close button.
func (a *App) searchOverlay(c *ui.Context) {
	s := &a.search
	if !s.open {
		return
	}
	groups := Filter(a.catalog(c, s.folder), s.query)
	var rows []Choice
	var items []kit.CommandItem
	for _, g := range groups {
		for _, ch := range g.Choices {
			rows = append(rows, ch)
			items = append(items, kit.CommandItem{ID: ch.ID, Label: ch.Label, Icon: ch.Icon, Group: g.Heading,
				Folder: ch.Folder != "", Checked: ch.Selected})
		}
	}
	kit.Command(c, "search", &s.open, &s.query, &s.sel, items, kit.CommandProps{
		Placeholder: i18n.T(c, "search"), Empty: i18n.T(c, "connection_search_empty"),
		// A folder has no back row: Backspace or Escape on an empty query goes back
		// to the root.
		Back: func() bool {
			if s.folder == "" {
				return false
			}
			s.folder = ""
			return true
		},
	}, func(i int) {
		if ch := rows[i]; ch.Folder != "" {
			s.folder, s.query, s.sel = ch.Folder, "", 0
		} else {
			s.open = false
			ch.run()
		}
	})
}
