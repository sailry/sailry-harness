package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	connectordesktop "github.com/sailry/sailry-harness/modules/connectors/desktop"
)

func TestFloatingConnectorAccountKeepsOriginAndNode(t *testing.T) {
	local, localTransport, _ := settingsPageFixture(t, protocol.NodeID{1}, true)
	remote, remoteTransport, _ := settingsPageFixture(t, protocol.NodeID{2}, true)
	r, settle := mountSettingsPageFixture(t, local, shell.Assemble(connectordesktop.Register))
	peer := r.newBinding(remote)
	r.bindings = map[string]*Runtime{remote.Target().String(): peer}
	m := r.App.Settings
	r.App.Page = shell.ConversationPage
	origin, managed := r.App.Page, m.ManagedNode
	host := &windowViewHost{runtime: r}
	closed := 0
	if !host.openConnectorAccount(remote.Target(), "github", func() { closed++ }) {
		t.Fatal("cannot open inline editor")
	}
	settingsPageStream(t, "connections", remoteTransport.streamed)
	settle()
	if m.Floating == nil || m.Floating.Section != settings.Connectors || m.ConnectorActions == nil || r.App.Page != origin || m.ManagedNode != managed {
		t.Fatal("editor changed underlying page")
	}
	if localTransport.opened.Load() != 0 || remoteTransport.opened.Load() != 1 || peer.currentSettingsPage(settings.Connectors) == nil {
		t.Fatalf("wrong target local=%d remote=%d active=%v", localTransport.opened.Load(), remoteTransport.opened.Load(), peer.currentSettingsPage(settings.Connectors) != nil)
	}
	if host.openConnectorAccount(local.Target(), "gitlab", nil) {
		t.Fatal("replaced an active editor")
	}
	m.CloseFloatingEditor()
	settle()
	if closed != 1 || m.ConnectorActions != nil || peer.currentSettingsPage(settings.Connectors) != nil {
		t.Fatal("editor did not release its node")
	}
}

func TestConversationMCPConfigurationTargets(t *testing.T) {
	for _, preview := range []string{"mcp-fixture", "", "mcp-other"} {
		summary := &protocol.ToolDetailSummary{HasDetails: true, Resolved: &protocol.ToolDetailResolved{
			Input:  protocol.ToolDetailInput{Summary: &protocol.ToolDetailText{Text: "mcp-fixture"}},
			Output: &protocol.ToolDetailOutput{Preview: preview},
		}}
		parts := []protocol.ConversationPart{{Kind: "tool_result", Data: protocol.ConversationPartToolResultPayload{Name: "manage_mcp", Summary: summary}}}
		var reply conversation.Reply
		projectParts(&reply, &transcriptText{}, parts, "entry", "", "", protocol.TurnID{}, "", toolAssociations{}, nil, nil, "en", 0, nil)
		call := reply.Blocks[0].Calls[0]
		if call.ConfigureMCP != (preview == "mcp-fixture") || call.ConfigureMCP && !call.Standalone {
			t.Fatalf("wrong MCP action for %q: %+v", preview, call)
		}
	}
}

func TestFloatingMCPReadsOnlySelectedServerOnConversationNode(t *testing.T) {
	local, localTransport, _ := settingsPageFixture(t, protocol.NodeID{1}, true)
	remote, transport, _ := settingsPageFixture(t, protocol.NodeID{2}, true)
	transport.mu.Lock()
	prior := transport.handle
	transport.handle = func(request protocol.Request) (link.Response, bool) {
		switch request.Command.Kind {
		case "read_plugin":
			cmd, _ := detail[protocol.CommandReadPluginPayload](request.Command.Data)
			info := protocol.PluginInfo{Summary: protocol.PluginSummary{Name: cmd.Name, Revision: 4}, McpSource: &protocol.PluginMcpDefinition{Kind: "stdio", Data: &protocol.PluginMcpDefinitionStdioPayload{Command: "npx", Args: []string{"-y", cmd.Name}, Env: []string{"TOKEN"}}}}
			return link.Response{Output: protocol.Output{Kind: "plugin", Data: info}}, true
		case "read_plugin_settings":
			cmd, _ := detail[protocol.CommandReadPluginSettingsPayload](request.Command.Data)
			return link.Response{Output: protocol.Output{Kind: "plugin_settings", Data: protocol.PluginSettingsState{Package: cmd.Package}}}, true
		}
		return prior(request)
	}
	transport.mu.Unlock()
	r, settle := mountSettingsPageFixture(t, local, shell.Assemble(connectordesktop.Register))
	peer := r.newBinding(remote)
	r.bindings = map[string]*Runtime{remote.Target().String(): peer}
	r.App.Page = shell.ConversationPage
	host := &windowViewHost{runtime: r}
	for i, name := range []string{"mcp-first", "mcp-second"} {
		if !host.openConnectorEditor(remote.Target(), "mcp", name, nil) {
			t.Fatal("editor failed to open")
		}
		settle()
		if r.App.Page != shell.ConversationPage || r.App.Settings.Floating == nil || r.App.Settings.Floating.ID != name || r.App.Settings.ConnectorActions == nil {
			t.Fatal("editor lost its session")
		}
		if transport.count("read_plugin") != i+1 || transport.count("read_plugin_settings") != i+1 || localTransport.count("read_plugin") != 0 || transport.opened.Load() != 0 {
			t.Fatalf("unexpected reads for %s: %d, %d", name, transport.count("read_plugin"), transport.count("read_plugin_settings"))
		}
		if info, ok := peer.connectorPackage("mcp:" + name); !ok || info.Summary.Name != name {
			t.Fatal("wrong package")
		}
		r.App.Settings.CloseFloatingEditor()
	}
	settle()
	if r.App.Settings.ConnectorActions != nil || peer.currentSettingsPage(settings.Connectors) != nil {
		t.Fatal("binding retained after close")
	}
}
