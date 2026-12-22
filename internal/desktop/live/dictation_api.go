//go:build !sailry_no_speech

package live

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/audio"
	"github.com/sailry/sailry-harness/internal/audiowire"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/voicechat"
)

// The local window owns the microphone and playback even when an editable
// draft belongs to a remote Node. Continuous conversations are local only.
type voiceInputState struct {
	active  *voiceInput
	capture audio.CaptureFunc
	play    audio.PlayFunc
}

type voiceInput struct {
	ctx     context.Context
	cancel  context.CancelFunc
	comp    *composer.State
	view    *composer.Dictation
	draft   string
	caret   int
	current func() bool
	// Only UI callbacks access these device controls.
	submit context.CancelFunc
	chat   *voicechat.Session
}

func (x *conversationActions) VoiceChatAvailable() bool {
	return x.r != nil && x.r.controller != nil && x.cv != nil && x.r == x.r.localRuntime() && !unsentDraft(x.cv) && x.owned() && x.sendAllowed() && x.cv.ID != ""
}

func (v *voiceInput) stop() {
	v.cancel()
	*v.view = composer.Dictation{}
}

func (r *Runtime) checkVoiceInput(c *ui.Context) {
	v := r.dictation.api.active
	if v == nil || v.ctx.Err() != nil {
		return
	}
	if !v.current() {
		v.stop()
		return
	}
	if v.view.Chat == nil && v.comp.Draft != v.draft {
		v.stop()
		kit.Message(c, i18n.T(c, "dictation_draft_changed"))
	}
}

func (x *conversationActions) apiDictate(d *composer.Dictation, command composer.DictationCommand) {
	root := x.r.localRuntime()
	state := &root.dictation.api
	active := state.active
	if command != composer.StartDictation && command != composer.StartVoiceChat {
		if active == nil || active.view != d {
			return
		}
		switch command {
		case composer.CancelDictation, composer.StopVoiceChat:
			active.stop()
		case composer.FinishDictation, composer.SubmitVoiceChat:
			if active.chat != nil {
				active.chat.Submit()
			} else if active.submit != nil {
				active.submit()
				d.Phase = composer.Transcribing
			}
		case composer.InterruptVoiceChat:
			if active.chat != nil {
				active.chat.Interrupt()
			}
		}
		return
	}
	chat := command == composer.StartVoiceChat
	if x.readonly() || d.Phase != composer.Idle || chat && !x.VoiceChatAvailable() {
		return
	}
	if active != nil {
		kit.Toast(x.c, kit.Failed, i18n.T(x.c, "dictation_busy"))
		return
	}
	if chat {
		_, snapshot, ok := x.state()
		if !ok || snapshot.Page.Queue.Paused || pageBusy(snapshot.Page) || x.r.composerOutgoing[x.cv.ID] != nil {
			kit.Toast(x.c, kit.Conflict, i18n.T(x.c, "dictation_busy"))
			return
		}
	}
	app := root.App
	page, pane, selected, node := app.Page, app.ActiveWorkspacePane(), app.Sidebar.Selected, app.Sidebar.SelectedNode()
	owner, id := *x, x.cv.ID
	owner.c = nil
	ctx, cancel := context.WithCancel(root.ctx)
	v := &voiceInput{ctx: ctx, cancel: cancel, comp: x.comp, view: d, draft: x.comp.Draft, caret: x.comp.DictationCaret(), current: func() bool {
		return root.App == app && app.Page == page && app.ActiveWorkspacePane() == pane && app.Sidebar.Selected == selected && app.Sidebar.SelectedNode() == node && owner.cv.ID == id && (owner.mounted == nil || !owner.mounted.closed) && !owner.readonly()
	}}
	state.active = v
	*d = composer.Dictation{Phase: composer.PreparingSpeech}
	cfg := voicechat.Config{Capture: state.capture, Play: state.play}
	if cfg.Capture == nil {
		mic := audio.Microphone{}
		if device := root.Preferences.Data.DictationMicrophone(); device != nil {
			mic.DeviceID = *device
		}
		cfg.Capture = mic.Capture
	}
	if cfg.Play == nil {
		cfg.Play = audio.Play
	}
	if chat {
		d.Chat = &composer.VoiceChat{Status: "dictation_preparing"}
		admit := owner.admitSubmission
		owner.admitSubmission = func() bool { return v.current() && (admit == nil || admit()) }
		cfg.Agent = owner.voiceAgent()
		root.count(protocol.FeatureUseDictationStart)
	} else {
		x.countDictation()
	}
	if !root.async(func() {
		text, key := v.run(root, cfg)
		root.enqueue(func(c *ui.Context) {
			if state.active != v {
				return
			}
			defer func() { state.active = nil; v.stop() }()
			if ctx.Err() != nil || !v.current() {
				return
			}
			if key != "" {
				kit.Toast(c, kit.Failed, i18n.T(c, key))
				return
			}
			if chat {
				return
			}
			if text == "" {
				kit.Message(c, i18n.T(c, "dictation_empty"))
				return
			}
			if v.comp.Draft != v.draft || !v.comp.ReplaceDictation(v.caret, v.caret, text) {
				kit.Message(c, i18n.T(c, "dictation_draft_changed"))
			}
		})
	}) {
		v.stop()
		state.active = nil
	}
}

