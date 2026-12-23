package desktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func Page() settings.NativePage {
	return settings.NativePage{
		Section: settings.Connectors, MaxWidth: 1072,
		Group: "settings_group_ai",
		Icon:  icons.Plug,
		Order: 150,
		HeadingActions: func(c *ui.Context, s *settings.State) {
			count := ui.NewMemo(func() int { settings.Title(c, s); return len(s.Services) })
			ui.Dynamic(func() {
				settings.HeadingCount(c, i18n.T(c, "connector_services"), count.Get())
			})
		},
		Render: render,
		OpenEditor: func(model *settings.Model, kind, id string) bool {
			if id == "" || !model.Live {
				return false
			}
			p := pageFor(model)
			switch kind {
			case "account":
				p.connector = connectorEditor{open: true, query: id, direct: true, fields: map[string]string{}}
			case "mcp":
				if !strings.HasPrefix(id, "mcp-") || id == "mcp-" {
					return false
				}
				p.mcp = mcpEditor{open: true, loading: true, original: "mcp:" + id, name: strings.TrimPrefix(id, "mcp-")}
			default:
				return false
			}
			p.update()
			return true
		},
		EditorOpen: func(model *settings.Model) bool {
			p := pageFor(model)
			p.observe()
			return p.editorOpen()
		},
		Dialogs: func(c *ui.Context, model *settings.Model) bool {
			p := pageFor(model)
			if p.mcp.open {
				mcpDialog(c, p)
				return true
			}
			ready := settings.ObserveValue(model, func() string {
				e := &p.connector
				if e.open && e.kind == nil && e.direct {
					id := e.query + "/" + e.query
					if k := p.connType(id); k != nil && k.Enabled {
						return id
					}
				}
				return ""
			})
			ui.Dynamic(func() {
				if id := ready(); id != "" && p.connector.open && p.connector.kind == nil {
					p.addCredentials(&preview.Service{Type: id})
				}
				connectorDialog(c, p)
			})
			connectorAuthorizationDialog(c, p)
			return p.editorOpen()
		},
	}
}

func (p *page) editorOpen() bool {
	a := p.ConnectorActions
	return p.mcp.open || p.connector.open || a != nil && (a.Authorization.Open || a.Consent != nil && a.Consent.Open)
}

type page struct {
	*settings.Model
	method   int
	revision *ui.Signal[struct{}]
	dialogs
}

type dialogs struct {
	connector    connectorEditor
	mcp          mcpEditor
	connDetails  string
	connRemoving string
}

func pageFor(m *settings.Model) *page {
	if p, ok := m.ConnectorPageState.(*page); ok {
		return p
	}
	p := &page{Model: m}
	m.ConnectorPageState = p
	return p
}

func (m *page) CloseDialogs() { m.dialogs = dialogs{}; m.update() }

func (m *page) update() {
	if m.revision != nil {
		m.revision.Notify()
	}
	m.Refresh()
}
func (m *page) observe() {
	if m.revision == nil {
		m.revision = ui.NewSignal(struct{}{})
	}
	m.revision.Get()
}

func render(c *ui.Context, s *settings.State) {
	m := pageFor(s.Model)
	ui.Dynamic(func() { m.cards(c, func() { settings.Title(c, s) }) })
	mcpDialog(c, m)
	connectorDialog(c, m)
	// The package form owns its field bindings and editor lifetime. Keep
	// it outside the connector dialogs, even when none of them are open.
	settings.PackageConfigurationDialog(c, m.Model)
	m.watchDetails(c)
	connectorAuthorizationDialog(c, m)
	type removal struct{ id, name string }
	removing := settings.ObserveValue(m.Model, func() removal {
		if s := m.service(m.connRemoving); s != nil {
			return removal{s.ID, s.Name}
		}
		return removal{}
	})
	ui.Dynamic(func() {
		if target := removing(); target.id != "" {
			m.confirmRemoval(c, target.id, target.name)
		}
	})
}

// The Connectors page and the MCP editor (settings/mcp*): a toolbar of
// method filter, Add MCP and Add; each service a card with its status,
// its switch and menu; the add dialog (choose a connector, then its method
// and fields), the details dialog, and the MCP server editor.

