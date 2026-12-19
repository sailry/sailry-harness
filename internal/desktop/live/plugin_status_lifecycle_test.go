//go:build !mygo1

package live

import "testing"

func TestHiddenPluginStatusLifetime(t *testing.T) {
	cancelled := 0
	cancel := func() { cancelled++ }
	pending := &pluginStatusPending{active: true}
	r := &Runtime{pluginStatus: map[string]*pluginStatusFeed{
		"idle":    {cancel: cancel},
		"pending": {cancel: cancel, pending: map[string]*pluginStatusPending{"button": pending}},
		"popover": {cancel: cancel, open: map[string]bool{"detail": true}},
		"visible": {cancel: cancel, seen: true},
	}}
	r.pluginStatusAfterFrame()
	if cancelled != 3 || r.pluginStatus["idle"] != nil || len(r.pluginStatus) != 3 || r.pluginStatus["visible"].cancel == nil {
		t.Fatal("expected only visible status to keep watching and idle status to be discarded")
	}
	if r.pluginStatus["pending"].pending["button"] != pending || !r.pluginStatus["popover"].open["detail"] {
		t.Fatal("lost request identity or open popover on switch")
	}
	clear(r.pluginStatus["pending"].pending)
	clear(r.pluginStatus["popover"].open)
	r.pluginStatusAfterFrame()
	if cancelled != 4 || len(r.pluginStatus) != 0 {
		t.Fatal("settled and unmounted status retained")
	}
}