func (v *voiceInput) apply(e voicechat.Event) {
	d := v.view
	if v.ctx.Err() != nil || d.Chat == nil {
		return
	}
	phase, status, caption := d.Phase, d.Chat.Status, d.Chat.Caption
	switch e.State {
	case voicechat.Listening:
		d.Phase, d.Chat.Status = composer.Recording, "voice_chat_listening"
	case voicechat.Transcribing:
		d.Phase, d.Chat.Status = composer.Transcribing, "dictation_transcribing"
	case voicechat.Thinking:
		d.Phase, d.Chat.Status = composer.Transcribing, "voice_chat_thinking"
	case voicechat.Speaking:
		d.Phase, d.Chat.Status = composer.Transcribing, "voice_chat_speaking"
	default:
		return
	}
	if e.State == voicechat.Listening {
		pushVoiceLevel(d, e.Level)
	} else {
		d.Levels = nil
	}
	d.Chat.Caption = e.Assistant
	if d.Chat.Caption == "" {
		d.Chat.Caption = e.User
	}
	if phase != d.Phase {
		v.comp.Refresh(composer.RunPart)
	} else {
		if status != d.Chat.Status || caption != d.Chat.Caption {
			v.comp.Refresh(composer.VoiceCaptionPart)
		}
		if e.State == voicechat.Listening {
			v.comp.Refresh(composer.VoiceLevelsPart)
		}
	}
}

func pushVoiceLevel(d *composer.Dictation, level float32) {
	if len(d.Levels) == 4 {
		copy(d.Levels, d.Levels[1:])
		d.Levels = d.Levels[:3]
	}
	d.Levels = append(d.Levels, level)
}

func (v *voiceInput) run(root *Runtime, cfg voicechat.Config) (string, string) {
	chat := cfg.Agent != nil
	if key := configureVoice(v.ctx, root.controller, &cfg, chat); key != "" {
		return "", key
	}
	if !chat {
		return v.dictate(root, cfg)
	}
	ready := make(chan struct{})
	cfg.OnEvent = func(e voicechat.Event) {
		<-ready
		root.enqueueProgress(func() { v.apply(e) })
	}
	session, err := voicechat.Start(v.ctx, cfg)
	if err != nil {
		return "", "voice_chat_failed"
	}
	root.enqueue(func(*ui.Context) { v.chat = session })
	close(ready)
	<-session.Done()
	if errors.Is(session.Err(), audio.ErrPermission) {
		return "", "dictation_permission"
	}
	if session.Err() != nil {
		return "", "voice_chat_failed"
	}
	return "", ""
}

