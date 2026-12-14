package voicechat_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/sdk/audio"
	"github.com/sailry/sailry-harness/sdk/voicechat"
)

func wait(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("voice callback timed out")
	}
}

func start(t *testing.T, cfg voicechat.Config) *voicechat.Session {
	t.Helper()
	s, err := voicechat.Start(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Stop(); wait(t, s.Done()) })
	return s
}

func config() voicechat.Config {
	return voicechat.Config{
		Capture:    func(ctx context.Context, emit func([]float32) bool) error { emit([]float32{.25}); return nil },
		Transcribe: func(context.Context, []float32) (string, error) { return "hello", nil },
		Agent:      func(ctx context.Context, user string, emit func(string) error) error { return emit("Hello!") },
		Synthesize: func(ctx context.Context, text string) (string, []byte, error) { return "audio/wav", []byte(text), nil },
		Play:       func(context.Context, string, []byte) error { return nil },
	}
}

func TestContinuousSpeechAndIncrementalPlayback(t *testing.T) {
	cfg := config()
	cfg.Silence = 100 * time.Millisecond
	secondCapture, firstPlayed := make(chan struct{}), make(chan struct{})
	var calls int
	var played []string
	var events []voicechat.Event
	cfg.OnEvent = func(e voicechat.Event) { events = append(events, e) }
	cfg.Capture = func(ctx context.Context, emit func([]float32) bool) error {
		calls++
		if calls == 2 {
			close(secondCapture)
			<-ctx.Done()
			return ctx.Err()
		}
		// A long initial pause does not submit or retain unbounded silence.
		if !emit(make([]float32, 2*audio.SampleRate)) || !emit([]float32{.25}) || emit(make([]float32, audio.SampleRate/10)) {
			return errors.New("incorrect silence detection")
		}
		return nil
	}
	cfg.Transcribe = func(ctx context.Context, v []float32) (string, error) {
		if len(v) > audio.SampleRate/2 || !slices.Contains(v, float32(.25)) {
			return "", errors.New("incorrect audio")
		}
		return " hello ", nil
	}
	cfg.Agent = func(ctx context.Context, user string, emit func(string) error) error {
		if user != "hello" {
			return errors.New("wrong user text")
		}
		if err := emit("First"); err != nil {
			return err
		}
		if err := emit(" sentence。"); err != nil {
			return err
		}
		select {
		case <-firstPlayed:
		case <-ctx.Done():
			return ctx.Err()
		}
		return emit("Second! Last")
	}
	cfg.Play = func(ctx context.Context, mime string, data []byte) error {
		if mime != "audio/wav" {
			return errors.New("wrong audio format")
		}
		played = append(played, string(data))
		if len(played) == 1 {
			close(firstPlayed)
		}
		return nil
	}
	s := start(t, cfg)
	wait(t, secondCapture)
	snap := s.Snapshot()
	s.Stop()
	wait(t, s.Done())
	if !slices.Equal(played, []string{"First sentence。", "Second!", "Last"}) || snap.State != voicechat.Listening || snap.User != "hello" || snap.Assistant != "First sentence。Second! Last" || s.Err() != nil {
		t.Fatalf("played %v, snapshot %+v, error %v", played, snap, s.Err())
	}
	for _, state := range []voicechat.State{voicechat.Listening, voicechat.Transcribing, voicechat.Thinking, voicechat.Speaking, voicechat.Stopped} {
		if !slices.ContainsFunc(events, func(e voicechat.Event) bool { return e.State == state }) {
			t.Fatalf("missing state %s", state)
		}
	}
}

func TestManualSubmissionAndInterruption(t *testing.T) {
	cfg := config()
	submitted, playing, released, listening := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	count := 0
	cfg.Capture = func(ctx context.Context, emit func([]float32) bool) error {
		count++
		if count == 1 {
			emit([]float32{.005})
			close(submitted)
		} else {
			select {
			case <-released:
			default:
				return errors.New("recording overlaps playback")
			}
			close(listening)
		}
		<-ctx.Done()
		return ctx.Err()
	}
	cfg.Play = func(ctx context.Context, _ string, _ []byte) error {
		close(playing)
		<-ctx.Done()
		close(released)
		return ctx.Err()
	}
	s := start(t, cfg)
	wait(t, submitted)
	s.Submit()
	wait(t, playing)
	if err := s.Switch(voicechat.Realtime); !errors.Is(err, voicechat.ErrUnavailable) {
		t.Fatal(err)
	}
	s.Interrupt()
	wait(t, listening)
	if s.Snapshot().State != voicechat.Listening {
		t.Fatal(s.Snapshot())
	}
}

