// Package voicechat coordinates opt-in, cancellable voice conversations.
// It owns no global session, model, credentials or conversation history.
package voicechat

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/audio"
)

type Mode string

const (
	Composed Mode = "composed"
	Realtime Mode = "realtime"
)

type State string

const (
	Listening    State = "listening"
	Transcribing State = "transcribing"
	Thinking     State = "thinking"
	Speaking     State = "speaking"
	Stopped      State = "stopped"
	Failed       State = "failed"
)

// Event is a complete snapshot. The latest captions remain visible while
// listening for the next turn. Level is the current microphone level, 0 to 1.
type Event struct {
	State           State
	Mode            Mode
	User, Assistant string
	Level           float32
	Err             error
}

// RealtimeProvider owns one native connection until it returns or ctx ends.
// Interrupt and Switch cancel the connection and wait for its resources to be
// released before starting another. A normal return ends the conversation.
// The host must independently authorize any off-device processing.
type RealtimeProvider interface {
	Run(ctx context.Context, stream RealtimeStream) error
}

// RealtimeStream supplies the host's optional devices and nonblocking submit
// signal. Emit complete caption snapshots and stop emitting before Run returns.
// Report terminal failures by returning an error from Run.
type RealtimeStream struct {
	Capture audio.CaptureFunc
	Play    audio.PlayFunc
	Submit  <-chan struct{}
	Emit    func(Event)
}

type RealtimeFunc func(context.Context, RealtimeStream) error

func (f RealtimeFunc) Run(ctx context.Context, stream RealtimeStream) error { return f(ctx, stream) }

// Config callbacks run in the background and must honor context cancellation.
// Agent sends the user's text to the host conversation and emits serial text
// deltas. Stop emitting before Agent returns and propagate any emit error.
// OnEvent is serialized per session. It can issue controls but must not wait on
// Done. Config is copied at start. No provider is selected automatically.
type Config struct {
	Mode         Mode
	Capture      audio.CaptureFunc
	Play         audio.PlayFunc
	Transcribe   func(context.Context, []float32) (string, error)
	Agent        func(ctx context.Context, user string, emit func(delta string) error) error
	Synthesize   func(context.Context, string) (mime string, data []byte, err error)
	OnEvent      func(Event)
	Realtime     RealtimeProvider
	Silence      time.Duration // Trailing silence. Default 700 ms.
	Threshold    float32       // Minimum audio.Level for speech. Default 0.30.
	MaxRecording time.Duration // Default and maximum five minutes per utterance.
}

// Available reports whether a mode's callbacks are installed. It does not
// start a device or contact a provider.
func (c Config) Available(mode Mode) bool {
	switch mode {
	case Composed, "":
		return c.Capture != nil && c.Play != nil && c.Transcribe != nil && c.Agent != nil && c.Synthesize != nil
	case Realtime:
		return c.Realtime != nil
	}
	return false
}

var (
	ErrUnavailable = errors.New("voice chat mode is not configured")
	ErrClosed      = errors.New("voice chat has ended")
	errInterrupted = errors.New("voice turn interrupted")
	errStopped     = errors.New("voice chat stopped")
)

// Session owns the current recording, inference and playback. Controls are
// safe from any goroutine. Done closes only after callbacks have returned.
type Session struct {
	cfg    Config
	ctx    context.Context
	cancel context.CancelCauseFunc
	done   chan struct{}
	mu     sync.Mutex
	mode   Mode
	active *turn
	last   Event
}

type turn struct {
	s          *Session
	ctx        context.Context
	cancel     context.CancelCauseFunc
	mode       Mode
	submit     chan struct{}
	endCapture context.CancelFunc // guarded by Session.mu
	events     sync.Mutex
}

