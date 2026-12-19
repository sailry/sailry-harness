//go:build mygo1

package live

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/host"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPairedHostSelfUpdate(t *testing.T) {
	r := &Runtime{ctx: t.Context(), connections: &connectionState{}, hosts: make(map[string]*liveHost), network: &Network{peers: make(map[protocol.NodeID]*networkPeer)}}
	makePeer := func(n byte) (*liveHost, *terminalTabsTestNode) {
		t.Helper()
		node := protocol.NodeID{n}
		id := node.String()
		snap := protocol.DefaultSnapshot()
		snap.Node = node
		src := &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snap}, respond: func(request protocol.Request) link.Response {
			return link.Response{Output: protocol.Output{Kind: "host_update_started"}}
		}}
		ctrl := client.New(link.NewLocal(node, protocol.NodeID{99}, src))
		if err := ctrl.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.workers.Wait(); _ = ctrl.Close() })
		state := &liveHost{node: node, owner: &Runtime{ctx: t.Context(), controller: ctrl}, info: &protocol.HostInfo{Node: node, SelfUpdate: true}, view: &host.Host{ID: id, Runtime: host.Runtime{Version: "1.2.3"}, Update: &host.Update{}}, update: &hostUpdate{paired: true}}
		r.hosts[id] = state
		r.network.peers[node] = &networkPeer{trust: link.PeerTrust{ID: node, Direction: link.DirectionHost}, controller: ctrl, online: true, inspection: 5, inspected: 5}
		return state, src
	}
	a, first := makePeer(1)
	b, other := makePeer(2)
	r.connections.releases = hostReleaseCache{checked: time.Now(), version: "1.2.4"}
	r.refreshHostRelease(a, false)
	r.refreshHostRelease(b, false)
	id := a.view.ID
	row := r.connectionUpdateRow(id)
	if row.Phase != "available" || row.Busy || row.Current != "1.2.3" || row.Target != "1.2.4" {
		t.Fatal(row)
	}
	b.info.SelfUpdate = false
	if got := r.connectionUpdateRow(b.view.ID); got.Phase != "unsupported" {
		t.Fatal(got)
	}
	r.runConnectionUpdate(b.view.ID, row)
	a.update.busy = true
	r.runConnectionUpdate(id, row)
	busy := r.connectionUpdateRow(id)
	r.runConnectionUpdate(id, busy)
	wait := r.connectionUpdateRow(id)
	if !busy.Busy || wait.Phase != "waiting" {
		t.Fatal(busy, wait)
	}
	r.runConnectionUpdate(id, wait)
	if a.update.waiting || a.update.preparing {
		t.Fatal("cancel did not clear wait")
	}
	r.runConnectionUpdate(id, busy)
	a.update.busy = false
	r.requestSelfUpdate(a)
	r.runConnectionUpdate(id, row)
	if r.connectionUpdateRow(id).Phase != "applying" {
		t.Fatal(r.connectionUpdateRow(id))
	}
	r.workers.Wait()
	tester := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.OnFrame(func(ui.Frame) bool {
			drainRuntimeQueue(r, c)
			if a.update.verifiedTarget != "" {
				a.update.nextVerify = c.Now().Add(time.Second)
				r.verifyHost(c, a)
			}
			return true
		})
	}, 600, 400, 1, "", ui.TesterOptions{})
	t.Cleanup(tester.Close)
	tester.Frame()
	if got := r.connectionUpdateRow(id); got.Phase != "reconnecting" || got.Current != "1.2.3" {
		t.Fatal(got)
	}
	calls := first.sent("update_host")
	if len(calls) != 1 || len(first.sent("update_ssh_host")) != 0 || len(other.sent("update_host")) != 0 {
		t.Fatal(calls)
	}
	if p, ok := detail[protocol.CommandUpdateHostPayload](calls[0].Data); !ok || p.Target != "1.2.4" || p.ExpectedCurrent != "1.2.3" {
		t.Fatal(calls)
	}
	peer := r.network.peers[a.node]
	version := "1.2.4"
	wireVersion := uint16(protocol.VERSION)
	peer.info = link.PeerInfo{Execution: true, SoftwareVersion: &version, Protocol: &wireVersion}
	tester.Frame()
	if r.connectionUpdateRow(id).Phase != "reconnecting" {
		t.Fatal("cached inspection accepted")
	}
	peer.inspected++
	version = "1.2.3"
	tester.Frame()
	if r.connectionUpdateRow(id).Phase != "reconnecting" {
		t.Fatal("old version accepted")
	}
	version = "1.2.4"
	tester.Frame()
	if got := r.connectionUpdateRow(id); got.Phase != "success" || got.Current != version {
		t.Fatal(got)
	}
	r.beginVerification(a, "1.2.5", time.Time{})
	tester.Frame()
	if got := r.connectionUpdateRow(id); got.Phase != "failed" || got.Error != "host_update_verify_failed" {
		t.Fatal(got)
	}
}
