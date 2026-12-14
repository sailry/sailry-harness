package live

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/device"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDeviceProbeLifetime(t *testing.T) {
	for _, localDisable := range []bool{true, false} {
		snap := protocol.DefaultSnapshot()
		snap.Node = protocol.NodeID{0x31}
		var probes atomic.Int32
		source := newCapabilityTestNode(snap, func(req protocol.Request) link.Response {
			switch req.Command.Kind {
			case "inspect_host", "read_host_metrics", "stop_host_process":
				probes.Add(1)
			}
			return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeNotConfigured}}
		})
		r, _, _ := newWindowServicesFixture(t, source, nil)
		r.App.Settings.HideDeviceMetrics = localDisable
		r.App.Settings.SidebarMetrics = true
		tester := ui.NewTester(r.App.View, 1024, 720)
		tester.Frame()
		id := snap.Node.String()
		r.App.OpenHost(id)
		tester.Frame()
		r.workers.Wait()
		tester.Frame()
		r.workers.Wait()
		tester.Frame()
		first := probes.Load()
		if localDisable || !device.Available {
			if first != 0 {
				t.Fatalf("disabled desktop sent %d probes", first)
			}
		} else if first == 0 || !r.hosts[id].view.MonitorUnavailable {
			t.Fatal("device-less host was not detected")
		}
		for range 3 {
			tester.Advance(35 * time.Second)
			tester.Frame()
			r.workers.Wait()
		}
		if probes.Load() != first || r.App.Sidebar.Metrics != nil || r.hostActions(id).StopProcess != nil || r.hosts[id].metricsDemand {
			t.Fatalf("continued monitoring: %d -> %d", first, probes.Load())
		}
		if first > 0 {
			state := r.hosts[id]
			state.projectedConnected = false
			r.ensureHost(id, r, true)
			if state.view.MonitorUnavailable || !state.infoNext.IsZero() || !state.metricsNext.IsZero() {
				t.Fatal("reconnect did not allow a fresh probe")
			}
		}
	}
}
