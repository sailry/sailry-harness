// Package controls renders the speech module's composer contributions.
package controls

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func DictationControl() composer.EndControl {
	return composer.EndControl{ID: composer.DictationID, Render: dictation}
}

func VoiceChatControl() composer.EndControl {
	return composer.EndControl{ID: composer.VoiceChatID, Render: voiceControls, Caption: voiceCaption}
}

func voiceControls(c *ui.Context, d composer.ControlContext) {
	if !d.ChatActive && !d.CanChat {
		return
	}
	button := func(key string, icon *ui.SVG, label string, cmd composer.DictationCommand) {
		kit.IconButton(c, icon, label, 32, cmd == composer.StopVoiceChat).Key(key).
			Style(style.Radius(16)).OnClick(func() { d.Dictate(cmd) })
	}
	if !d.ChatActive {
		button("voice-chat", icons.Volume, i18n.T(c, "voice_chat_start"), composer.StartVoiceChat)
		return
	}
	switch d.Phase {
	case composer.Recording:
		button("voice-submit", icons.ArrowUp, i18n.T(c, "voice_chat_submit"), composer.SubmitVoiceChat)
	case composer.Transcribing:
		button("voice-interrupt", icons.Pause, i18n.T(c, "voice_chat_interrupt"), composer.InterruptVoiceChat)
	}
	button("voice-stop", icons.Square, i18n.T(c, "voice_chat_stop"), composer.StopVoiceChat)
}

func dictation(c *ui.Context, d composer.ControlContext) {
	if d.ChatActive {
		return
	}
	label := [...]string{"dictation_start", "dictation_preparing", "dictation_finish", "dictation_transcribing"}[d.Phase]
	hint := i18n.T(c, label)
	if d.Phase == composer.PreparingSpeech && d.Preparation != "" {
		hint = d.Preparation
	}
	recording := d.Phase == composer.Recording
	b := kit.Ghost(c, hint, recording).Key("dictation").Style(style.Size(32), style.Radius(16)).
		Disabled(d.Readonly).AccessSelected(recording)
	kit.Tooltip(c, b, hint)
	b.Children(func() {
		switch d.Phase {
		case composer.Idle:
			ui.Icon(icons.Microphone).Style(style.FontSize(16))
		case composer.Recording:
			waveform(c, d)
		default:
			kit.Busy(c)
		}
	}).OnClick(func() {
		switch d.Phase {
		case composer.Idle:
			d.Dictate(composer.StartDictation)
		case composer.Recording:
			d.Dictate(composer.FinishDictation)
		default:
			d.Dictate(composer.CancelDictation)
		}
	})
}

// waveform is four bars 2 wide, 1.5 apart, 3 to 12 high by the last levels,
// oldest first. Custom drawing: a meter of live levels, which MyGo has no
// widget for.
func waveform(c *ui.Context, d composer.ControlContext) {
	bars := d.Levels
	ink := theme.Of(c).Foreground
	box := ui.Box().Key("waveform").Style(style.Size(16)).PassThrough(true).Draw(func(pt *ui.Painter, r ui.Rect) {
		x := r.X + (r.W-(4*2+3*1.5))/2
		for _, l := range bars {
			h := 3 + min(max(l, 0), 1)*9
			pt.Fill(ui.Rect{X: x, Y: r.Y + (r.H-h)/2, W: 2, H: h}, ink, 1)
			x += 3.5
		}
	})
	if d.ObserveLevels != nil {
		ui.Watch(d.ObserveLevels, func(next, _ [4]float32) {
			bars = next
			box.Repaint()
		})
	}
}

func voiceCaption(c *ui.Context, d composer.ControlContext) {
	if !d.ChatActive {
		return
	}
	ui.Row().Key("voice-status").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
		if d.Phase == composer.Recording {
			waveform(c, d)
		} else {
			kit.Busy(c)
		}
		ui.Text(i18n.T(c, d.ChatStatus)).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground), style.NoShrink(true))
		if d.ChatCaption != "" {
			ui.Text(d.ChatCaption).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
		}
	})
}
