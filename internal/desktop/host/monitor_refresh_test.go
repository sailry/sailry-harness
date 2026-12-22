package host

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestMonitorKeepsCoresAndVolumePressAcrossSamples(t *testing.T) {
	m := &Metrics{CPU: 10, Cores: make([]float64, 64), Load: &[3]float64{2, 3, 4}, Disks: []Disk{{Mount: "/", Total: 1024}, {Mount: "/work", Total: 2048, Available: 512}}}
	s, h := &State{}, &Host{ID: "studio", Name: "studio", Live: true, Metrics: m}
	s.init()
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() { monitor(c, s, h, Actions{}) })
	}, 1250, 2400, "en")
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	tile, ok := tt.AccessByRole(ui.RoleButton, "/work")
	if !ok {
		t.Fatal("missing data volume")
	}
	p := tile.Bounds.Center()
	tt.Press(p, 0)
	tt.Frame()
	before := len(tt.Remakes())
	for n := 1; n <= 4; n++ {
		m.Cores[63] = float64(n * 20)
		m.CPU = float64(n * 15)
		m.Load[1] += 1
		m.Disks[1].Available += 128
		m.Disks[1].ReadBytes += 1024
		s.Refresh()
		tt.Frame()
	}
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && strings.Contains(r.At, "/host/monitor.go:") && r.Made >= 64 {
			t.Errorf("sample rebuilt %d nodes at %s", r.Made, r.At)
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleProgress, i18n.In("en", "host_core", "index", 64, "value", Percent(80))); !ok {
		t.Error("stale core usage")
	}
	if !tt.HasText("60.0") || !tt.HasText("50%") {
		t.Error("stale CPU or storage usage")
	}
	tt.Release(p)
	tt.Frame()
	if got := s.disk.Peek(); got != "/work" {
		t.Errorf("sample interrupted volume selection: %q", got)
	}
	m.Disks = m.Disks[:1]
	m.Cores = m.Cores[:2]
	m.Load = nil
	s.Refresh()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "/work"); ok {
		t.Error("removed volume still shown")
	}
}

func TestHostRefreshRetainsUnchangedMonitorAndSummary(t *testing.T) {
	for _, summary := range []bool{false, true} {
		name := "monitor"
		if summary {
			name = "summary"
		}
		t.Run(name, func(t *testing.T) {
			s, h := &State{}, &Host{ID: "studio", Name: "studio", Live: true}
			s.init()
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				i18n.Bind(c, nil)
				if summary {
					MetricsPanel(c, s, h)
				} else {
					ui.Dynamic(func() { monitor(c, s, h, Actions{}) })
				}
			}, 1250, 2300, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			check := func(stage string) {
				t.Helper()
				tt.Frame()
				tt.Frame()
				start := len(tt.Remakes())
				for range 4 {
					if m := h.Metrics; m != nil {
						next := *m
						h.Metrics = &next
					}
					s.Refresh()
					tt.Frame()
				}
				sites := make(map[string]int)
				for _, r := range tt.Remakes()[start:] {
					if r.Remade() && r.Inside == "" && r.Made+r.Retired+r.Exiting > 0 {
						sites[r.At] += r.Made
					}
				}
				if len(sites) > 0 {
					t.Errorf("%s: unchanged samples rebuilt %v", stage, sites)
				}
			}
			check("pending")
			h.MetricsError = "unavailable"
			s.Refresh()
			check("error")
			h.MetricsError = ""
			h.Metrics = &Metrics{
				CPU: math.NaN(), Cores: []float64{10}, Load: &[3]float64{1, 2, 3}, ProcessCount: 40,
				GPUs:      []GPU{{ID: "gpu", Name: "GPU 1", Usage: math.NaN()}},
				Disks:     []Disk{{Mount: "/scratch", Total: 8192, Available: 4096}},
				Processes: []Process{{Name: "worker", PID: 1, CPU: math.NaN()}},
			}
			s.Refresh()
			check("sample")
			m := h.Metrics
			m.CPU, m.GPUs[0].Usage = 24, 36
			m.Memory, m.MemoryUsed = 8192, 2048
			m.Interval, m.Received = time.Second, 1024
			m.Disks[0].Available, m.Disks[0].Written = 1024, 4096
			m.Processes[0].Name = "task"
			s.Refresh()
			check("changed")
			if !tt.HasText(i18n.In("en", "metrics_rate", "value", Bytes(1024))) || !tt.HasText("24.0%") {
				t.Fatalf("stale sample: %q", tt.Texts())
			}
			if summary {
				if !tt.HasText("task") || !tt.HasText("87.5%") {
					t.Fatalf("stale summary: %q", tt.Texts())
				}
			} else if !tt.HasText("36.0") || !tt.HasText("25%") || !tt.HasText(i18n.In("en", "metrics_rate", "value", Bytes(4096))) {
				t.Fatalf("stale monitor: %q", tt.Texts())
			}
			start := len(tt.Remakes())
			h.Metrics.Received *= 2
			s.Refresh()
			tt.Frame()
			if !tt.HasText(i18n.In("en", "metrics_rate", "value", Bytes(2048))) {
				t.Fatalf("network rate did not follow the sample: %q", tt.Texts())
			}
			for _, r := range tt.Remakes()[start:] {
				if r.Remade() && r.Inside == "" && r.Made+r.Retired+r.Exiting > 0 {
					t.Fatalf("rate change rebuilt %d nodes at %s", r.Made, r.At)
				}
			}
			h.Metrics.Disks, h.Metrics.GPUs, h.Metrics.Processes = nil, nil, nil
			s.Refresh()
			check("devices and processes removed")
			if !tt.HasText(i18n.In("en", "metrics_no_disks")) || tt.HasText("task") {
				t.Fatalf("stale devices or processes: %q", tt.Texts())
			}
		})
	}
}
