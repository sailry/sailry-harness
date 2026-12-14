// Package voicechat coordinates cancellable conversations with the host's
// microphone, transcription, agent, synthesis and playback implementations.
// Hosts may also supply a native realtime provider. No provider or device is
// started implicitly and no failure triggers a switch to another provider.
package voicechat

import (
	"context"

	"github.com/sailry/sailry-harness/internal/voicechat"
)

type (
	Mode  = voicechat.Mode
	State = voicechat.State
	Event = voicechat.Event
	// Config callbacks must respect cancellation. Agent supplies ordered text
	// deltas to emit and must return the first emit error. OnEvent delivers
	// complete caption snapshots on a background goroutine.
	Config = voicechat.Config
	// Session owns a running conversation. Submit ends a recording, Interrupt
	// discards a turn, Switch selects a configured provider, and Stop requests
	// shutdown. Wait on Done before releasing callback resources.
	Session          = voicechat.Session
	RealtimeProvider = voicechat.RealtimeProvider
	RealtimeStream   = voicechat.RealtimeStream
	RealtimeFunc     = voicechat.RealtimeFunc
)

const (
	Composed     = voicechat.Composed
	Realtime     = voicechat.Realtime
	Listening    = voicechat.Listening
	Transcribing = voicechat.Transcribing
	Thinking     = voicechat.Thinking
	Speaking     = voicechat.Speaking
	Stopped      = voicechat.Stopped
	Failed       = voicechat.Failed
)

var (
	ErrUnavailable = voicechat.ErrUnavailable
	ErrClosed      = voicechat.ErrClosed
)

// Start begins listening asynchronously. The zero mode selects Composed.
func Start(ctx context.Context, cfg Config) (*Session, error) { return voicechat.Start(ctx, cfg) }