func TestRealtimeSwitchAndSubmit(t *testing.T) {
	cfg := config()
	recording, release, native, submitted, back := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	var starts int
	cfg.Capture = func(ctx context.Context, emit func([]float32) bool) error {
		starts++
		if starts == 1 {
			close(recording)
			defer close(release)
		} else {
			close(back)
		}
		<-ctx.Done()
		return ctx.Err()
	}
	cfg.Realtime = voicechat.RealtimeFunc(func(ctx context.Context, stream voicechat.RealtimeStream) error {
		select {
		case <-release:
		default:
			return errors.New("old capture still active")
		}
		stream.Emit(voicechat.Event{State: voicechat.Speaking, User: "question", Assistant: "answer"})
		close(native)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-stream.Submit:
			close(submitted)
		}
		<-ctx.Done()
		return ctx.Err()
	})
	s := start(t, cfg)
	wait(t, recording)
	if err := s.Switch(voicechat.Realtime); err != nil {
		t.Fatal(err)
	}
	wait(t, native)
	if e := s.Snapshot(); e.Mode != voicechat.Realtime || e.Assistant != "answer" {
		t.Fatal(e)
	}
	s.Submit()
	wait(t, submitted)
	if err := s.Switch(voicechat.Composed); err != nil {
		t.Fatal(err)
	}
	wait(t, back)
	s.Stop()
	wait(t, s.Done())
	if err := s.Switch(voicechat.Realtime); !errors.Is(err, voicechat.ErrClosed) {
		t.Fatal(err)
	}
}

func TestVoiceFailuresDoNotRestartOrChangeProvider(t *testing.T) {
	fail := errors.New("fixture error")
	for _, step := range []string{"capture", "transcribe", "agent", "synthesize", "play", "realtime"} {
		t.Run(step, func(t *testing.T) {
			cfg := config()
			switch step {
			case "capture":
				cfg.Capture = func(context.Context, func([]float32) bool) error { return fail }
			case "transcribe":
				cfg.Transcribe = func(context.Context, []float32) (string, error) { return "", fail }
			case "agent":
				cfg.Agent = func(context.Context, string, func(string) error) error { return fail }
			case "synthesize":
				cfg.Synthesize = func(context.Context, string) (string, []byte, error) { return "", nil, fail }
			case "play":
				cfg.Play = func(context.Context, string, []byte) error { return fail }
			case "realtime":
				cfg.Mode = voicechat.Realtime
			}
			cfg.Realtime = voicechat.RealtimeFunc(func(context.Context, voicechat.RealtimeStream) error {
				if step != "realtime" {
					return errors.New("implicit provider change")
				}
				return fail
			})
			s := start(t, cfg)
			wait(t, s.Done())
			if !errors.Is(s.Err(), fail) || s.Snapshot().State != voicechat.Failed {
				t.Fatal(s.Snapshot())
			}
		})
	}
}

func TestConcurrentConversationsAndParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg := config()
	started := make(chan struct{}, 2)
	var active atomic.Int32
	cfg.Agent = func(ctx context.Context, _ string, emit func(string) error) error {
		active.Add(1)
		defer active.Add(-1)
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}
	a := start(t, cfg)
	b, err := voicechat.Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, started)
	wait(t, started)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { a.Stop(); a.Submit(); a.Interrupt(); _ = a.Snapshot() })
	}
	wg.Wait()
	wait(t, a.Done())
	if active.Load() != 1 || b.Snapshot().State != voicechat.Thinking {
		t.Fatal("stopping a different session interrupted the agent")
	}
	cancel()
	wait(t, b.Done())
	if !errors.Is(b.Err(), context.Canceled) || active.Load() != 0 {
		t.Fatal(b.Err())
	}
}

func TestInvalidAudioAndMissingProviders(t *testing.T) {
	if _, err := voicechat.Start(t.Context(), voicechat.Config{}); !errors.Is(err, voicechat.ErrUnavailable) {
		t.Fatal(err)
	}
	cfg := config()
	cfg.Capture = func(ctx context.Context, emit func([]float32) bool) error {
		emit([]float32{float32(math.NaN())})
		return nil
	}
	cfg.Transcribe = func(context.Context, []float32) (string, error) { panic("invalid audio passed to recognition") }
	s := start(t, cfg)
	wait(t, s.Done())
	if s.Err() == nil {
		t.Fatal("invalid audio accepted")
	}
}
