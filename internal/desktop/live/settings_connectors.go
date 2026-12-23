package live

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) openConversationMCP(c *ui.Context, session, name string) {
	root := r.localRuntime()
	owner, _ := root.conversationLinkOwner(session)
	if owner == nil || !strings.HasPrefix(name, "mcp-") || !plugins.ValidateName(name) ||
		!(&windowViewHost{runtime: root}).openConnectorEditor(owner.controller.Target(), "mcp", name, nil) {
		root.connectorError(c, unavailableLink())
	}
}

func (h *windowViewHost) openConnectorAccount(node protocol.NodeID, provider string, closed func()) bool {
	return h.openConnectorEditor(node, "account", provider, closed)
}

func (h *windowViewHost) openConnectorEditor(node protocol.NodeID, kind, name string, closed func()) bool {
	if !h.open() || name == "" {
		return false
	}
	root := h.runtime.localRuntime()
	app := root.App
	if app.Page == shell.SettingsPage || app.DemoOn() || app.Settings.Floating != nil {
		return false
	}
	// A second editor may open before the frame that retires the last one.
	// Release its target first, even when both belong to the same Node.
	if root.settingsPage(settings.Connectors) != nil {
		root.syncSettingsPages()
	}
	owner := root
	if node != (protocol.NodeID{}) {
		owner = root.runtimeFor(node.String())
	}
	if owner == nil || !owner.controller.Connected() {
		return false
	}
	origin, user, id := app.Page, settingsTargetUser(owner), owner.controller.Target().String()
	editor := &settings.FloatingEditor{Section: settings.Connectors}
	editor.PageTarget = settings.PageTarget{Model: app.Settings.Model, Node: id, Context: owner.ctx, Current: func() bool {
		return h.open() && app.Settings.Floating == editor && app.Page == origin && !app.DemoOn() &&
			root.runtimeFor(id) == owner && owner.controller.Connected() && settingsTargetUser(owner) == user
	}}
	editor.Close = func() {
		if p := app.Settings.ConnectorPageState; p != nil {
			p.CloseDialogs()
		}
		if closed != nil && h.open() && app.Page == origin {
			closed()
		}
		root.wake()
	}
	if !app.Settings.OpenFloatingEditor(editor, kind, name) {
		return false
	}
	root.syncSettingsPages()
	if owner.currentSettingsPage(settings.Connectors) == nil {
		app.Settings.CloseFloatingEditor()
		return false
	}
	root.wake()
	return true
}

func (r *Runtime) BindConnectorSettings() settings.WindowBinding {
	m := r.App.Settings
	return settings.WindowBinding{AlsoVisible: func() bool {
		return m.Floating != nil && m.Floating.Section == settings.Connectors && m.Floating.Current()
	}, Mount: func(target settings.PageTarget) settings.PageBinding {
		owner := r.runtimeFor(target.Node)
		if owner.authorizations == nil {
			owner.initAuthorization()
		}
		state := owner.authorizations
		on := func(act func()) bool {
			if !target.Current() {
				return false
			}
			act()
			return true
		}
		// The inline MCP form only needs the selected package. Do not
		// subscribe to accounts or load the entire plugin inventory.
		inline := m.Floating != nil && m.Floating.Section == settings.Connectors && m.Floating.Kind == "mcp"
		configure := owner.configureConnectorMCP
		if inline {
			name := m.Floating.ID
			configure = func(id string) {
				if id != "mcp:"+name || !strings.HasPrefix(name, "mcp-") {
					return
				}
				owner.readPageCommand(target, protocol.Command{Kind: "read_plugin", Data: protocol.CommandReadPluginPayload{Name: name}}, func(c *ui.Context, output protocol.Output, err error) {
					info, ok := detail[protocol.PluginInfo](output.Data)
					if err == nil && (!ok || info.Summary.Name != name || info.McpSource == nil) {
						err = &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Standalone MCP server is unavailable"}
					}
					if err != nil {
						owner.connectorError(c, err)
						m.FailMCPConfiguration(id, faultDetail(err))
						return
					}
					state.packages[name] = info
					owner.configureConnectorMCP(id)
				})
			}
		}
		m.ConnectorActions = &settings.ConnectorActions{
			Save: func(draft settings.ConnectorDraft, done func(bool)) {
				if !on(func() { owner.saveConnector(draft, done) }) && done != nil {
					done(false)
				}
			},
			Enable:    func(id string, enabled bool) { on(func() { owner.enableConnector(id, enabled) }) },
			Remove:    func(id string) { on(func() { owner.removeConnector(id) }) },
			Confirm:   func(id string) { on(func() { owner.confirmConnector(id) }) },
			Probe:     func(id string) { on(func() { owner.probeConnection(id) }) },
			Reconnect: func(id string) { on(func() { owner.reconnectMCP(id) }) },
			InspectCLI: func(id string, done func([]string)) {
				if !on(func() { owner.inspectConnectorCLI(id, done) }) {
					done(nil)
				}
			},
			SaveMCP: func(draft settings.MCPDraft, done func(bool)) {
				if !on(func() { owner.saveMCP(draft, done) }) {
					done(false)
				}
			},
			AllowMCP: func(id, server string, allowed bool) { on(func() { owner.allowMCP(id, server, allowed) }) },
			Submit:   func(callback string) { on(func() { owner.submitConnectorLogin(callback) }) },
			Cancel:   func() { on(owner.cancelConnectorLogin) },
			Retry: func() {
				on(func() {
					if previous := state.connector; previous != nil {
						owner.saveConnector(previous.connector, nil)
					}
				})
			},
			ConfigureMCP: func(id string) { on(func() { configure(id) }) },
			Busy:         func(id string) bool { return target.Current() && state.connectorBusy[id] },
			Help: func(id, name string) string {
				if target.Current() {
					for _, field := range state.types[id].Declaration.Fields {
						if field.Name == name && field.Help != nil {
							return *field.Help
						}
					}
				}
				return ""
			},
		}
		if inline {
			configure("mcp:" + m.Floating.ID)
			return settings.PageBinding{Close: func() { m.ConnectorActions = nil }}
		}
		owner.observeSettingsConnections(target)
		owner.readConnectorPackages()
		return settings.PageBinding{
			Follow: owner.followConnectorPackages,
			Recover: func() {
				if state.connectionsFailed {
					owner.observeSettingsConnections(target)
				}
			},
			Close: func() {
				if attempt := state.connector; attempt != nil {
					owner.cancelConnectorLogin()
					attempt.cancel()
					state.connector = nil
				}
				if page := m.ConnectorPageState; page != nil {
					page.CloseDialogs()
				}
				m.ConnectorActions = nil
				m.Services, m.ConnTypes, m.ConnAccounts = nil, nil, nil
				clear(state.types)
				clear(state.connections)
				clear(state.mcpDrafts)
			},
		}
	}}
}
