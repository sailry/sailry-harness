package settings

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func (m *Model) managedHosts() []ProviderHost {
	if m.ManagedHosts != nil {
		return m.ManagedHosts()
	}
	if m.ProviderActions.Hosts != nil {
		return m.ProviderActions.Hosts()
	}
	return nil
}

// managedNodeID is the chosen host's Node ID, the local Node's for the
// initial empty choice. An unavailable choice stays selected.
func (m *Model) managedNodeID() string {
	if !m.Live {
		return ""
	}
	if m.ManagedNode != "" {
		return m.ManagedNode
	}
	hosts := m.managedHosts()
	if len(hosts) == 0 {
		return ""
	}
	return hosts[0].Node
}

func settingsTargetStatus(c *ui.Context, key string) {
	kit.Result(c, kit.ResultProps{Title: i18n.T(c, key), Card: true})
}

// ManagedNodeID resolves the selected settings Node, including the default local Node.
func (m *Model) ManagedNodeID() string { return m.managedNodeID() }

// ProviderHostName is the host label shown in the settings target selector.
// Local hosts resolve dynamically via local_host_name; remote peer hostnames
// are shown verbatim so device names never collide with i18n keys.
func ProviderHostName(c *ui.Context, host ProviderHost) string {
	if host.Local || host.Name == "local_host_name" || host.Name == "composer_host_local" {
		return i18n.T(c, "local_host_name")
	}
	if host.Name != "" {
		return host.Name
	}
	return shortHostNodeID(host.Node)
}

// ProviderHostLabel is label with its host's name when several hosts are
// connected.
func ProviderHostLabel(c *ui.Context, m *Model, node, label string) string {
	if node == "" {
		return label
	}
	hosts := m.managedHosts()
	if len(hosts) < 2 {
		return label
	}
	for _, host := range hosts {
		if host.Node == node {
			return label + " (" + ProviderHostName(c, host) + ")"
		}
	}
	return label + " (" + shortHostNodeID(node) + ")"
}

func shortHostNodeID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