// connectorMethods are the filter's choices, "" for all. No authentication
// is a service without an account: its servers connect as they are.
var connectorMethods = []string{"", "connector_no_auth", "connector_oauth", "connector_application", "connector_token", "connector_cli"}

func (m *page) cards(c *ui.Context, observe func()) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	body := ui.Column().Key("connectors").Style(style.Width(style.Fill), style.Gap(18))

	body.Children(func() {
		settings.CatalogToolbar(c, func() {
			labels := []string{t("connector_all_methods")}
			for _, k := range connectorMethods[1:] {
				labels = append(labels, t(k))
			}
			settings.Pick(c, "method", t("connector_filter"), &m.method, labels, false).Style(style.Width(164)).OnChange(m.update)
		}, func() {
			kit.Action(c, icons.Network, t("mcp_add"), false).Key("add-mcp").OnClick(func() { m.mcp = mcpEditor{open: true}; m.update() })
			kit.Action(c, icons.Plus, t("settings_add"), false).Key("add").OnClick(func() { m.connector = connectorEditor{open: true, fields: map[string]string{}}; m.update() })
		})
		type services struct {
			keys []string
			rows map[string]*preview.Service
		}
		items := ui.NewMemoFunc(func() services {
			observe()
			list := services{rows: make(map[string]*preview.Service, len(m.Services))}
			for i := range m.Services {
				s := &m.Services[i]
				switch f := connectorMethods[m.method]; {
				case f == "":
				case f == "connector_no_auth":
					if s.Account {
						continue
					}
				case s.Method != f:
					continue
				}
				list.keys = append(list.keys, s.ID)
				list.rows[s.ID] = s
			}
			return list
		}, nil)
		order := ui.NewMemoFunc(func() []string { return items.Get().keys }, slices.Equal[[]string])
		empty := ui.NewMemo(func() bool { return len(order.Get()) == 0 })
		ui.Dynamic(func() {
			if empty.Get() {
				kit.Result(c, kit.ResultProps{Icon: icons.Network, Title: t("connector_empty"), Card: true})
				return
			}
			kit.ResponsiveCatalogGrid(c, body, func() {
				ui.For(order.Get, func(id string) string { return id }, func(id string) {
					serviceCard(c, m, id, func() *preview.Service { return items.Get().rows[id] })
				})
			})
		})
	})
}

func (m *page) confirmRemoval(c *ui.Context, id, name string) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	open := true
	settings.Confirm(c, "remove", &open, t("connector_remove"), t("connector_remove_effect", "name", name), t("connector_remove"), func(ok bool) {
		m.connRemoving = ""
		defer m.update()
		if !ok {
			return
		}
		if m.Live && m.ConnectorActions != nil && m.ConnectorActions.Remove != nil {
			m.ConnectorActions.Remove(id)
		} else {
			m.Services = slices.DeleteFunc(m.Services, func(x preview.Service) bool { return x.ID == id })
			kit.Toast(c, kit.Done, t("connector_removed"))
		}
	})
}

func (m *page) service(id string) *preview.Service {
	if id == "" {
		return nil
	}
	for i := range m.Services {
		if m.Services[i].ID == id {
			return &m.Services[i]
		}
	}
	return nil
}

// serviceTile is a service's icon: the one its connector or package
// declares, the plug for none.
func serviceTile(c *ui.Context, name, icon string) {
	settings.IconTile(c, name, icon, "", icons.Plug, kit.TileSize)
}

