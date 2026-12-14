package shell_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/localmodels/features"
	speech "github.com/sailry/sailry-harness/modules/speech/desktop"
)

func TestComposerEndControlAssembly(t *testing.T) {
	window := func(a shell.Assembly) (*composer.Context, bool) {
		app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, a)
		ctx := &composer.Context{}
		app.BindComposerControls(ctx)
		return ctx, app.Settings.HasSection(settings.Dictation)
	}
	var a shell.Assembly
	if c, mic := window(a); len(c.EndControls) != 0 || mic {
		t.Fatal("empty assembly exposed voice input")
	}
	speech.Register(&a)
	if !features.Capture {
		if c, mic := window(a); len(c.EndControls) != 0 || mic {
			t.Fatal("disabled speech installed controls")
		}
		return
	}
	prev, mic := window(a)
	if !mic {
		t.Fatal("missing device settings")
	}
	a.SetComposerEndControl(composer.EndControl{ID: composer.VoiceChatID})
	called := false
	a.SetComposerEndControl(composer.EndControl{ID: composer.DictationID, Render: func(*ui.Context, composer.ControlContext) { called = true }})
	next, _ := window(a)
	if len(prev.EndControls) != 2 || prev.EndControls[0].ID != composer.VoiceChatID || len(next.EndControls) != 1 || next.EndControls[0].ID != composer.DictationID {
		t.Fatal("registration leaked between windows")
	}
	next.EndControls[0].Render(nil, composer.ControlContext{})
	if !called {
		t.Fatal("replacement not mounted")
	}

	a.SetComposerEndControl(composer.EndControl{ID: composer.DictationID})
	if c, mic := window(a); len(c.EndControls) != 0 || mic {
		t.Fatal("device settings remained after removal")
	}
	a.SetComposerEndControl(composer.EndControl{ID: composer.VoiceChatID, Restore: true})
	if c, mic := window(a); len(c.EndControls) != 1 || !mic || c.EndControls[0].Caption == nil {
		t.Fatal("voice control not restored")
	}
}
