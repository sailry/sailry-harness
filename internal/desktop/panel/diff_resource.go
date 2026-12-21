package panel

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// GitRepository renders the shared read-only change navigator for resource probes.
func (pr *Project) GitRepository(c *ui.Context, _ bool, _ bool, open, reveal func(string)) {
	ui.Show(func() bool { pr.updates.read(); return len(pr.Data.Changes) == 0 }, func() { empty(c, icons.Network, "git_no_changes") }, func() {
		paths := func() []string {
			pr.updates.read()
			paths := make([]string, len(pr.Data.Changes))
			for i, ch := range pr.Data.Changes {
				paths[i] = ch.Path
			}
			return paths
		}
		selected := ui.NewSignal(pr.Git.Change())
		ui.Watch(func() string { pr.updates.read(); return pr.Git.Change() }, func(path, _ string) { selected.Set(path) })
		tree := ui.TreeBase(paths, func(path string) string { return path }, func(string) []string { return nil }, func(path string, row ui.TreeRow) {
			palette := theme.Of(c)
			row.Element().Label(baseName(path)).Style(style.Height(rowHeight), style.PaddingX(8), style.Cursor(style.CursorPointer), style.Hover(style.Background(palette.Hover)), style.Background(func() style.Color {
				if selected.Get() == path {
					return palette.Hover
				}
				return palette.Hover.Alpha(0)
			}))
			ui.Text(baseName(path)).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
		})
		tree.Select(selected)
		tree.Style(style.Grow(1), style.MinHeight(0), style.Overflow(style.Scroll), style.Padding(8))
		ui.Watch(selected.Get, func(path, prev string) {
			if path != "" && path != pr.Git.Change() && open != nil {
				open(path)
			}
		})
	})
}

func (pr *Project) GitKeys(*ui.Context, ui.Element) {}
func (pr *Project) GitDialogs(*ui.Context)          {}
