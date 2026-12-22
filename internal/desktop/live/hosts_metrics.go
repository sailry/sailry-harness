package live

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/host"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Cancel both probes and reject results already queued for the previous monitor.
func (state *liveHost) cancelMonitorProbes() {
	if state.infoCancel != nil {
		state.infoCancel()
		state.infoCancel = nil
	}
	state.infoPending = false
	state.stopMetrics()
}

func (state *liveHost) stopMetrics() {
	state.metricsUI = nil
	if state.metricsTimer != nil {
		state.metricsTimer()
		state.metricsTimer = nil
	}
	if state.metricsCancel != nil {
		state.metricsCancel()
		state.metricsCancel = nil
	}
	state.metricsEpoch++
	state.metricsDemand, state.metricsPending = false, false
}

// A missing monitor or denied access applies to both probes until reconnect.
// Transient errors keep their normal retry and reporting paths.
func (state *liveHost) disableMonitorOnFault(err error) bool {
	code := faultCode(err)
	if code != protocol.ErrorCodeNotConfigured && code != protocol.ErrorCodePermissionDenied {
		return false
	}
	state.cancelMonitorProbes()
	state.view.MonitorUnavailable = true
	state.monitorDenied = code == protocol.ErrorCodePermissionDenied
	state.info, state.infoSnapTools, state.infoError = nil, nil, ""
	state.view.Detail, state.view.Runtime.Known = "host_unknown", false
	state.view.Runtime.Uptime, state.view.Runtime.NodeUptime = -1, -1
	state.view.Metrics, state.view.MetricsError = nil, ""
	state.sample, state.metrics, state.metricsError = nil, nil, ""
	return true
}

func (r *Runtime) hostMetricsFrame(c *ui.Context, state *liveHost, demand, detailed bool) {
	if state.owner == nil || !state.owner.controller.Connected() {
		state.view.Metrics = nil
		state.view.MetricsError = "Host is disconnected"
	}
	if !demand || state.owner == nil {
		if state.metricsDemand || state.metricsPending {
			state.stopMetrics()
		}
		return
	}
	if state.metricsUI != nil && state.metricsUI != c {
		state.stopMetrics()
	}
	if !state.metricsDemand || detailed && !state.metricsDetail {
		state.metricsNext = time.Time{}
		if state.metricsTimer != nil {
			state.metricsTimer()
			state.metricsTimer = nil
		}
	}
	state.metricsUI = c
	state.metricsDemand, state.metricsDetail = true, detailed
	r.pollMetrics(state)
}

// A monitor owns one pending command or one timer. Neither the polling
// deadline nor a successful sample needs a new application frame.
func (r *Runtime) pollMetrics(state *liveHost) {
	c := state.metricsUI
	if c == nil || !state.metricsDemand || state.metricsPending || state.metricsTimer != nil || state.view.MonitorUnavailable {
		return
	}
	if wait := state.metricsNext.Sub(c.Now()); wait > 0 {
		state.metricsTimer = c.After(wait, func() {
			state.metricsTimer = nil
			r.pollMetrics(state)
		})
		return
	}
	r.readHostMetrics(state, state.metricsDetail)
}

func (r *Runtime) readHostMetrics(state *liveHost, detailed bool) {
	if state.view.MonitorUnavailable || state.owner == nil || state.metricsPending {
		return
	}
	owner := state.owner
	ctx, cancel := context.WithCancel(owner.ctx)
	state.metricsCancel = cancel
	state.metricsPending = true
	epoch, window := state.metricsEpoch, state.metricsUI
	r.async(func() {
		defer cancel()
		output, err := owner.controller.Do(ctx, protocol.Command{Kind: "read_host_metrics", Data: protocol.CommandReadHostMetricsPayload{Detailed: detailed}})
		sample, ok := detail[protocol.HostMetricsSample](output.Data)
		if err == nil && (output.Kind != "host_metrics" || !ok || sample.Node != owner.controller.Target()) {
			err = errors.New("Host metrics response belongs to another Node")
		}
		apply := func(c *ui.Context) {
			if r.hosts[state.view.ID] != state || state.owner != owner || state.metricsEpoch != epoch {
				return
			}
			state.metricsPending, state.metricsCancel = false, nil
			state.metricsNext = c.Now().Add(time.Second)
			if window != nil {
				defer r.publishMetrics(state)
			}
			if state.disableMonitorOnFault(err) {
				return
			}
			if err != nil {
				state.view.Metrics = nil
				state.view.MetricsError = err.Error()
				if state.metricsError != err.Error() {
					kit.Error(c, i18n.T(c, "live_metrics_error"), err.Error())
				}
				state.metricsError = err.Error()
				return
			}
			if state.sample != nil && sample.SampledAtMs <= state.sample.SampledAtMs {
				return
			}
			state.sample = &sample
			metrics := hostMetrics(sample)
			metrics.Follow(state.metrics)
			state.metrics = metrics
			state.view.Metrics, state.view.MetricsError = metrics, ""
			state.metricsError = ""
		}
		if window == nil {
			r.enqueue(apply)
		} else if ctx.Err() == nil {
			window.Post(func() { apply(window) })
		}
	})
}