// statusView is a problem as muted text, a spinner while connecting, a dot
// with the tools or the failure; busy puts a spinner before a status that
// has none while a command of the service runs. Its tooltip is the known
// reason and when the server last reported, updated.
func statusView(c *ui.Context, st settings.ConnStatus, updated string, busy bool) {
	p := theme.Of(c)
	row := ui.Row().Key("status").Style(style.Shrink(0), style.Gap(8)).Busy(busy || st.Connecting)
	tip := st.Reason
	if updated != "" {
		if tip != "" {
			tip += "\n"
		}
		tip += i18n.T(c, "connector_mcp_updated", "time", updated)
	}
	kit.Tooltip(c, row, tip)
	row.Children(func() {
		muted := func(s string) {
			ui.Text(s).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.SingleLine(true))
		}
		if busy && !st.Connecting {
			kit.Busy(c)
		}
		switch {
		case st.Problem != "":
			muted(i18n.T(c, st.Problem))
		case st.Connecting:
			kit.Busy(c)
			muted(i18n.T(c, "connector_mcp_connecting"))
		case st.Failed:
			kit.StatusDot(c, kit.Negative, i18n.T(c, "connector_mcp_failed")).Style(style.Size(6, 6))
			muted(i18n.T(c, "connector_mcp_failed"))
		case st.Tools >= 0:
			kit.StatusDot(c, kit.Positive, i18n.T(c, "connector_connected")).Style(style.Size(6, 6))
			muted(i18n.T(c, "connector_mcp_tools", "n", st.Tools))
		}
	})
}

func serviceCard(c *ui.Context, m *page, id string, current func() *preview.Service) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	busy := ui.NewMemo(func() bool {
		return current() != nil && m.Live && m.ConnectorActions != nil && m.ConnectorActions.Busy != nil && m.ConnectorActions.Busy(id)
	})
	items := ui.NewMemoFunc(func() []string {
		if s := current(); s != nil && !busy.Get() {
			return m.serviceItems(s)
		}
		return nil
	}, slices.Equal[[]string])
	panel := kit.SettingsCard(c, ui.Column().Key(id).Style(style.Gap(14), style.Padding(16)))
	panel.Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			type media struct{ name, desc, icon string }
			title := ui.NewMemo(func() media {
				if s := current(); s != nil {
					desc := s.Description
					if s.Identity != "" {
						desc = s.Identity
					}
					return media{s.Name, desc, s.Icon}
				}
				return media{}
			})
			ui.Dynamic(func() {
				d := title.Get()
				kit.MediaRow(c, d.name, d.desc, func() { serviceTile(c, d.name, d.icon) }, nil).Style(style.MinWidth(0), style.Shrink(1))
			})
			serviceSwitch(c, m, id, current, busy.Get)
			ui.Dynamic(func() {
				keys := items.Get()
				if len(keys) == 0 {
					kit.Action(c, icons.EllipsisVertical, t("more"), true).Key("menu")
					return
				}
				kit.MenuButton(c, "connector-menu-"+id, func(b ui.Element) {
					kit.IconLook(c, b, icons.EllipsisVertical, t("more"), "", 28, false)
				}, func(menu *kit.Menu) {
					for _, k := range keys {
						it := menu.Item(t(k))
						if k == "connector_remove" {
							it.Danger()
						}
						if it.Chosen() {
							if s := m.service(id); s != nil {
								m.serviceAction(c, s, k)
							}
						}
					}
				}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
			})
		})
		ui.Spacer()
		ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(func() style.Color { return theme.Of(c).Separator() }))
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			method := ui.NewMemo(func() string {
				if s := current(); s != nil {
					if s.Manual {
						return "MCP"
					}
					if s.Method != "" {
						return t(s.Method)
					}
				}
				return t("connector_no_auth")
			})
			ui.Dynamic(func() { kit.Tag(c, method.Get()) })
			type status struct {
				state     settings.ConnStatus
				updated   string
				connected bool
			}
			info := ui.NewMemo(func() status {
				s := current()
				if s == nil {
					return status{}
				}
				st := settings.StatusOf(s)
				return status{st, serviceUpdated(s), s.Account && s.AccountOn && s.State == preview.Connected && st.Tools < 0 && !st.Connecting && !st.Failed && st.Problem == ""}
			})
			ui.Dynamic(func() {
				v := info.Get()
				if !v.connected {
					statusView(c, v.state, v.updated, busy.Get())
					return
				}
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					if busy.Get() {
						kit.Busy(c)
					} else {
						kit.StatusDot(c, kit.Positive, t("connector_connected")).Style(style.Size(6, 6))
					}
					ui.Text(t("connector_connected")).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).Success))
				})
			})
		})
	}).ContextMenu(func(menu *ui.Menu) {
		if s := m.service(id); s != nil {
			for _, k := range m.serviceItems(s) {
				menu.Item(t(k)).Disabled(busy.Get()).OnClick(func() {
					if live := m.service(id); live != nil {
						m.serviceAction(c, live, k)
					}
				})
			}
		}
	})
}