func (v *voiceInput) dictate(root *Runtime, cfg voicechat.Config) (string, string) {
	ctx, submit := context.WithCancel(v.ctx)
	defer submit()
	const maxSamples = 5 * 60 * audio.SampleRate
	var samples []float32
	meter := 0
	err := cfg.Capture(ctx, func(block []float32) bool {
		if ctx.Err() != nil {
			return false
		}
		block = block[:min(len(block), maxSamples-len(samples))]
		if len(samples) == 0 {
			root.enqueue(func(*ui.Context) {
				if v.ctx.Err() == nil {
					v.submit = submit
					v.view.Phase = composer.Recording
				}
			})
		}
		samples = append(samples, block...)
		meter += len(block)
		if meter >= audio.SampleRate/10 {
			level := audio.Level(block)
			root.enqueueProgress(func() {
				if v.ctx.Err() == nil && v.view.Phase == composer.Recording {
					pushVoiceLevel(v.view, level)
					v.comp.Refresh(composer.VoiceLevelsPart)
				}
			})
			meter = 0
		}
		return len(samples) < maxSamples
	})
	if v.ctx.Err() != nil {
		return "", ""
	}
	if errors.Is(err, audio.ErrPermission) {
		return "", "dictation_permission"
	}
	if err != nil && !(ctx.Err() != nil && errors.Is(err, context.Canceled)) {
		return "", "dictation_microphone"
	}
	if len(samples) == 0 {
		return "", "dictation_no_audio"
	}
	if audio.Level(samples) == 0 {
		return "", "dictation_silent"
	}
	root.enqueue(func(*ui.Context) {
		if v.ctx.Err() == nil {
			v.view.Phase = composer.Transcribing
		}
	})
	text, err := cfg.Transcribe(v.ctx, samples)
	if err != nil {
		return "", "dictation_failed"
	}
	return strings.TrimSpace(text), ""
}

// Resolve settings before opening a microphone. Pin every AI request to that
// revision so changing a binding cannot silently redirect an ongoing call.
func configureVoice(ctx context.Context, controller *client.Client, cfg *voicechat.Config, chat bool) string {
	missing := "dictation_api_missing"
	if chat {
		missing = "voice_chat_unavailable"
	}
	out, err := controller.Do(ctx, protocol.Command{Kind: "read_ai_settings"})
	settings, ok := detail[protocol.AISettings](out.Data)
	if err != nil || !ok || out.Kind != "ai_settings" || !slices.Contains(settings.Capabilities, protocol.AITranscription) {
		return missing
	}
	if _, bound := settings.Bindings[protocol.AITranscription]; !bound {
		return missing
	}
	run := func(ctx context.Context, r protocol.AIRequest) (protocol.AIResult, error) {
		r.ExpectedRevision = &settings.Revision
		result, err := controller.Do(ctx, protocol.Command{Kind: "run_ai", Data: r})
		if err != nil {
			return protocol.AIResult{}, err
		}
		value, ok := detail[protocol.AIResult](result.Data)
		if !ok || result.Kind != "ai_result" {
			return protocol.AIResult{}, errVoiceSession
		}
		return value, nil
	}
	cfg.Transcribe = func(ctx context.Context, samples []float32) (string, error) {
		value, err := run(ctx, protocol.AIRequest{Capability: protocol.AITranscription, MIME: "audio/wav", Data: audiowire.WAV(samples)})
		return value.Text, err
	}
	if !chat {
		return ""
	}
	if _, bound := settings.Bindings[protocol.AISpeech]; bound {
		if !slices.Contains(settings.Capabilities, protocol.AISpeech) {
			return missing
		}
		cfg.Synthesize = func(ctx context.Context, text string) (string, []byte, error) {
			value, err := run(ctx, protocol.AIRequest{Capability: protocol.AISpeech, Text: text})
			return value.MIME, value.Data, err
		}
		return ""
	}
	// Existing read-aloud assignments are eligible only when speech is unbound.
	out, err = controller.Do(ctx, protocol.Command{Kind: "read_media_settings"})
	media, ok := detail[protocol.MediaSettings](out.Data)
	if err != nil || !ok || out.Kind != "media_settings" || media.Bindings[protocol.MediaKindSpeech] == nil || slices.Contains(media.Unavailable, protocol.MediaKindSpeech) {
		return missing
	}
	b := media.Bindings[protocol.MediaKindSpeech]
	_, rev, _, _, _, _, found := controller.ProviderAccountInfo(b.Provider)
	if !found || b.Model == "" {
		return missing
	}
	pin := protocol.SpeechBindingPin{AIRevision: settings.Revision, MediaRevision: media.Revision, Provider: b.Provider, ProviderRevision: rev, Model: b.Model}
	cfg.Synthesize = func(ctx context.Context, text string) (string, []byte, error) {
		return controller.SynthesizeSpeechAt(ctx, text, nil, &pin)
	}
	return ""
}
