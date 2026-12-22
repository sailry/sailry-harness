package live

import (
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func newHostProjectionFixture(t testing.TB, history int) (*Runtime, *terminalTabsTestNode, protocol.NodeID) {
	t.Helper()
	snap := protocol.DefaultSnapshot()
	snap.Node = protocol.NodeID{1}
	snap.ProjectSources = []string{"local", "clone"}
	snap.HostTools = []protocol.HostTool{{Name: "git", Available: false}}
	source := newCapabilityTestNode(snap, nil)
	controller := client.New(link.NewLocal(snap.Node, snap.Node, source))
	t.Cleanup(func() { _ = controller.Close() })
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err := New(t.Context(), controller, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	known := make(map[string]preferences.Device, history)
	for i := range history {
		known[fmt.Sprintf("%064x", i+1)] = preferences.Device{Alias: "remembered"}
	}
	r.Preferences.Data.Devices = &known
	id := protocol.NodeID{2}
	name := "build"
	r.network = &Network{peers: map[protocol.NodeID]*networkPeer{
		id: {address: link.EndpointAddress{ID: id}, info: link.PeerInfo{Name: &name, Platform: "linux", Execution: true}},
	}}
	r.project()
	return r, source, id
}

func TestHostProjectionSkipsUnrelatedDeliveries(t *testing.T) {
	r, source, id := newHostProjectionFixture(t, 128)
	known := r.Preferences.Data.Devices
	hosts := r.App.Data.Hosts
	devices := r.App.Settings.Devices
	source.snapshot.Cursor++
	if err := r.controller.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.network.changed()
	r.project()
	r.delivered++
	if r.hostsNeedProject(r.App.Data) || &hosts[0] != &r.App.Data.Hosts[0] || &devices[0] != &r.App.Settings.Devices[0] || known != r.Preferences.Data.Devices {
		t.Fatal("unrelated snapshot or callback rebuilt the host directory")
	}
	if r.hosts[r.hostIDString()].projectedRev != r.controller.Revision() {
		t.Fatal("unrelated Client revision was not consumed")
	}
	source.snapshot.Cursor++
	source.snapshot.HostTools = []protocol.HostTool{{Name: "git", Available: true}}
	if err := r.controller.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.project()
	if !r.App.Data.Hosts[0].CanClone || hosts[0].CanClone {
		t.Fatal("host capability change did not publish a distinct, current host list")
	}
	r.network.peers[id].online = true
	r.network.revision++
	r.project()
	if !r.App.Settings.Devices[1].Online || devices[1].Online {
		t.Fatal("network change did not publish a distinct, current device list")
	}
	if r.Preferences.Data.Devices != known || len(*known) != 130 {
		t.Fatal("connection state rewrote the remembered device directory")
	}
}

func TestHostProjectionPreservesHistoricalDevices(t *testing.T) {
	r, _, id := newHostProjectionFixture(t, 128)
	known := *r.Preferences.Data.Devices
	saved := known[id.String()]
	saved.Alias = "other window"
	known[id.String()] = saved
	r.project()
	if r.App.Settings.Devices[1].Name != saved.Alias || r.App.Data.Hosts[1].Name != saved.Alias {
		t.Fatal("lost a shared profile's alias change")
	}
	r.network.peers[id].info.Name = new("renamed")
	r.network.revision++
	r.project()
	current := known[id.String()]
	if current.Alias != saved.Alias || stringValue(current.Name) != "renamed" || stringValue(saved.Name) != "build" || current.Platform != saved.Platform {
		t.Fatal("reported name change overwrote unrelated device fields")
	}
	delete(r.network.peers, id)
	r.network.revision++
	r.project()
	if len(r.App.Settings.Devices) != 1 || len(r.App.Data.Hosts) != 1 || known[id.String()] != current || known[fmt.Sprintf("%064x", 1)].Alias != "remembered" {
		t.Fatal("removing a peer lost remembered devices or kept the live host")
	}
}

func BenchmarkProjectHostsHistory(b *testing.B) {
	for _, history := range []int{0, 1024, 16384} {
		b.Run(fmt.Sprint(history), func(b *testing.B) {
			r, _, _ := newHostProjectionFixture(b, history)
			b.ReportAllocs()
			for b.Loop() {
				r.projectHosts(r.App.Data)
			}
		})
	}
}

func TestWindowHostNamesTrackDirectoryChanges(t *testing.T) {
	r, _, id := newHostProjectionFixture(t, 512)
	h := &windowViewHost{runtime: r}
	h.syncState(true)
	offline := protocol.NodeID{31: 1}
	if got := h.nodeLabel(offline); got != "remembered" {
		t.Fatalf("offline label = %q", got)
	}
	r.project()
	r.delivered++
	if allocs := testing.AllocsPerRun(5, func() { h.syncState(false) }); allocs >= 512 {
		t.Fatalf("unchanged frame allocated %.0f times for 512 historical devices", allocs)
	}
	if !r.renameHost(id.String(), "Build lab") {
		t.Fatal("rename failed")
	}
	delete(r.network.peers, id)
	r.network.revision++
	r.project()
	h.syncState(false)
	if got := h.nodeLabel(id); got != "Build lab" {
		t.Fatalf("disconnected host lost alias: %q", got)
	}
	// The shared profile may change while neither window has this host online.
	delete(*r.Preferences.Data.Devices, offline.String())
	r.prefsRevision++
	h.syncState(false)
	if got := h.nodeLabel(offline); got != shortNodeID(offline.String()) {
		t.Fatalf("forgotten host retained its old label: %q", got)
	}
}

func BenchmarkWindowHostNamesHistory(b *testing.B) {
	for _, history := range []int{0, 1024, 16384} {
		b.Run(fmt.Sprint(history), func(b *testing.B) {
			r, _, _ := newHostProjectionFixture(b, history)
			h := &windowViewHost{runtime: r}
			h.syncState(true)
			b.ReportAllocs()
			for b.Loop() {
				h.syncState(false)
			}
		})
	}
}

func TestPeerRefreshKeepsHistoricalNames(t *testing.T) {
	r, _, id := newHostProjectionFixture(t, 16384)
	h := &windowViewHost{runtime: r}
	h.syncState(true)
	if allocs := testing.AllocsPerRun(5, func() {
		r.network.revision++
		r.projectUpdatedHosts(r.App.Data)
		h.syncState(false)
	}); allocs >= 512 {
		t.Errorf("peer refresh scanned historical devices: %.0f allocations", allocs)
	}
	if allocs := testing.AllocsPerRun(5, func() { h.currentEntries() }); allocs >= 32 {
		t.Errorf("listing active entries scanned historical devices: %.0f allocations", allocs)
	}
	peer := r.network.peers[id]
	peer.online = true
	r.network.revision++
	r.projectUpdatedHosts(r.App.Data)
	h.syncState(false)
	if !r.App.Settings.Devices[1].Online || h.nodeLabel(id) != "build" {
		t.Fatal("connection update lost the current device or label")
	}
	peer.info.Name = new("another host")
	r.network.revision++
	r.projectUpdatedHosts(r.App.Data)
	h.syncState(false)
	if h.nodeLabel(id) != "another host" || h.rememberedNames[id] != "another host" {
		t.Fatal("host rename did not reach the window")
	}
	if !r.renameHost(id.String(), "Build alias") {
		t.Fatal("could not set a live alias")
	}
	h.syncState(false)
	if h.rememberedNames[id] != "Build alias" {
		t.Fatal("cached names did not receive the local alias")
	}
}

func BenchmarkPeerRefreshHistory(b *testing.B) {
	for _, history := range []int{0, 16384} {
		r, _, _ := newHostProjectionFixture(b, history)
		h := &windowViewHost{runtime: r}
		h.syncState(true)
		b.Run(fmt.Sprintf("refresh/%d", history), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				r.network.revision++
				r.projectUpdatedHosts(r.App.Data)
				h.syncState(false)
			}
		})
		b.Run(fmt.Sprintf("entries/%d", history), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				h.currentEntries()
			}
		})
	}
}
