//go:build !mygo1

// Package controls renders the speech module's composer contributions.
package controls

import (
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
	if d.ChatActive {
		if d.Phase == composer.Recording {
			kit.IconButton(c.Key("voice-submit"), icons.ArrowUp, i18n.T(c, "voice_chat_submit"), 32, false).Radius(16).OnClick(func() { d.Dictate(composer.SubmitVoiceChat) })
		} else if d.Phase == composer.Transcribing {
			kit.IconButton(c.Key("voice-interrupt"), icons.Pause, i18n.T(c, "voice_chat_interrupt"), 32, false).Radius(16).OnClick(func() { d.Dictate(composer.InterruptVoiceChat) })
		}
		kit.IconButton(c.Key("voice-stop"), icons.Square, i18n.T(c, "voice_chat_stop"), 32, true).Radius(16).OnClick(func() { d.Dictate(composer.StopVoiceChat) })
		return
	}

	kit.IconButton(c.Key("voice-chat"), icons.Volume, i18n.T(c, "voice_chat_start"), 32, false).Radius(16).OnClick(func() { d.Dictate(composer.StartVoiceChat) })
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
	b := kit.GhostLook(c, ui.ButtonBase(c.Key("dictation")), d.Phase == composer.Recording).Label(hint).
		Tooltip(hint).Size(32, 32).Radius(16).Disabled(d.Readonly).AccessSelected(d.Phase == composer.Recording)
	b.Children(func() {
		switch d.Phase {
		case composer.Idle:
			ui.Icon(c, icons.Microphone).FontSize(16)
		case composer.Recording:
			waveform(c, d.Levels)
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
func waveform(c *ui.Context, bars [4]float32) {
	p := theme.Of(c)
	ui.Box(c.Key("waveform")).Size(16, 16).PassThrough().Draw(func(pt *ui.Painter, r ui.Rect) {
		x := r.X + (r.W-(4*2+3*1.5))/2
		for _, l := range bars {
			h := 3 + min(max(l, 0), 1)*9
			pt.Fill(ui.Rect{X: x, Y: r.Y + (r.H-h)/2, W: 2, H: h}, p.Foreground, 1)
			x += 3.5
		}
	})
}

func voiceCaption(c *ui.Context, d composer.ControlContext) {
	if !d.ChatActive {
		return
	}
	p := theme.Of(c)
	ui.Row(c.Key("voice-status")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
		if d.Phase == composer.Recording {
			waveform(c, d.Levels)
		} else {
			kit.Busy(c)
		}
		ui.Text(c, i18n.T(c, d.ChatStatus)).FontSize(kit.RowFont).TextColor(p.MutedForeground).Shrink(0)
		if d.ChatCaption != "" {
			ui.Text(c, d.ChatCaption).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		}
	})
}
