package live

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/device"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type deniedMonitorNode struct {
	*terminalTabsTestNode
	deny   string
	probes atomic.Int32
}

func (n *deniedMonitorNode) Dispatch(ctx context.Context, node protocol.NodeID, req protocol.Request) (link.Admission, error) {
	if req.Command.Kind == "inspect_host" || req.Command.Kind == "read_host_metrics" {
		n.probes.Add(1)
		if req.Command.Kind == n.deny {
			return link.Admission{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "monitor access refused"}
		}
	}
	return n.terminalTabsTestNode.Dispatch(ctx, node, req)
}

func TestDeviceMonitorDenied(t *testing.T) {
	if !device.Available {
		t.Skip("device monitoring is not built")
	}
	for _, denied := range []string{"inspect_host", "read_host_metrics"} {
		t.Run(denied, func(t *testing.T) {
			snap := protocol.DefaultSnapshot()
			snap.Node = protocol.NodeID{0x32}
			source := &deniedMonitorNode{deny: denied, terminalTabsTestNode: newCapabilityTestNode(snap, func(req protocol.Request) link.Response {
				switch req.Command.Kind {
				case "inspect_host":
					info := protocol.DefaultHostInfo()
					info.Node = snap.Node
					return link.Response{Output: protocol.Output{Kind: "host_info", Data: info}}
				case "read_host_metrics":
					return link.Response{Output: protocol.Output{Kind: "host_metrics", Data: protocol.HostMetricsSample{Node: snap.Node, SampledAtMs: 1}}}
				}
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable}}
			})}
			r, _, _ := bindWindowServicesFixture(t, snap.Node, source, nil)
			r.App.Settings.SidebarMetrics = true
			id := snap.Node.String()
			r.App.OpenHost(id)
			state := r.hosts[id]
			// Queue both callbacks before rendering, with a stale success after the refusal.
			first := func() { r.readHostInfo(state) }
			second := func() { r.readHostMetrics(state, true) }
			if denied == "read_host_metrics" {
				first, second = second, first
			}
			first()
			r.workers.Wait()
			second()
			r.workers.Wait()
			if source.probes.Load() != 2 || !state.infoPending || !state.metricsPending {
				t.Fatalf("expected two concurrent probes, got %d", source.probes.Load())
			}
			tester := uitest.New(r.App.View, 1024, 720, 1, "zh-CN", ui.TesterOptions{})
			defer tester.Close()

			r.App.Notify()
			tester.Frame()
			if !state.view.MonitorUnavailable || state.view.Offline || state.view.MetricsError != "" || state.view.Runtime.Error != "" || state.info != nil || state.sample != nil || state.infoPending || state.metricsPending {
				t.Fatalf("monitor refusal did not stop both probes: info=%v sample=%v runtime=%q metrics=%q", state.info != nil, state.sample != nil, state.view.Runtime.Error, state.view.MetricsError)
			}
			for range 2 {
				tester.Advance(35 * time.Second)
				r.App.Notify()
				tester.Frame()
				r.workers.Wait()
			}
			if source.probes.Load() != 2 || r.App.Sidebar.Metrics != nil || r.hostActions(id).StopProcess != nil {
				t.Fatalf("continued monitoring after refusal: %d probes", source.probes.Load())
			}
			notice := i18n.In("zh-CN", "metrics_title") + ": " + i18n.In("zh-CN", "permission_required")
			if !tester.HasText(notice) || tester.HasText(i18n.In("zh-CN", "host_sampling_failed")) || !tester.HasText(i18n.In("zh-CN", "live_connected")) {
				t.Fatalf("expected a connected host with a permission notice: %q", tester.Texts())
			}
			source.deny = ""
			state.projectedConnected = false
			r.projectHosts(r.App.Data)
			r.App.Notify()
			tester.Frame()
			r.workers.Wait()
			r.App.Notify()
			tester.Frame()
			if state.view.MonitorUnavailable || state.info == nil || state.sample == nil || tester.HasText(notice) {
				t.Fatal("monitoring did not recover after reconnect")
			}
		})
	}
}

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
		tester := uitest.New(r.App.View, 1024, 720, 1, "", ui.TesterOptions{})
		defer tester.Close()

		r.App.Notify()
		tester.Frame()
		id := snap.Node.String()
		r.App.OpenHost(id)
		r.App.Notify()
		tester.Frame()
		r.workers.Wait()
		r.App.Notify()
		tester.Frame()
		r.workers.Wait()
		r.App.Notify()
		tester.Frame()
		first := probes.Load()
		if localDisable || !device.Available {
			if first != 0 {
				t.Fatalf("disabled desktop sent %d probes", first)
			}
		} else if first == 0 || !r.hosts[id].view.MonitorUnavailable || r.hostActions(id).MonitorDenied {
			t.Fatal("device-less host was not distinguished from denied access")
		}
		for range 3 {
			tester.Advance(35 * time.Second)
			r.App.Notify()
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

func TestSidebarMetricsPollWithoutWindowDeliveries(t *testing.T) {
	snap := protocol.DefaultSnapshot()
	snap.Node = protocol.NodeID{0x34}
	var reads atomic.Uint32
	source := newCapabilityTestNode(snap, func(req protocol.Request) link.Response {
		if req.Command.Kind == "read_host_metrics" {
			n := reads.Add(1)
			cpu := n * 1000
			return link.Response{Output: protocol.Output{Kind: "host_metrics", Data: protocol.HostMetricsSample{Node: snap.Node, SampledAtMs: uint64(n), CpuBasisPoints: &cpu}}}
		}
		return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeNotConfigured}}
	})
	r, _, _ := newWindowServicesFixture(t, source, nil)
	id := snap.Node.String()
	state := r.hosts[id]
	var view *ui.Context
	var deliveries atomic.Uint32
	visible := ui.NewSignal(true)
	tt := uitest.Fast(func(c *ui.Context) {
		view = c
		theme.Apply(c, "", theme.Light)
		ui.Show(visible, func() { r.mountWindow(c) })
		r.App.Sidebar.FooterHost = id
		r.projectSidebarMetrics(id, true)
		sidebar.Navigation(c, r.App.Sidebar)
		r.hostMetricsFrame(c, state, true, false)
	}, 320, 770, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	r.workers.Wait()
	tt.Frame()
	if !tt.HasText("10%") {
		t.Fatalf("initial metric not published: %q", tt.Texts())
	}
	r.delivery.mu.Lock()
	target := r.delivery.current
	apply := target.apply
	target.apply = func(feeds map[string]struct{}) { deliveries.Add(1); apply(feeds) }
	r.delivery.mu.Unlock()
	for _, want := range []string{"20%", "30%", "40%"} {
		start := len(tt.Remakes())
		tt.Advance(time.Second)
		r.workers.Wait()
		tt.Frame()
		if !tt.HasText(want) || deliveries.Load() != 0 {
			t.Fatalf("want %s without a window delivery, got %d deliveries: %q", want, deliveries.Load(), tt.Texts())
		}
		for _, rec := range tt.Remakes()[start:] {
			if rec.Remade() {
				t.Fatalf("metrics rebuilt another control: %+v", rec)
			}
		}
	}
	r.hostMetricsFrame(view, state, false, false)
	tt.Advance(3 * time.Second)
	r.workers.Wait()
	if reads.Load() != 4 || state.metricsTimer != nil || state.metricsPending {
		t.Fatalf("hidden footer continued polling: %d", reads.Load())
	}
	r.hostMetricsFrame(view, state, true, false)
	r.workers.Wait()
	tt.Frame()
	if state.metricsTimer == nil {
		t.Fatal("monitor did not resume")
	}
	visible.Set(false)
	tt.Frame()
	if state.metricsTimer != nil || state.metricsUI != nil || state.metricsDemand {
		t.Fatal("detached window retained its monitor")
	}
	tt.Advance(3 * time.Second)
	r.workers.Wait()
	if reads.Load() != 5 {
		t.Fatalf("detached monitor received %d samples", reads.Load())
	}
}
