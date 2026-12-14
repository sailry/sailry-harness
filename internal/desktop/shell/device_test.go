package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/host"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestDeviceAssembly(t *testing.T) {
	assembly := Assembly{EnableProjects: true, DisableDeviceManagement: true, SSHHostInstall: true, SettingsPages: []settings.NativePage{{Section: settings.Connections}}}
	a := NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{{ID: "remote", Name: "Build node"}}}}, assembly)
	if a.DeviceManagementEnabled() || !a.Settings.HideDeviceMetrics || !a.RemoteHostsEnabled() || !a.SSHHostInstallEnabled() || !a.Settings.HasNativePage(settings.Connections) {
		t.Fatal("device policy changed unrelated host controls")
	}
	a.SetHosts(map[string]*host.Host{"remote": {ID: "remote", Name: "Build node", Live: true, Activity: []host.Activity{{Session: "task", Title: "Running task"}}}})
	a.OpenHost("remote")
	tt := ui.NewTesterWith(a.View, 1280, 820, opaque)
	tt.SetLocale("en")
	tt.Frame()
	if a.Page != HostPage || !tt.HasText("Running task") || !tt.HasText(i18n.In("en", "port_title")) {
		t.Fatalf("host actions unavailable: %q", tt.Texts())
	}
	if a.hasDetails() || a.togglePageDetails() || a.Metrics || !a.hostActions().HideDeviceMetrics || tt.HasText(i18n.In("en", "host_utilization")) || tt.HasText(i18n.In("en", "host_uptime")) {
		t.Fatal("device controls shown without a device manager")
	}
}