// Resolve edits against the latest snapshot. A service may keep its switch
// while the host replaces the backing accounts and server list.
func serviceSwitch(c *ui.Context, m *page, id string, current func() *preview.Service, busy func() bool) {
	type toggle struct {
		key, label, server string
		on                 bool
	}
	control := ui.NewMemo(func() toggle {
		if s := current(); s != nil {
			if s.Account {
				return toggle{key: "account", label: i18n.T(c, "connector_account_enabled") + " " + s.Name, on: s.AccountOn}
			}
			if len(s.Servers) == 1 {
				return toggle{"allowed", i18n.T(c, "connector_server_allowed") + " " + s.Name, s.Servers[0].Name, s.Servers[0].Allowed}
			}
		}
		return toggle{}
	})
	ui.Dynamic(func() {
		v := control.Get()
		if v.key == "" {
			return
		}
		on := ui.NewSignal(v.on)
		ui.Watch(on.Get, func(next, _ bool) {
			s := m.service(id)
			if s == nil || next == v.on {
				return
			}
			if v.key == "account" {
				s.AccountOn = next
				if m.Live && m.ConnectorActions != nil && m.ConnectorActions.Enable != nil {
					m.ConnectorActions.Enable(id, next)
				}
			} else if len(s.Servers) == 1 && s.Servers[0].Name == v.server {
				s.Servers[0].Allowed = next
				if m.Live && m.ConnectorActions != nil && m.ConnectorActions.AllowMCP != nil {
					m.ConnectorActions.AllowMCP(id, v.server, next)
				} else {
					kit.Toast(c, kit.Done, i18n.T(c, "connector_saved"))
				}
			}
			m.update()
		})
		ui.Switch(on, "").Key(v.key).Label(v.label).Disabled(func() bool {
			s := current()
			return s == nil || busy() || s.Account && s.State == preview.Connecting
		})
	})
}

// serviceUpdated is when the service's server last reported: the latest of
// several.
func serviceUpdated(s *preview.Service) (updated string) {
	if s.Account && !s.AccountOn {
		return ""
	}
	for _, x := range s.Servers {
		if x.Allowed && x.Problem == "" {
			updated = max(updated, x.Updated)
		}
	}
	return updated
}

// serviceAction does the row menu's item k for the service.
func (m *page) serviceAction(c *ui.Context, s *preview.Service, k string) {
	defer m.update()
	actions := m.ConnectorActions
	if !m.Live || actions == nil {
		actions = &settings.ConnectorActions{}
	}
	switch k {
	case "connector_remove":
		m.connRemoving = s.ID
	case "connector_details":
		m.connDetails = s.ID
	case "connector_confirm":
		if actions.Confirm != nil {
			actions.Confirm(s.ID)
		} else {
			m.editService(s)
		}
	case "connector_probe":
		if actions.Probe != nil {
			actions.Probe(s.ID)
		} else {
			settings.PreviewNotice(c)
		}
	case "connector_mcp_reconnect":
		if actions.Reconnect != nil {
			actions.Reconnect(s.ID)
		} else {
			settings.PreviewNotice(c)
		}
	case "connector_add_credentials":
		m.authenticate(s)
	case "connector_connect":
		if s.Account {
			m.editService(s)
		} else {
			m.authenticate(s)
		}
	case "connector_configure", "connector_bind", "connector_reauthorize":
		if s.Manual {
			m.configureServer(s)
		} else {
			m.editService(s)
		}
	}
}

