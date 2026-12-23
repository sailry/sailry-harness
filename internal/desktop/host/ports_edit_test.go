package host

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestPortEditUsesReplacementAndKeepsFailedDraft(t *testing.T) {
	previous := Port{Remote: 8080, Local: 18080, Listening: true}
	host := &Host{Ports: []Port{previous}}
	state := &State{}
	state.editPort(&previous)
	state.ports.remote.Set("8081")
	var complete func(bool)
	replacements := 0
	actions := Actions{
		CreatePort: func(string, string, func(bool)) { t.Error("editing created a separate forward") },
		ClosePort:  func(Port) { t.Error("editing deleted the old forward before replacement") },
		ReplacePort: func(old Port, remote, local string, completed func(bool)) {
			if old != previous || remote != "8081" || local != "18080" {
				t.Errorf("replacement source or draft changed: %+v, %s, %s", old, remote, local)
			}
			replacements++
			complete = completed
		},
	}
	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, i18n.New())
		theme.Apply(c, "", theme.Light)
		Page(c, state, host, actions)
	}, 600, 400, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tester.Close)
	defer uitest.CheckSignals(t, tester)
	tester.Frame()
	tester.Frame()
	if err := tester.Click(i18n.In("en", "settings_save")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if replacements != 1 || !state.ports.pending.Peek() || complete == nil {
		t.Fatal("save did not start one replacement")
	}
	host.Metrics = &Metrics{CPU: 2.5, ProcessCount: 1}
	state.Refresh()
	tester.Frame()
	if replacements != 1 || !state.portOpen.Peek() || !state.ports.pending.Peek() {
		t.Fatal("a host refresh interrupted or resubmitted the pending edit")
	}
	complete(false)
	tester.Frame()
	if !state.portOpen.Peek() || state.ports.pending.Peek() || state.ports.remote.Peek() != "8081" || state.ports.local.Peek() != "18080" || len(host.Ports) != 1 || host.Ports[0] != previous {
		t.Fatal("failed replacement lost the original mapping or draft")
	}
	if err := tester.Click(i18n.In("en", "settings_save")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	complete(true)
	tester.Frame()
	if replacements != 2 || state.portOpen.Peek() || state.ports.pending.Peek() {
		t.Fatal("successful replacement did not close the retained draft")
	}
}
