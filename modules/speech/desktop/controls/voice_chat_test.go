//go:build !sailry_no_speech

package controls

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type voiceChatFixture struct {
	composer.Actions
	sent []composer.Message
	last composer.DictationCommand
}

func (v *voiceChatFixture) Send(m composer.Message) { v.sent = append(v.sent, m) }
func (*voiceChatFixture) VoiceChatAvailable() bool  { return true }
func (v *voiceChatFixture) Dictate(d *composer.Dictation, cmd composer.DictationCommand) {
	v.last = cmd
	switch cmd {
	case composer.StartVoiceChat, composer.InterruptVoiceChat:
		*d = composer.Dictation{Phase: composer.Recording, Chat: &composer.VoiceChat{Status: "voice_chat_listening"}}
	case composer.SubmitVoiceChat:
		*d = composer.Dictation{Phase: composer.Transcribing, Chat: &composer.VoiceChat{Status: "voice_chat_speaking", Caption: "Live answer"}}
	case composer.StartDictation:
		*d = composer.Dictation{Phase: composer.Recording, Levels: []float32{0, .25, .75, 1}}
	case composer.FinishDictation:
		*d = composer.Dictation{Phase: composer.Transcribing}
	case composer.StopVoiceChat, composer.CancelDictation:
		*d = composer.Dictation{}
	}
}

func TestVoiceChatControls(t *testing.T) {
	for _, lang := range []string{"en", "zh-CN"} {
		t.Run(lang, func(t *testing.T) {
			state, ctx := composer.New("lead"), &composer.Context{HideExecutionLocation: true, Models: []composer.Model{{ID: "lead", Name: "Lead model", Provider: "Fixture"}}}
			ctx.EndControls = []composer.EndControl{VoiceChatControl(), DictationControl()}
			state.Draft = "unchanged draft"
			actions := &voiceChatFixture{}
			mounts := 0
			tt := uitest.New(func(c *ui.Context) {
				mounts++
				theme.Apply(c, "", theme.Dark)
				kit.SetPreferences(c, kit.Preferences{})
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { composer.View(c, state, ctx, actions) })
			}, 520, 420, 1, lang, uitest.Quiet)
			t.Cleanup(tt.Close)
			tt.Frame()
			click := func(key string, cmd composer.DictationCommand) {
				t.Helper()
				tt.Frame()
				if err := tt.Click(i18n.In(lang, key)); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if actions.last != cmd || state.Draft != "unchanged draft" || len(actions.sent) != 0 {
					t.Fatalf("unexpected voice action %+v", actions)
				}
			}
			button := func(key string, want bool) {
				t.Helper()
				tt.Frame()
				if _, found := tt.AccessByRole(ui.RoleButton, i18n.In(lang, key)); found != want {
					t.Fatalf("%s presence = %v, want %v", key, found, want)
				}
			}
			button("dictation_start", true)
			click("voice_chat_start", composer.StartVoiceChat)
			button("dictation_start", false)
			button("dictation_finish", false)
			click("voice_chat_submit", composer.SubmitVoiceChat)
			if !tt.HasText("Live answer") {
				t.Fatal("missing live caption")
			}
			click("voice_chat_interrupt", composer.InterruptVoiceChat)
			if tt.HasText("Live answer") {
				t.Fatal("interrupted voice caption still visible")
			}
			click("voice_chat_stop", composer.StopVoiceChat)
			click("dictation_start", composer.StartDictation)
			button("dictation_finish", true)
			finish, _ := tt.AccessByRole(ui.RoleButton, i18n.In(lang, "dictation_finish"))
			at := finish.Bounds.Center()
			tt.Press(at, 0)
			tt.Frame()
			first := tt.Image()
			before := len(tt.Remakes())
			for i := range 12 {
				state.Dictation.Levels = append(state.Dictation.Levels, float32(i%2))
				state.Refresh(composer.VoiceLevelsPart)
				tt.Frame()
			}
			last := tt.Image()
			changed := false
			for y := int(at.Y) - 8; y < int(at.Y)+8; y++ {
				i := first.PixOffset(int(at.X)-8, y)
				changed = changed || !bytes.Equal(first.Pix[i:i+64], last.Pix[i:i+64])
			}
			if !changed {
				t.Fatalf("new levels did not repaint the waveform at %v", at)
			}
			for _, r := range tt.Remakes()[before:] {
				if r.Remade() {
					t.Fatalf("audio samples rebuilt controls: %+v", r)
				}
			}
			// A queued feed update can arrive between the pointer events, too.
			state.Refresh(composer.RunPart, composer.ToolbarPart, composer.NoticePart)
			tt.Frame()
			tt.Release(at)
			tt.Frame()
			if actions.last != composer.FinishDictation {
				t.Fatal("lost finish press during level or toolbar changes")
			}
			click("dictation_transcribing", composer.CancelDictation)
			state.Dictation = composer.Dictation{Phase: composer.Recording}
			state.Refresh(composer.RunPart)
			button("dictation_finish", true)
			button("voice_chat_start", false)
			state.Dictation = composer.Dictation{}
			ctx.EndControls = []composer.EndControl{DictationControl()}
			state.Refresh(composer.RunPart, composer.ToolbarPart)
			button("dictation_start", true)
			button("voice_chat_start", false)
			ctx.EndControls = []composer.EndControl{{
				ID:     composer.DictationID,
				Render: func(*ui.Context, composer.ControlContext) { ui.Text("Replacement") },
			}}
			state.Refresh(composer.ToolbarPart)
			button("dictation_start", false)
			if !tt.HasText("Replacement") {
				t.Fatal("same-ID control replacement did not render")
			}
			ctx.EndControls = []composer.EndControl{VoiceChatControl()}
			state.Refresh(composer.ToolbarPart)
			button("dictation_start", false)
			button("voice_chat_start", true)
			ctx.EndControls = nil
			state.Refresh(composer.ToolbarPart)
			button("dictation_start", false)
			button("voice_chat_start", false)
			if mounts != 1 {
				t.Fatalf("voice controls remounted the window: %d mounts", mounts)
			}
		})
	}
}