// serviceItems are the actions the service's row can do now, as i18n keys in
// order: configure and delete for servers added by hand; the account's edit,
// check and delete; the credentials of a service whose plugin declares a
// connector; then reconnect for servers that may connect and details for
// services with servers. An action that cannot act is not listed.
func (m *page) serviceItems(s *preview.Service) []string {
	var out []string
	kind := m.connType(s.Type)
	waiting := slices.ContainsFunc(s.Servers, func(x preview.Server) bool {
		return x.Allowed && x.Problem == "" && x.State == preview.ServerAuth
	})
	switch {
	case s.Manual:
		out = []string{"connector_configure", "connector_remove"}
		if waiting && kind != nil && kind.Enabled && len(kind.Methods) > 0 {
			out = append(out, "connector_connect")
		}
	case s.Account:
		if kind != nil {
			label := "connector_configure"
			switch {
			case s.State == preview.NeedsConfirmation:
				label = "connector_confirm"
			case s.Method == "connector_cli":
				label = "connector_bind"
			case s.Method == "connector_oauth" && s.State == preview.Unconnected:
				label = "connector_connect"
			case s.Method == "connector_oauth":
				label = "connector_reauthorize"
			}
			out = append(out, label)
			if kind.Enabled && s.AccountOn && len(s.Servers) == 0 && (s.State == preview.Connected || s.State == preview.ConnFailed || s.State == preview.Expired) {
				out = append(out, "connector_probe")
			}
		}
		out = append(out, "connector_remove")
	case kind != nil && kind.Enabled && len(kind.Methods) > 0:
		// An account the connector has already is edited on its own row.
		account := m.service(s.Type)
		switch {
		case waiting:
			out = append(out, "connector_connect")
		case account == nil || !account.Account:
			out = append(out, "connector_add_credentials")
		}
	}
	if reconnectable(s) {
		out = append(out, "connector_mcp_reconnect")
	}
	if len(s.Servers) > 0 {
		out = append(out, "connector_details")
	}
	return out
}

// reconnectable reports whether a server of the service may be asked to
// connect: allowed, with nothing in its way and not connecting already.
func reconnectable(s *preview.Service) bool {
	if s.Account && !s.AccountOn {
		return false
	}
	return slices.ContainsFunc(s.Servers, func(x preview.Server) bool {
		return x.Allowed && x.Problem == "" && x.State != preview.ServerAuth && x.State != preview.ServerStarting
	})
}

func (m *page) connType(id string) *preview.ConnectorType {
	for i := range m.ConnTypes {
		if id != "" && m.ConnTypes[i].ID == id {
			return &m.ConnTypes[i]
		}
	}
	return nil
}

// Keep the portal mounted across server updates. CatalogEditor binds the
// server facts and actions independently, including for in-place updates.
func (m *page) watchDetails(c *ui.Context) {
	type header struct{ id, name, icon string }
	target := settings.ObserveValue(m.Model, func() header {
		if s := m.service(m.connDetails); s != nil {
			return header{s.ID, s.Name, s.Icon}
		}
		return header{}
	})
	ui.Dynamic(func() {
		if h := target(); h.id != "" {
			serviceDetails(c, m, h.id, h.name, h.icon)
		}
	})
}

