package host

import (
	"strings"
	"testing"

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
