package host

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// portForm is the new or edited forward dialog: the forward edited (nil
// for a new one), the ports as typed and whether the forward is being made.
type portForm struct {
	editing       *Port
	remote, local *ui.Signal[string]
	pending       *ui.Signal[bool]
}

func (s *State) editPort(previous *Port) {
	s.init()
	remote, local := "", ""
	if previous != nil {
		remote, local = strconv.Itoa(previous.Remote), strconv.Itoa(previous.Local)
	}
	s.ports = &portForm{editing: previous, remote: ui.NewSignal(remote), local: ui.NewSignal(local), pending: ui.NewSignal(false)}
	s.portOpen.Set(true)
}

// portsHeader is the host header's forwards: the first three, each opening
// its address, then Port forwarding, the forwards' menu.
func portsHeader(c *ui.Context, s *State, h *Host, actions Actions) {
	ports := ui.NewMemoFunc(func() []Port {
		s.changes.Get()
		return slices.Clone(h.Ports[:min(3, len(h.Ports))])
	}, slices.Equal)
	ui.Dynamic(func() {
		for i, x := range ports.Get() {
			name := strconv.Itoa(x.Remote)
			b := kit.Ghost(c, name, false).Key(i).Disabled(!x.Listening).Style(style.Height(28), style.PaddingX(8), style.Gap(6), style.Disabled(style.Opacity(.5))).Children(func() {
				ui.Icon(icons.Globe).Style(style.FontSize(14))
				ui.Text(name).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
			})
			kit.Tooltip(c, b, x.Route())
			b.OnClick(func() { openPort(c, x, actions) })
		}
	})
	label := i18n.T(c, "port_title")
	kit.MenuButton(c, "host-ports-"+h.ID, func(b ui.Element) {
		p := theme.Of(c)
		kit.GhostLook(c, b.Label(label), false).Style(style.Height(28), style.PaddingX(8), style.Gap(6)).Children(func() {
			ui.Icon(icons.Network).Style(style.FontSize(14))
			ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
			ui.Icon(icons.ChevronDown).Style(style.FontSize(12), style.TextColor(p.MutedForeground))
		})
	}, func(m *kit.Menu) { s.PortMenu(c, m, h, actions) }, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
}

// PortMenu lists the forwards, each a submenu that edits or deletes it,
// then New forward. The header's button and the page's More menu both show
// it.
func (s *State) PortMenu(c *ui.Context, m *kit.Menu, h *Host, actions Actions) {
	for _, x := range h.Ports {
		item := m.Submenu(x.Route(), func(sub *kit.Menu) {
			if sub.Item(i18n.T(c, "settings_edit")).Icon(icons.Pencil).Chosen() {
				edited := x
				s.editPort(&edited)
			}
			if sub.Item(i18n.T(c, "settings_delete")).Icon(icons.Trash).Danger().Chosen() {
				deletePort(h, x, actions)
				s.Refresh()
			}
		}).Icon(icons.Network)
		if !x.Listening {
			item.Trailing(i18n.T(c, "port_closed"))
		}
	}
	if len(h.Ports) > 0 {
		m.Separator()
	}
	if m.Item(i18n.T(c, "port_add")).Icon(icons.Plus).Chosen() {
		s.editPort(nil)
	}
}

// portDialogs is the new or edited forward dialog. An edit checks the ports
// against the other forwards. The forwarding owner replaces the route only
// after preparation succeeds; a failed save keeps the old mapping and draft.
func portDialogs(c *ui.Context, s *State, h *Host, actions Actions) {
	size := c.Size()
	kit.Dialog(c, s.portOpen, func(panel ui.Element) {
		pk := s.ports
		title, action := "port_add", "port_create"
		edited := pk.editing
		if edited != nil {
			title, action = "port_edit", "settings_save"
		}
		panel.Key("port-add").Label(func() string { return i18n.T(c, title) }).Style(style.Width(func() float32 { return max(0, min(420, size.Get().Width-48)) }), style.Gap(16))
		ui.Dynamic(func() {
			kit.DialogHeader(c, i18n.T(c, title))
			for _, f := range []struct {
				key, label string
				value      *ui.Signal[string]
			}{{"remote", "port_remote", pk.remote}, {"local", "port_local", pk.local}} {
				label := i18n.T(c, f.label)
				kit.Field(c, f.key, label, "", func() {
					ui.TextInput(f.value).Element.Key("input").Label(label).Style(style.Width(style.Fill))
				})
			}
			kit.DialogFooter(c, func() {
				kit.Secondary(c, i18n.T(c, "settings_cancel")).OnClick(func() { s.portOpen.Set(false) })
				ui.Dynamic(func() {
					kit.PrimaryBusy(c, i18n.T(c, action), false, pk.pending.Get()).OnClick(func() { s.savePort(c, h, pk, actions) })
				})
			})
		})
	})
}

func (s *State) savePort(c *ui.Context, h *Host, pk *portForm, actions Actions) {
	if s.ports != pk || pk.pending.Peek() {
		return
	}
	remote, local := pk.remote.Peek(), pk.local.Peek()
	edited, others := pk.editing, h.Ports
	if edited != nil {
		others = slices.DeleteFunc(slices.Clone(h.Ports), func(p Port) bool { return p.Remote == edited.Remote })
	}
	x, problem := AddPort(others, remote, local)
	if problem != "" {
		kit.Toast(c, kit.Failed, i18n.T(c, problem))
		return
	}
	if edited != nil && x.Remote == edited.Remote && x.Local == edited.Local {
		s.portOpen.Set(false)
		return
	}
	complete := func(success bool) {
		pk.pending.Set(false)
		if success {
			if s.ports == pk {
				s.portOpen.Set(false)
			}
			s.Refresh()
		}
	}
	if edited != nil && actions.ReplacePort != nil {
		pk.pending.Set(true)
		actions.ReplacePort(*edited, remote, local, complete)
		return
	}
	if edited != nil && (actions.CreatePort != nil || actions.ClosePort != nil) {
		kit.Toast(c, kit.Failed, i18n.T(c, "port_failed"))
		return
	}
	if actions.CreatePort != nil {
		pk.pending.Set(true)
		actions.CreatePort(remote, local, complete)
		return
	}
	if edited != nil {
		deletePort(h, *edited, actions)
	}
	h.Ports = append(h.Ports, x)
	slices.SortFunc(h.Ports, func(a, b Port) int { return a.Remote - b.Remote })
	complete(true)
	kit.PreviewNotice(c)
}