func serviceDetails(c *ui.Context, m *page, id, name, icon string) {
	p := theme.Of(c)
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	type summary struct {
		status      settings.ConnStatus
		description string
	}
	info := settings.ObserveValue(m.Model, func() summary {
		if s := m.service(id); s != nil {
			return summary{settings.StatusOf(s), s.Description}
		}
		return summary{}
	})
	type serverFact struct {
		name, updated, problem, err string
		state                       preview.ServerState
		tools                       int
		allowed                     bool
	}
	servers := settings.ObserveRowsBy(m.Model, func() []preview.Server {
		if s := m.service(id); s != nil {
			return s.Servers
		}
		return nil
	}, func(x preview.Server) serverFact {
		return serverFact{x.Name, x.Updated, x.Problem, x.Error, x.State, x.Tools, x.Allowed}
	})
	type controls struct{ busy, configure, reconnect, connecting bool }
	actions := settings.ObserveValue(m.Model, func() controls {
		s := m.service(id)
		if s == nil {
			return controls{}
		}
		a := m.ConnectorActions
		live := m.Live && a != nil
		return controls{busy: live && a.Busy != nil && a.Busy(id), configure: live && !s.Manual && a.ConfigureMCP != nil, reconnect: reconnectable(s), connecting: live && info().status.Connecting}
	})
	open := true
	kit.CatalogEditor(c, draft(&open, func() { m.connDetails = ""; m.update() }), t("connector_details"), name, func() {
		serviceTile(c, name, icon)
	}, func() {
		v := info()
		st := v.status
		servers()
		s := m.service(id)
		if s == nil {
			return
		}
		var tags []string
		switch {
		case st.Tools >= 0:
			tags = []string{t("connector_connected"), t("connector_mcp_tools", "n", st.Tools)}
		case st.Connecting:
			tags = []string{t("connector_mcp_connecting")}
		case st.Failed:
			tags = []string{t("connector_mcp_failed")}
		case st.Problem != "":
			tags = []string{t(st.Problem)}
		}
		if len(tags) > 0 {
			kit.Tags(c, tags...).Style(style.Wrap(true))
		} else if v.description != "" {
			ui.Text(v.description).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
		}
		if st.Reason != "" {
			ui.Text(st.Reason).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground)).Selectable()
		}
		fact := func(key, label string, value func()) {
			ui.Row().Key(key).Style(style.Gap(12), style.Padding(8, 12)).Children(func() {
				ui.Text(label).Style(style.FontSize(kit.RowFont), style.Width(96), style.Shrink(0), style.TextColor(p.MutedForeground))
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(value)
			})
		}
		ui.Column().Key("facts").Style(style.BorderWidth(1), style.BorderColor(p.Border), style.Radius(p.RadiusLg)).Dividers(style.Rule{Width: 1, Color: p.Border}).Children(func() {
			for i, x := range s.Servers {
				ui.Column().Key(i).Dividers(style.Rule{Width: 1, Color: p.Border}).Children(func() {
					fact("server", t("connector_mcp_server"), func() {
						ui.Text(x.Name).Style(style.Font("monospace"), style.FontSize(kit.RowFont), style.SingleLine(true))
					})
					if len(s.Servers) > 1 {
						// One server's status is the summary already.
						one := *s
						one.Servers = []preview.Server{x}
						fact("status", t("connector_mcp_status"), func() { statusView(c, settings.StatusOf(&one), "", false) })
					}
					if x.Tools > 0 && x.State != preview.ServerUp {
						fact("tools", t("market_details_tools"), func() { ui.Text(t("connector_mcp_tools", "n", x.Tools)).Style(style.FontSize(kit.RowFont)) })
					}
					if x.Updated != "" {
						fact("updated", t("connector_mcp_updated_at"), func() { ui.Text(x.Updated).Style(style.FontSize(kit.RowFont)) })
					}
					if x.Error != "" {
						fact("error", t("connector_mcp_error"), func() { ui.Text(x.Error).Style(style.FontSize(kit.RowFont)).Selectable() })
					}
				})
			}
		})
	}, nil, func() {
		buttons := actions()
		kit.DialogFooter(c, func() {
			// A click is handled after this pass, so it closes through the
			// model, not through this pass's open.
			kit.Secondary(c, t("close")).Key("close").OnClick(func() { m.connDetails = ""; m.update() })
			if buttons.configure {
				// A plugin's own servers: its settings form, or the server's
				// editor. A server added by hand has Configure in its menu.
				kit.Secondary(c, t("connector_configure")).Key("configure").Disabled(buttons.busy).OnClick(func() {
					current := m.service(id)
					m.connDetails = ""
					if current != nil {
						m.configurePackage(current)
					}
					m.update()
				})
			}
			if buttons.connecting || buttons.reconnect {
				pendingButton(c, "reconnect", t("connector_mcp_reconnect"), buttons.busy, buttons.connecting).OnClick(func() {
					if current := m.service(id); !buttons.busy && current != nil && reconnectable(current) {
						m.serviceAction(c, current, "connector_mcp_reconnect")
					}
				})
			}
		})
	})
}

// draft mirrors control edits into the owning settings draft for this mount.
func draft[T comparable](field *T, changed ...func()) *ui.Signal[T] {
	value := ui.NewSignal(*field)
	ui.Watch(value.Get, func(next, _ T) {
		if next == *field {
			return
		}
		*field = next
		for _, notify := range changed {
			notify()
		}
	})
	return value
}
