package shell

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func (a *App) searchOverlay(c *ui.Context) {
	ui.Show(func() bool { a.Observe(); return a.search.open }, func() {
		open := ui.NewSignal(true)
		folder := ui.NewSignal(a.search.folder)
		query := ui.NewSignal(a.search.query)
		selected := ui.NewSignal(a.search.sel)
		ui.Watch(query.Get, func(v, _ string) { a.search.query = v })
		ui.Watch(selected.Get, func(v, _ int) { a.search.sel = v })
		ui.Watch(open.Get, func(v, _ bool) {
			if !v && a.search.open {
				a.search.open = false
				a.Notify()
			}
		})
		changeFolder := func(id string) {
			a.search.folder = id
			folder.Set(id)
			query.Set("")
			selected.Set(0)
		}
		type results struct {
			rows  []Choice
			items []kit.CommandItem
		}
		matches := ui.NewMemoFunc(func() results {
			a.Observe()
			var out results
			for _, g := range Filter(a.catalog(c, folder.Get()), query.Get()) {
				for _, ch := range g.Choices {
					out.rows = append(out.rows, ch)
					out.items = append(out.items, kit.CommandItem{ID: ch.ID, Label: ch.Label, Icon: ch.Icon, Group: g.Heading, Folder: ch.Folder != "", Checked: ch.Selected})
				}
			}
			return out
		}, nil)
		// Keep pressed rows mounted across notifications with identical results.
		// Only compare their presentation: choose still reads the latest actions.
		items := ui.NewMemoFunc(func() []kit.CommandItem { return matches.Get().items }, slices.Equal[[]kit.CommandItem])
		kit.Command(c, "search", open, query, selected, items.Get, kit.CommandProps{
			Placeholder: i18n.T(c, "search"), Empty: i18n.T(c, "connection_search_empty"),
			Back: func() bool {
				if folder.Peek() == "" {
					return false
				}
				changeFolder("")
				return true
			},
		}, func(i int) {
			if ch := matches.Peek().rows[i]; ch.Folder != "" {
				changeFolder(ch.Folder)
			} else {
				open.Set(false)
				ch.run()
			}
		})
	})
}
