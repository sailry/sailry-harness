package settings

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestUpdateProgressPreservesCancelAndNotes(t *testing.T) {
	m := NewModel(preview.SettingsData())
	m.Live = true
	m.UpdateActions = &UpdateActions{Cancel: func() { t.Error("old action called") }}
	m.Updater = Updater{State: UpdateDownloading, Total: 100, Version: "1.2", Notes: "## Highlights"}
	tt := ui.NewTester(func() { i18n.Bind(ui.Current(), i18n.New()); updates(ui.Current(), m) }, 900, 640)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	b, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "settings_cancel"))
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.Press(b.Bounds.Center(), 0)
	tt.Frame()
	start := len(tt.Remakes())
	calls := 0
	m.UpdateActions = &UpdateActions{Cancel: func() { calls++ }}
	for i := range 6 {
		m.Updater.Copied = int64(10 * i)
		m.Refresh()
		tt.Frame()
	}
	if !strings.Contains(strings.Join(tt.Texts(), " "), "50%") || !tt.HasText("Highlights") {
		t.Fatalf("lost progress or release notes: %q", tt.Texts())
	}
	for _, r := range tt.Remakes()[start:] {
		if r.Remade() && (r.Made > 0 || r.Retired > 0 || r.Exiting > 0) {
			t.Errorf("progress replaced nodes: %+v", r)
		}
	}
	// Changing the channel's value and the mirrors only affects their own
	// rows. In particular neither replaces the pressed download action.
	m.Channel = 1
	m.UpdateActions.MirrorHosts = []string{"cdn.example.invalid"}
	m.Refresh()
	tt.Frame()
	m.UpdateActions.MirrorHosts = nil
	m.Refresh()
	tt.Frame()
	tt.Release(b.Bounds.Center())
	tt.Frame()
	if calls != 1 {
		t.Fatalf("cancel called %d times", calls)
	}
}
