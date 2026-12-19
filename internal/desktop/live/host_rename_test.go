package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestHostRenameSurvivesRefreshAndRestart(t *testing.T) {
	snap := protocol.DefaultSnapshot()
	snap.Node = protocol.NodeID{1}
	r, _, _ := newWindowServicesFixture(t, newCapabilityTestNode(snap, nil), nil)
	first, second := protocol.NodeID{2}, protocol.NodeID{3}
	name := "debian"
	r.network = &Network{peers: map[protocol.NodeID]*networkPeer{}}
	for _, id := range []protocol.NodeID{first, second} {
		r.network.peers[id] = &networkPeer{address: link.EndpointAddress{ID: id}, info: link.PeerInfo{Name: &name, Execution: true, Platform: "linux"}}
	}
	r.projectHosts(r.App.Data)
	r.hosts[second.String()].info = &protocol.HostInfo{Name: &name}
	rename := r.App.Settings.ConnectionActions.RenameHost
	if rename == nil || rename(snap.Node.String(), "remote") || !rename(second.String(), "Build lab") {
		t.Fatal("expected renaming only the remote executor to succeed")
	}
	check := func(want string) {
		t.Helper()
		hosts := r.App.Data.Hosts
		if len(hosts) != 3 || hosts[1].Name != "debian" || hosts[2].Name != want || hosts[2].ID != second.String() {
			t.Fatalf("project host choices: %+v", hosts)
		}
		if r.App.Settings.Devices[2].Name != want || r.hosts[second.String()].view.Name != want ||
			r.canonicalHostName(second, nil) != want || r.rememberedHostNames()[second] != want {
			t.Fatalf("inconsistent host labels: %+v, %+v", r.App.Settings.Devices, r.rememberedHostNames())
		}
	}
	check("Build lab")
	r.savePreferences()
	r.workers.Wait()
	saved := preferences.Open(r.Preferences.Path)
	if saved.Data.Devices == nil {
		t.Fatal("missing saved devices", saved.Err)
	}
	dev := (*saved.Data.Devices)[second.String()]
	if dev.Alias != "Build lab" || dev.Name == nil || *dev.Name != "debian" {
		t.Fatalf("saved device: %+v", dev)
	}
	r.Preferences.Data = saved.Data
	r.network.peers[second].online = true
	nextName := "debian-12"
	r.network.peers[second].info.Name = &nextName
	r.hosts[second.String()].info.Name = &nextName
	r.projectHosts(r.App.Data)
	check("Build lab")
	if !rename(second.String(), "") {
		t.Fatal("could not clear alias")
	}
	check(nextName)
}
