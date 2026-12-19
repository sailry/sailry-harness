//go:build mygo1

package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestRemoteHostsAssembly(t *testing.T) {
	assembly := Assembly{EnableProjects: true, SSHHostInstall: true, SettingsPages: []settings.NativePage{{Section: settings.Connections}, {Section: settings.Providers}}}
	for _, disabled := range []bool{true, false} {
		assembly.DisableRemoteHosts = disabled
		a := NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly)
		a.Navigate(ConversationPage)
		var listed bool
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			for _, group := range a.catalog(c, "") {
				for _, item := range group.Choices {
					if item.ID == "hosts" {
						listed = true
					}
				}
			}
			if disabled && len(a.catalog(c, "hosts")) != 0 {
				t.Error("host search still accessible")
			}
		}, 1000, 700, opaque)
		t.Cleanup(tt.Close)
		tt.Frame()
		if listed == disabled {
			t.Errorf("host folder visible=%v for DisableRemoteHosts=%v", listed, disabled)
		}
		a.Navigate(HostPage)
		if (a.Page == HostPage) == disabled || a.SSHHostInstallEnabled() == disabled || a.Settings.HasNativePage(settings.Connections) == disabled || a.Sidebar.HideHosts != disabled || a.Settings.HideHosts != disabled {
			t.Fatalf("incorrect host controls for DisableRemoteHosts=%v", disabled)
		}
		if !a.Settings.HasNativePage(settings.Providers) || !a.hasPage(ConversationPage) {
			t.Fatal("local pages missing")
		}
	}
}
