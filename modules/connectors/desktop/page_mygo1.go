//go:build mygo1

package desktop

import (
	"slices"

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
			ui.Dynamic(func() {
				settings.Title(c, s)
				settings.HeadingCount(c, i18n.T(c, "connector_services"), len(s.Services))
			})
		},
		Render: render,
		OpenEditor: func(model *settings.Model, kind, id string) bool {
			if kind != "account" || id == "" || !model.Live {
				return false
			}
			p := pageFor(model)
			p.connector = connectorEditor{open: true, query: id, direct: true, fields: map[string]string{}}
			p.update()
			return true
		},
		Dialogs: func(c *ui.Context, model *settings.Model) bool {
			p := pageFor(model)
			e := &p.connector
			if e.open && e.kind == nil && e.direct {
				id := e.query + "/" + e.query
				if k := p.connType(id); k != nil && k.Enabled {
					p.addCredentials(&preview.Service{Type: id})
				}
			}
			connectorDialog(c, p)
			connectorAuthorizationDialog(c, p)
			a := model.ConnectorActions
			return e.open || a != nil && (a.Authorization.Open || a.Consent != nil && a.Consent.Open)
		},
	}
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
	ui.Dynamic(func() { settings.Title(c, s); m.cards(c) })
	mcpDialog(c, m)
	connectorDialog(c, m)
	ui.Dynamic(func() { settings.Title(c, s); m.prompts(c) })
}

// The Connectors page and the MCP editor (settings/mcp*): a toolbar of
// method filter, Add MCP and Add; each service a card with its status,
// its switch and menu; the add dialog (choose a connector, then its method
// and fields), the details dialog, and the MCP server editor.

// connectorMethods are the filter's choices, "" for all. No authentication
// is a service without an account: its servers connect as they are.
var connectorMethods = []string{"", "connector_no_auth", "connector_oauth", "connector_application", "connector_token", "connector_cli"}

func (m *page) cards(c *ui.Context) {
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
			kit.Secondary(c, t("mcp_add")).Key("add-mcp").OnClick(func() { m.mcp = mcpEditor{open: true}; m.update() })
			settings.IconButton(c, "add", icons.Plus, t("settings_add"), true, false).OnClick(func() { m.connector = connectorEditor{open: true, fields: map[string]string{}}; m.update() })
		})
		var shown []int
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
			shown = append(shown, i)
		}
		if len(shown) == 0 {
			kit.Result(c, kit.ResultProps{Icon: icons.Network, Title: t("connector_empty"), Card: true})
			return
		}
		ui.Dynamic(func() {
			kit.CatalogGrid(c, kit.CatalogWidth(c, body), func() {
				for _, i := range shown {
					serviceCard(c, m, &m.Services[i])
				}
			})
		})
	})
}
func (m *page) prompts(c *ui.Context) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	// A package's settings form is where its servers are configured; the
	// connector's editor opens from the service's card.
	serviceDetails(c, m)
	settings.PackageConfigurationDialog(c, m.Model)
	connectorAuthorizationDialog(c, m)
	if s := m.service(m.connRemoving); s != nil {
		open := true
		settings.Confirm(c, "remove", &open, t("connector_remove"), t("connector_remove_effect", "name", s.Name), t("connector_remove"), func(ok bool) {
			m.connRemoving = ""
			defer m.update()
			if !ok {
				return
			}
			if m.Live && m.ConnectorActions != nil && m.ConnectorActions.Remove != nil {
				m.ConnectorActions.Remove(s.ID)
			} else {
				m.Services = slices.DeleteFunc(m.Services, func(x preview.Service) bool { return x.ID == s.ID })
				kit.Toast(c, kit.Done, t("connector_removed"))
			}
		})
	}
}

