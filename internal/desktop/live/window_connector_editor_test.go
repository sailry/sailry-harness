package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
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
