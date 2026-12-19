//go:build mygo1

package composer

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type dictationActions struct {
	discussionActions
	finished int
}

func (a *dictationActions) Dictate(d *Dictation, cmd DictationCommand) {
	if cmd == FinishDictation {
		d.Phase = Transcribing
		a.finished++
	}
}

func TestDictationPreviewNotSent(t *testing.T) {
	state, ctx := fixedModelFixture()
	actions := &dictationActions{}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		kit.SetPreferences(c, kit.Preferences{})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { View(c, state, ctx, actions) })
	}, 760, 680, "en")
	tt.Frame()
	tt.Frame()
	if err := tt.Click(i18n.In("en", "composer")); err != nil {
		t.Fatal(err)
	}
	tt.Type("preview")
	state.Dictation.Phase = Recording
	state.Refresh(RunPart)
	tt.Frame()
	for _, key := range []ui.Key{ui.KeyTab, ui.KeyEnter, ui.KeyEnter} {
		tt.Key(0, key)
		tt.Frame()
	}
	if state.Draft != "preview" || len(actions.sent) != 0 || actions.finished != 1 {
		t.Fatalf("draft %q, sent %d, finished %d", state.Draft, len(actions.sent), actions.finished)
	}
	state.Dictation.Phase = Idle
	state.Refresh(RunPart)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(actions.sent) != 1 {
		t.Fatalf("sent %d after transcription", len(actions.sent))
	}
}