func (m *page) service(id string) *preview.Service {
	for i := range m.Services {
		if id != "" && m.Services[i].ID == id {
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

func serviceCard(c *ui.Context, m *page, s *preview.Service) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	desc := s.Description
	if s.Identity != "" {
		desc = s.Identity
	}
	st := settings.StatusOf(s)
	// A command of the service under way holds its controls: none of them
	// is asked for twice.
	busy := m.Live && m.ConnectorActions != nil && m.ConnectorActions.Busy != nil && m.ConnectorActions.Busy(s.ID)
	items := m.serviceItems(s)
	method := t("connector_no_auth")
	if s.Manual {
		method = "MCP"
	} else if s.Method != "" {
		method = t(s.Method)
	}
	panel := kit.SettingsCard(c, ui.Column().Key(s.ID).Style(style.Gap(14), style.Padding(16)))
	panel.Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			kit.MediaRow(c, s.Name, desc, func() { serviceTile(c, s.Name, s.Icon) }, nil).Style(style.MinWidth(0), style.Shrink(1))
			switch {
			case s.Account:
				ui.Switch(draft(&s.AccountOn, func() {
					defer m.update()
					if m.Live && m.ConnectorActions != nil && m.ConnectorActions.Enable != nil {
						m.ConnectorActions.Enable(s.ID, s.AccountOn)
					}
				}), "").Key("account").Label(t("connector_account_enabled") + " " + s.Name).Disabled(busy || s.State == preview.Connecting)
			case len(s.Servers) == 1:
				ui.Switch(draft(&s.Servers[0].Allowed, func() {
					defer m.update()
					if m.Live && m.ConnectorActions != nil && m.ConnectorActions.AllowMCP != nil {
						m.ConnectorActions.AllowMCP(s.ID, s.Servers[0].Name, s.Servers[0].Allowed)
					} else {
						kit.Toast(c, kit.Done, t("connector_saved"))
					}
				}), "").Key("allowed").Label(t("connector_server_allowed") + " " + s.Name).Disabled(busy)
			}
			if len(items) == 0 || busy {
				kit.Action(c, icons.EllipsisVertical, t("more"), true).Key("menu")
				return
			}
			kit.MenuButton(c, "connector-menu-"+s.ID, func(b ui.Element) {
				kit.IconLook(c, b, icons.EllipsisVertical, t("more"), "", 28, false)
			}, func(menu *kit.Menu) {
				for _, k := range items {
					it := menu.Item(t(k))
					if k == "connector_remove" {
						it.Danger()
					}
					if it.Chosen() {
						m.serviceAction(c, s, k)
					}
				}
			}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
		})
		ui.Spacer()
		ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(theme.Of(c).Separator()))
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			kit.Tag(c, method)
			if s.Account && s.AccountOn && s.State == preview.Connected && st.Tools < 0 && !st.Connecting && !st.Failed && st.Problem == "" {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					if busy {
						kit.Busy(c)
					} else {
						kit.StatusDot(c, kit.Positive, t("connector_connected")).Style(style.Size(6, 6))
					}
					ui.Text(t("connector_connected")).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).Success))
				})
			} else {
				statusView(c, st, serviceUpdated(s), busy)
			}
		})
	}).ContextMenu(func(menu *ui.Menu) {
		// The card's own menu, as the system draws it.
		for _, k := range items {
			menu.Item(t(k)).Disabled(busy).OnClick(func() { m.serviceAction(c, s, k) })
		}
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

// serviceDetails is the service with its summary over each server's facts,
// Close and Reconnect.
func serviceDetails(c *ui.Context, m *page) {
	s := m.service(m.connDetails)
	if s == nil {
		return
	}
	p := theme.Of(c)
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	open := true
	live := m.Live && m.ConnectorActions != nil
	busy := live && m.ConnectorActions.Busy != nil && m.ConnectorActions.Busy(s.ID)
	st := settings.StatusOf(s)
	kit.CatalogEditor(c, draft(&open, func() { m.connDetails = ""; m.update() }), t("connector_details"), s.Name, func() {
		serviceTile(c, s.Name, s.Icon)
	}, func() {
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
		} else if s.Description != "" {
			ui.Text(s.Description).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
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
		kit.DialogFooter(c, func() {
			// A click is handled after this pass, so it closes through the
			// model, not through this pass's open.
			kit.Secondary(c, t("close")).Key("close").OnClick(func() { m.connDetails = ""; m.update() })
			if live && !s.Manual && m.ConnectorActions.ConfigureMCP != nil {
				// A plugin's own servers: its settings form, or the server's
				// editor. A server added by hand has Configure in its menu.
				kit.Secondary(c, t("connector_configure")).Key("configure").Disabled(busy).OnClick(func() {
					m.connDetails = ""
					m.configurePackage(s)
					m.update()
				})
			}
			if connecting := st.Connecting && live; connecting || reconnectable(s) {
				pendingButton(c, "reconnect", t("connector_mcp_reconnect"), busy, connecting).OnClick(func() {
					if !busy && reconnectable(s) {
						m.serviceAction(c, s, "connector_mcp_reconnect")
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
