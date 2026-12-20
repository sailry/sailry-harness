package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestSSHCredentialFieldsFollowDraft(t *testing.T) {
	r := &Runtime{App: shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}), Preferences: preferences.Open(t.TempDir() + "/preferences.json")}
	draft := settings.ConnectionDraft{Method: settings.ByPassword}
	tt := packageDialogTester(t, r, func(c *ui.Context) {
		ui.Column().Children(func() { r.sshCredentialFields(c, &draft, nil) })
	})
	tt.Frame()
	r.enqueue(func(*ui.Context) {
		draft.Method, draft.Host, draft.Key = settings.ByKeyFile, "host.invalid", "chosen-path"
		r.App.Notify()
	})
	tt.Frame()
	seen := map[string]bool{}
	for _, field := range tt.AccessAll() {
		if field.Role == ui.RoleTextField {
			seen[field.Value] = true
		}
	}
	if !seen[draft.Host] || !seen[draft.Key] || len(tt.OwnedWrites()) != 0 {
		t.Fatalf("updated host=%t path=%t writes=%v", seen[draft.Host], seen[draft.Key], tt.OwnedWrites())
	}
}

func TestSSHCredentialPickerRespectsDraft(t *testing.T) {
	r := &Runtime{}
	var reply func(string)
	r.pickKeyFile = func(done func(string)) { reply = done }
	draft := settings.ConnectionDraft{Method: settings.ByKeyFile}
	for _, edit := range []bool{true, false} {
		r.pickSSHCredential(nil, &draft)
		if edit {
			draft.Key = "edited"
		}
		reply("chosen")
		if draft.Key == "chosen" {
			t.Fatal("picker modified the draft outside the UI queue")
		}
		drainPackageQueue(r, nil)
		if edit && draft.Key != "edited" || !edit && draft.Key != "chosen" {
			t.Fatalf("edit=%v, got %q", edit, draft.Key)
		}
	}
}
