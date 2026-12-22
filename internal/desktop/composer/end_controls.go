package composer

import "github.com/egoist/mygo/ui"

// EndControl renders after the model picker and before the send control.
// The window supplies the ordered list. No control has access to raw audio.
type EndControl struct {
	ID     string
	Render func(*ui.Context, ControlContext)
	// Caption renders above the input while voice chat is active.
	Caption func(*ui.Context, ControlContext)
	// Restore resolves a module-provided control in this assembly.
	Restore bool
}

// ControlContext is valid for the current render and its UI callbacks.
type ControlContext struct {
	Readonly, Running, Compact, CanChat, ChatActive bool
	Phase                                           DictationPhase
	Dictate                                         func(DictationCommand)
	Preparation, ChatStatus, ChatCaption            string
	Levels                                          [4]float32
	// ObserveLevels is the live source for a mounted waveform. Levels
	// remains the snapshot at the time the control was created.
	ObserveLevels func() [4]float32
}

func (s *State) voiceLevels() (bars [4]float32) {
	levels := s.Dictation.Levels
	n := min(len(levels), len(bars))
	copy(bars[len(bars)-n:], levels[len(levels)-n:])
	return bars
}

func (s *State) controlContext(ctx *Context, actions Actions) ControlContext {
	owner, ok := actions.(interface{ VoiceChatAvailable() bool })
	controls := ControlContext{
		Readonly: ctx.Readonly, Running: s.Running, Compact: s.inlineToolbarCompact(),
		Phase: s.Dictation.Phase, ChatActive: s.Dictation.Chat != nil,
		CanChat:     ok && s.Dictation.Phase == Idle && !ctx.Readonly && !ctx.Child && !s.Running && !ctx.SendBlocked && owner.VoiceChatAvailable(),
		Dictate:     func(cmd DictationCommand) { actions.Dictate(&s.Dictation, cmd); s.Refresh(RunPart) },
		Preparation: s.Dictation.Preparation,
	}
	if chat := s.Dictation.Chat; chat != nil {
		controls.ChatStatus, controls.ChatCaption = chat.Status, chat.Caption
	}
	controls.Levels = s.voiceLevels()
	controls.ObserveLevels = func() [4]float32 {
		s.observe(VoiceLevelsPart)
		return s.voiceLevels()
	}
	return controls
}

func (s *State) endControls(c *ui.Context, ctx *Context, actions Actions) {
	if len(ctx.EndControls) == 0 {
		return
	}
	controls := s.controlContext(ctx, actions)
	for _, item := range ctx.EndControls {
		if item.Render != nil {
			item.Render(c, controls)
		}
	}
}

const (
	DictationID = "speech.dictation"
	VoiceChatID = "speech.chat"
)

func (s *State) endCaptions(c *ui.Context, ctx *Context, actions Actions) {
	if s.Dictation.Chat == nil {
		return
	}
	s.observe(VoiceCaptionPart)
	for _, item := range ctx.EndControls {
		if item.Caption != nil {
			item.Caption(c, s.controlContext(ctx, actions))
		}
	}
}
