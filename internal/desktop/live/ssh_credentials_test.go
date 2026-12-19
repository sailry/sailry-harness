package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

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
