package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/host"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestHostUpdateDialog(t *testing.T) {
	r := &Runtime{App: shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})}
	state := &liveHost{view: &host.Host{ID: "local", Name: "Local", Local: true, Update: &host.Update{Phase: host.Staged}}, update: &hostUpdate{}}
	r.hosts = map[string]*liveHost{state.view.ID: state}
	tt := packageDialogTester(t, r, func(c *ui.Context) { r.hostUpdateFrame(c, state) })
	r.advanceHostUpdate(state.view.ID, *state.view.Update)
	tt.Frame()
	click := func(key string) {
		t.Helper()
		if err := tt.Click(i18n.In("en", key)); err != nil {
			t.Fatalf("%s: %v, %q", key, err, tt.Texts())
		}
		tt.Frame()
	}
	if !tt.HasText(i18n.In("en", "host_update_restart")) || state.update.draft.Port != "22" {
		t.Fatalf("missing credentials form: %q", tt.Texts())
	}
	click("ssh_private_key")
	if state.update.draft.Method != settings.ByPrivateKey || !tt.HasText(i18n.In("en", "ssh_passphrase")) {
		t.Fatalf("authentication fields did not change: %q", tt.Texts())
	}
	confirmed := 0
	op := &sshInstallation{active: true, trusting: true, state: state, expected: &state.node, stage: "detecting"}
	op.prompt = &settings.HostTrust{Host: "example.org", Algorithm: "test", Fingerprint: "example", Confirm: func() { confirmed++; op.trusting = false }}
	r.enqueue(func(*ui.Context) { state.install, r.App.Settings.HostTrust = op, op.prompt })
	tt.Frame()
	click("ssh_trust")
	if confirmed != 1 || r.App.Settings.HostTrust != nil {
		t.Fatal("trust answer was not applied once")
	}
	r.enqueue(func(*ui.Context) { op.stage = "installing" })
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleProgress, i18n.In("en", sshProgressKey(op.stage))); !ok {
		t.Fatalf("missing progress: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.update.form || op.active || state.view.Update.Phase != host.Staged {
		t.Fatal("Escape left the update running")
	}
}
