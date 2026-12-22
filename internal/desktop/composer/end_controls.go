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
	// The shell publishes the ordered renderers copy-on-write, including
	// replacements under the same ID. Audio samples have their own binding.
	type panel struct {
		first *EndControl
		count int
		ControlContext
	}
	current := ui.NewMemoFunc(func() panel {
		s.observe(ToolbarPart)
		s.observe(RunPart)
		s.observe(NoticePart)
		if len(ctx.EndControls) == 0 {
			return panel{}
		}
		return panel{&ctx.EndControls[0], len(ctx.EndControls), s.controlContext(ctx, actions)}
	}, func(a, b panel) bool {
		return a.first == b.first && a.count == b.count &&
			a.Readonly == b.Readonly && a.Running == b.Running && a.Compact == b.Compact &&
			a.CanChat == b.CanChat && a.ChatActive == b.ChatActive && a.Phase == b.Phase &&
			a.Preparation == b.Preparation && a.ChatStatus == b.ChatStatus && a.ChatCaption == b.ChatCaption
	})
	ui.Dynamic(func() {
		controls := current.Get().ControlContext
		for _, item := range ctx.EndControls {
			if item.Render != nil {
				item.Render(c, controls)
			}
		}
	})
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
