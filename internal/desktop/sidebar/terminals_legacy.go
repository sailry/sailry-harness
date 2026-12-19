//go:build !mygo1

package sidebar

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Terminals keep their identity icon. Active work uses the same trailing
// indicator as sessions, without interrupting the project guide.
func (s *State) terminal(c *ui.Context, t Terminal, title string) {
	p := theme.Of(c)
	b := ui.ButtonBase(c.Key("terminal/" + t.ID)).Label(title).Height(rowHeight).PaddingStart(treeIndent).PaddingEnd(8).Gap(8).Radius(p.Radius)
	hovered, selected := b.Hovered(), s.Terminal == t.ID
	b.Background(p.SidebarItem(selected, hovered))
	text := p.MutedForeground
	switch {
	case selected:
		b.AccessSelected(true)
		text = p.SidebarAccentForeground
	case hovered:
		text = p.SidebarForeground
	}
	if kind := s.Actions.TerminalPane; kind != "" && s.Actions.OpenTerminal != nil {
		b.Drag(panes.Drag{Target: panes.Target{Kind: kind, ID: t.ID}, Open: s.Actions.OpenTerminal})
		if kit.DragChip(c, b, title) {
			return
		}
	}
	b.ContextMenu(func(m *ui.Menu) { s.terminalMenu(c, m, t, title) }).OnClick(func() { s.openTerminal(t.ID) })
	b.TextColor(text).Children(func() {
		kit.Level(c, ui.Text(c, title).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0), kit.RowFont, title)
		ui.Icon(c, icons.Terminal).FontSize(12).Shrink(0).TextColor(p.MutedForeground.Alpha(0.6)).PassThrough()
		if t.Status != preview.Idle {
			SessionIndicator(c, t.Status, t.Updated, c.Now())
		}
	})
}

// terminalMenu opens the terminal or closes it, which ends its shell on the
// Node once confirmed, as closing its tab does.
func (s *State) terminalMenu(c *ui.Context, m *ui.Menu, t Terminal, title string) {
	if m.Item(i18n.T(c, "directory_open")).Disabled(s.Actions.OpenTerminal == nil).Chosen() {
		s.openTerminal(t.ID)
	}
	m.Separator()
	closeTerminal := s.Actions.CloseTerminal
	if !m.Item(i18n.T(c, "workspace_close_terminal")).Disabled(closeTerminal == nil).Chosen() || s.confirm.open {
		return
	}
	id := t.ID
	s.confirm = confirm{
		open: true, title: i18n.T(c, "workspace_close_terminal"), message: title, action: i18n.T(c, "close"),
		run: func() { closeTerminal(id) },
	}
}