func (r *Runtime) publishMetrics(state *liveHost) {
	if state.view.MonitorUnavailable {
		// Losing access changes the monitor controls as well.
		r.App.Notify()
		return
	}
	id := state.view.ID
	if state.metricsDetail {
		r.App.RefreshHostMetrics(id)
	}
	if side := r.App.Sidebar; side.FooterHost == id && side.Metrics != nil {
		last := side.Metrics
		r.projectSidebarMetrics(id, true)
		if last != side.Metrics {
			side.RefreshMetrics()
		}
	}
	r.pollMetrics(state)
}

// hostMetrics is a Node's sample as the host page shows it: every value the
// Node sends, and none it does not.
func hostMetrics(sample protocol.HostMetricsSample) *host.Metrics {
	metrics := &host.Metrics{At: time.UnixMilli(int64(min(sample.SampledAtMs, uint64(math.MaxInt64)))), CPU: math.NaN(), ProcessCount: -1}
	if sample.CpuBasisPoints != nil {
		metrics.CPU = float64(*sample.CpuBasisPoints) / 100
	}
	for _, core := range sample.CoreBasisPoints {
		metrics.Cores = append(metrics.Cores, float64(core)/100)
	}
	if load := sample.Load; load != nil {
		metrics.Load = &[3]float64{float64(load.One) / 100, float64(load.Five) / 100, float64(load.Fifteen) / 100}
	}
	if memory := sample.Memory; memory != nil {
		available := min(memory.AvailableBytes, memory.TotalBytes)
		metrics.Memory = memory.TotalBytes
		metrics.MemoryUsed = memory.TotalBytes - available
		metrics.MemoryCached = available - min(memory.FreeBytes, available)
	}
	if swap := sample.Swap; swap != nil {
		metrics.Swap, metrics.SwapUsed = swap.TotalBytes, min(swap.UsedBytes, swap.TotalBytes)
	}
	if network := sample.Network; network != nil {
		metrics.Interval = time.Second
		metrics.Received, metrics.Transmitted = network.ReceivedBytesPerSec, network.TransmittedBytesPerSec
		metrics.ReceivedTotal, metrics.TransmittedTotal, metrics.Totals = network.ReceivedBytes, network.TransmittedBytes, true
	}
	for _, gpu := range sample.Gpus {
		row := host.GPU{ID: gpu.ID, Name: gpu.Name, Usage: math.NaN()}
		if gpu.UsageBasisPoints != nil {
			row.Usage = float64(*gpu.UsageBasisPoints) / 100
		}
		metrics.GPUs = append(metrics.GPUs, row)
	}
	for _, disk := range sample.Disks {
		row := host.Disk{Mount: disk.Mount, FileSystem: disk.FileSystem, Total: disk.TotalBytes, Available: disk.AvailableBytes}
		if disk.Io != nil {
			row.ReadBytes, row.Written = disk.Io.ReadBytesPerSec, disk.Io.WrittenBytesPerSec
		}
		metrics.Disks = append(metrics.Disks, row)
	}
	for _, process := range sample.Processes {
		row := host.Process{Name: process.Name, PID: process.Pid, Started: process.StartedAtSecs, CPU: math.NaN(), Memory: process.MemoryBytes}
		if process.CpuBasisPoints != nil {
			row.CPU = float64(*process.CpuBasisPoints) / 100
		}
		metrics.Processes = append(metrics.Processes, row)
	}
	// A sample without detail lists no process and counts none.
	if len(sample.Processes) > 0 || sample.ProcessCount > 0 {
		metrics.ProcessCount = int(min(sample.ProcessCount, uint64(math.MaxInt32)))
	}
	return metrics
}

func (r *Runtime) projectSidebarMetrics(id string, enabled bool) {
	if h := r.hosts[id]; !enabled || h != nil && h.view.MonitorUnavailable {
		r.App.Sidebar.Metrics = nil
		return
	}
	var cpuVal, memVal float64
	var hasCPU, hasMem bool
	if state := r.hosts[id]; state != nil && state.owner != nil && state.owner.controller.Connected() && state.view.MetricsError == "" && state.sample != nil {
		if state.sample.CpuBasisPoints != nil {
			cpuVal = float64(*state.sample.CpuBasisPoints) / 100
			hasCPU = true
		}
		if memory := state.sample.Memory; memory != nil {
			if percent, ok := host.Usage(memory.TotalBytes-min(memory.AvailableBytes, memory.TotalBytes), memory.TotalBytes); ok {
				memVal = percent
				hasMem = true
			}
		}
	}
	if cur := r.App.Sidebar.Metrics; cur != nil &&
		(cur.CPU != nil) == hasCPU && (!hasCPU || *cur.CPU == cpuVal) &&
		(cur.Memory != nil) == hasMem && (!hasMem || *cur.Memory == memVal) {
		return
	}
	display := &sidebar.Metrics{}
	if hasCPU {
		cpu := cpuVal
		display.CPU = &cpu
	}
	if hasMem {
		mem := memVal
		display.Memory = &mem
	}
	r.App.Sidebar.Metrics = display
}
