package crychic

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

func TestConnectionAndShortcutLabels(t *testing.T) {
	state := ui.NewSignal(Online)
	mounts := 0
	tt := ui.NewTester(func() {
		mounts++
		c := ui.Current()
		i18n.Bind(c, nil)
		ui.Column().Children(func() {
			ConnectionStatus(c, state.Get)
			KeyCap(c, "Ctrl+K", true)
		})
	}, 360, 160)
	t.Cleanup(tt.Close)
	for _, language := range []string{"en", "zh-CN"} {
		tt.SetLocale(language)
		for i, key := range []string{"live_connected", "connection_connecting", "connections_offline"} {
			state.Set(Connection(i))
			tt.Frame()
			want := i18n.In(language, key)
			if _, ok := tt.AccessByRole(ui.RoleStatus, want); !ok || !tt.HasExactText(want) || !tt.HasExactText("Ctrl+K") {
				t.Fatalf("expected %q and shortcut, got %v", want, tt.Texts())
			}
		}
	}
	if mounts != 1 || len(tt.Untracked()) != 0 || len(tt.OwnedWrites()) != 0 {
		t.Fatalf("mounts=%d untracked=%v writes=%v", mounts, tt.Untracked(), tt.OwnedWrites())
	}
}

func TestConnectionStatusRetainsPulse(t *testing.T) {
	tick := ui.NewSignal(0)
	state := Reconnecting
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, nil)
		ConnectionStatus(c, func() Connection { tick.Get(); return state })
	}, 300, 60)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	start := len(tt.Remakes())
	for i := range 4 {
		tick.Set(i + 1)
		tt.Frame()
	}
	for _, r := range tt.Remakes()[start:] {
		if r.Remade() && r.Retired > 0 {
			t.Fatalf("unchanged connection restarted the pulse: %+v", r)
		}
	}
	state = Online
	tick.Set(5)
	tt.Frame()
	if !tt.HasExactText(i18n.In("en", "live_connected")) {
		t.Fatalf("status: %v", tt.Texts())
	}
}
