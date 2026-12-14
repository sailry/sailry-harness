package native

import "github.com/sailry/sailry-harness/internal/desktop/composer"

// ComposerEndControl is a per-window contribution between model and send.
type ComposerEndControl = composer.EndControl
type ComposerControlContext = composer.ControlContext
type DictationCommand = composer.DictationCommand
type DictationPhase = composer.DictationPhase

const (
	DictationControlID    = composer.DictationID
	VoiceChatControlID    = composer.VoiceChatID
	DictationIdle         = composer.Idle
	DictationPreparing    = composer.PreparingSpeech
	DictationRecording    = composer.Recording
	DictationTranscribing = composer.Transcribing
	StartDictation        = composer.StartDictation
	FinishDictation       = composer.FinishDictation
	CancelDictation       = composer.CancelDictation
	StartVoiceChat        = composer.StartVoiceChat
	StopVoiceChat         = composer.StopVoiceChat
	InterruptVoiceChat    = composer.InterruptVoiceChat
	SubmitVoiceChat       = composer.SubmitVoiceChat
)

// DictationControl restores the registered speech module's microphone control.
func DictationControl() ComposerEndControl {
	return ComposerEndControl{ID: DictationControlID, Restore: true}
}

// VoiceChatControl restores the registered speech module's voice chat control.
func VoiceChatControl() ComposerEndControl {
	return ComposerEndControl{ID: VoiceChatControlID, Restore: true}
}
