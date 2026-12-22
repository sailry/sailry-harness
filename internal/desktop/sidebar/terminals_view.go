package sidebar

import (
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (s *State) terminal(c *ui.Context, current func() projectRow) {
	type layout struct {
		title    string
		selected bool
		drag     panes.Kind
	}
	ui.DynamicOn(func() layout {
		row := current()
		var drag panes.Kind
		if s.Actions != nil && s.Actions.OpenTerminal != nil {
			drag = s.Actions.TerminalPane
		}
		return layout{row.title, s.Terminal == row.terminal.ID, drag}
	}, func(v layout) {
		t := ui.Untrack(current).terminal
		title := v.title
		b := ui.ButtonBase().Key("terminal/" + t.ID).Label(title)
		kit.SidebarRowLook(c, b, v.selected, false, false, treeIndent)
		b.Style(st.Height(rowHeight)).ContextMenu(func(m *ui.Menu) { s.terminalMenu(c, m, *current().terminal, title) }).OnClick(func() { s.openTerminal(t.ID); s.changed() })
		content := func() {
			kit.Level(c, ui.Text(title).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Ellipsis("…"), st.Grow(1), st.Shrink(1), st.MinWidth(0)), kit.RowFont, title)
			ui.Icon(icons.Terminal).Style(st.FontSize(12), st.Shrink(0), st.TextColor(func() st.Color { return theme.Of(c).MutedForeground.Alpha(.6) })).PassThrough(true)
			ui.DynamicOn(func() preview.Status { return current().terminal.Status }, func(status preview.Status) {
				if status != preview.Idle {
					SessionIndicator(c, status, t.Updated, c.Now())
				}
			})
		}
		if kind := v.drag; kind != "" {
			b.Drag(panes.Drag{Target: panes.Target{Kind: kind, ID: t.ID}, Open: s.openTerminal})
			kit.DragChip(c, b, title, content)
		} else {
			b.Children(content)
		}
	})
}

func (s *State) terminalMenu(c *ui.Context, m *ui.Menu, t Terminal, title string) {
	m.Item(i18n.T(c, "directory_open")).Disabled(s.Actions.OpenTerminal == nil).OnClick(func() { s.openTerminal(t.ID); s.changed() })
	m.Separator()
	closeTerminal := s.Actions.CloseTerminal
	m.Item(i18n.T(c, "workspace_close_terminal")).Disabled(closeTerminal == nil).OnClick(func() {
		if s.confirm.open {
			return
		}
		s.confirm = confirm{open: true, title: i18n.T(c, "workspace_close_terminal"), message: title, action: i18n.T(c, "close"), run: func() { closeTerminal(t.ID) }}
		s.changed()
	})
}
