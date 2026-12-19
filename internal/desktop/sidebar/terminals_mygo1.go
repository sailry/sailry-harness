//go:build mygo1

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

func (s *State) terminal(c *ui.Context, t Terminal, title string) {
	b := ui.ButtonBase().Key("terminal/" + t.ID).Label(title)
	text := kit.SidebarRowLook(c, b, s.Terminal == t.ID, false, false, treeIndent)
	b.Style(st.Height(rowHeight), st.TextColor(text)).ContextMenu(func(m *ui.Menu) { s.terminalMenu(c, m, t, title) }).OnClick(func() { s.openTerminal(t.ID); s.changed() })
	content := func() {
		kit.Level(c, ui.Text(title).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Ellipsis("…"), st.Grow(1), st.Shrink(1), st.MinWidth(0)), kit.RowFont, title)
		ui.Icon(icons.Terminal).Style(st.FontSize(12), st.Shrink(0), st.TextColor(theme.Of(c).MutedForeground.Alpha(.6))).PassThrough(true)
		if t.Status != preview.Idle {
			SessionIndicator(c, t.Status, t.Updated, c.Now())
		}
	}
	if kind := s.Actions.TerminalPane; kind != "" && s.Actions.OpenTerminal != nil {
		b.Drag(panes.Drag{Target: panes.Target{Kind: kind, ID: t.ID}, Open: s.Actions.OpenTerminal})
		kit.DragChip(c, b, title, content)
	} else {
		b.Children(content)
	}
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