// Start begins listening asynchronously. The zero mode means Composed.
func Start(ctx context.Context, cfg Config) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.Mode == "" {
		cfg.Mode = Composed
	}
	if !cfg.Available(cfg.Mode) {
		return nil, ErrUnavailable
	}
	if cfg.Silence == 0 {
		cfg.Silence = 700 * time.Millisecond
	}
	if cfg.Threshold == 0 {
		cfg.Threshold = 0.30
	}
	if cfg.MaxRecording == 0 {
		cfg.MaxRecording = 5 * time.Minute
	}
	if cfg.Silence < time.Millisecond || cfg.Silence > 5*time.Minute || !(cfg.Threshold > 0 && cfg.Threshold <= 1) || cfg.MaxRecording < time.Millisecond || cfg.MaxRecording > 5*time.Minute {
		return nil, errors.New("invalid voice recording limits")
	}
	root, cancel := context.WithCancelCause(ctx)
	s := &Session{cfg: cfg, ctx: root, cancel: cancel, mode: cfg.Mode, done: make(chan struct{})}
	s.active = s.newTurn()
	go s.run()
	return s, nil
}

func (s *Session) newTurn() *turn {
	ctx, cancel := context.WithCancelCause(s.ctx)
	return &turn{s: s, ctx: ctx, cancel: cancel, mode: s.mode, submit: make(chan struct{}, 1)}
}

// Submit ends the current recording immediately, including during silence.
func (s *Session) Submit() {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.active
	if t == nil || t.ctx.Err() != nil || t.mode == Composed && t.endCapture == nil {
		return
	}
	select {
	case t.submit <- struct{}{}:
	default:
	}
	if t.endCapture != nil {
		t.endCapture()
	}
}

// Interrupt discards the current turn and resumes listening. Unlike Submit,
// it never forwards unfinished audio to recognition.
func (s *Session) Interrupt() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil {
		s.active.cancel(errInterrupted)
	}
}

// Switch cancels the current turn only when the requested mode is available.
// No recording, text or error is automatically replayed to a new provider.
func (s *Session) Switch(mode Mode) error {
	if mode == "" {
		mode = Composed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil || s.ctx.Err() != nil {
		return ErrClosed
	}
	if !s.cfg.Available(mode) {
		return ErrUnavailable
	}
	if s.mode != mode {
		s.mode = mode
		s.active.cancel(errInterrupted)
	}
	return nil
}

// Stop requests shutdown without blocking the calling thread.
func (s *Session) Stop()                 { s.cancel(errStopped) }
func (s *Session) Done() <-chan struct{} { return s.done }
func (s *Session) Snapshot() Event       { s.mu.Lock(); defer s.mu.Unlock(); return s.last }

// Err is nil after an explicit Stop. A parent cancellation is preserved.
func (s *Session) Err() error { return s.Snapshot().Err }

// update serializes transcript and audio updates without holding the session
// lock across a host callback.
func (t *turn) update(change func(*Event)) {
	t.events.Lock()
	defer t.events.Unlock()
	s := t.s
	s.mu.Lock()
	if s.active != t || t.ctx.Err() != nil {
		s.mu.Unlock()
		return
	}
	change(&s.last)
	s.last.Mode = t.mode
	event := s.last
	s.mu.Unlock()
	if s.cfg.OnEvent != nil {
		s.cfg.OnEvent(event)
	}
}

func (s *Session) run() {
	defer close(s.done)
	defer s.cancel(errStopped)
	for {
		t := s.active
		var err error
		if t.ctx.Err() == nil {
			if t.mode == Realtime {
				t.update(func(e *Event) { *e = Event{State: Listening} })
				if t.ctx.Err() == nil {
					err = s.cfg.Realtime.Run(t.ctx, RealtimeStream{Capture: s.cfg.Capture, Play: s.cfg.Play, Submit: t.submit, Emit: func(event Event) {
						t.update(func(e *Event) { *e = event })
					}})
				}
			} else {
				err = t.compose()
			}
		}
		s.mu.Lock()
		restart := context.Cause(t.ctx) == errInterrupted
		t.cancel(nil)
		if s.ctx.Err() == nil && (restart || err == nil && t.mode == Composed) {
			if restart {
				s.last = Event{}
			}
			s.active = s.newTurn()
			s.mu.Unlock()
			continue
		}
		s.active = nil
		state := Stopped
		if cause := context.Cause(s.ctx); cause != nil {
			err = cause
			if cause == errStopped {
				err = nil
			}
		} else if err != nil {
			state = Failed
		}
		s.last.State, s.last.Err, s.last.Level, s.last.Mode = state, err, 0, t.mode
		event := s.last
		s.mu.Unlock()
		if s.cfg.OnEvent != nil {
			s.cfg.OnEvent(event)
		}
		return
	}
}
