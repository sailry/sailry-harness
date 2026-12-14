package voicechat

import (
	"context"
	"errors"
	"io"
	"math"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/audio"
)

func (t *turn) compose() error {
	samples, err := t.listen()
	if err != nil || len(samples) == 0 {
		return err
	}
	t.update(func(e *Event) { *e = Event{State: Transcribing} })
	if err := t.ctx.Err(); err != nil {
		return err
	}
	text, err := t.s.cfg.Transcribe(t.ctx, samples)
	if err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	t.update(func(e *Event) { e.State = Thinking; e.User = text })
	if err := t.ctx.Err(); err != nil {
		return err
	}
	return t.reply(text)
}

// listen retains only a short rolling lead-in until speech starts. Silence is
// measured in samples, independent of device polling or scheduling delays.
func (t *turn) listen() ([]float32, error) {
	cfg := t.s.cfg
	captureCtx, end := context.WithCancel(t.ctx)
	defer end()
	t.s.mu.Lock()
	t.endCapture = end
	t.s.mu.Unlock()
	t.update(func(e *Event) { e.State = Listening; e.Level = 0 })
	const frame = audio.SampleRate / 50
	const lead = audio.SampleRate / 5
	limit := int(cfg.MaxRecording * audio.SampleRate / time.Second)
	quiet := int(cfg.Silence * audio.SampleRate / time.Second)
	var samples []float32
	var invalid error
	heard, finished := false, false
	silence, meter := 0, 0
	var err error
	if captureCtx.Err() == nil {
		err = cfg.Capture(captureCtx, func(chunk []float32) bool {
			for len(chunk) > 0 {
				if captureCtx.Err() != nil || finished || invalid != nil {
					return false
				}
				n := min(len(chunk), frame, limit-len(samples))
				block := chunk[:n]
				chunk = chunk[n:]
				for _, v := range block {
					if !finite(v) {
						invalid = errors.New("invalid microphone sample")
						return false
					}
				}
				level := audio.Level(block)
				samples = append(samples, block...)
				if level >= cfg.Threshold {
					heard = true
					silence = 0
				} else if heard {
					silence += n
				} else if len(samples) > lead {
					copy(samples, samples[len(samples)-lead:])
					samples = samples[:lead]
				}
				meter += n
				if meter >= audio.SampleRate/10 {
					t.update(func(e *Event) { e.Level = level })
					meter = 0
				}
				if len(samples) >= limit || silence >= quiet {
					finished = true
					return false
				}
			}
			return captureCtx.Err() == nil
		})
	}
	t.s.mu.Lock()
	t.endCapture = nil
	submitted := len(t.submit) != 0
	t.s.mu.Unlock()
	if t.ctx.Err() != nil {
		return nil, t.ctx.Err()
	}
	if invalid != nil {
		return nil, invalid
	}
	if err != nil && !(submitted && errors.Is(err, context.Canceled)) {
		return nil, err
	}
	if len(samples) == 0 && !submitted {
		return nil, io.ErrUnexpectedEOF
	}
	if !heard && (!submitted || audio.Level(samples) == 0) {
		return nil, nil
	}
	return samples, nil
}

func finite(v float32) bool { return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) }

// reply lets the host continue streaming while the previous sentence plays.
// A bounded queue applies backpressure to a fast text model. Failure cancels
// both sides and the next recording waits for playback to release its device.
func (t *turn) reply(user string) error {
	cfg := t.s.cfg
	ctx, cancel := context.WithCancelCause(t.ctx)
	defer cancel(nil)
	lines := make(chan string, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for line := range lines {
			if ctx.Err() != nil {
				return
			}
			mime, data, err := cfg.Synthesize(ctx, line)
			if err != nil {
				cancel(err)
				return
			}
			if len(data) == 0 {
				cancel(errors.New("empty synthesized audio"))
				return
			}
			if ctx.Err() != nil {
				return
			}
			t.update(func(e *Event) { e.State = Speaking })
			if ctx.Err() != nil {
				return
			}
			if err := cfg.Play(ctx, mime, data); err != nil {
				cancel(err)
				return
			}
		}
	}()
	var transcript, sentence strings.Builder
	count := 0
	flush := func() error {
		text := strings.TrimSpace(sentence.String())
		sentence.Reset()
		count = 0
		if text != "" {
			select {
			case lines <- text:
			case <-ctx.Done():
				return context.Cause(ctx)
			}
		}
		return context.Cause(ctx)
	}
	err := cfg.Agent(ctx, user, func(delta string) error {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if delta == "" {
			return nil
		}
		transcript.WriteString(delta)
		t.update(func(e *Event) { e.Assistant = transcript.String() })
		for _, r := range delta {
			sentence.WriteRune(r)
			count++
			if count >= 160 || strings.ContainsRune(".!?。！？；;\n", r) {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		return context.Cause(ctx)
	})
	if err == nil {
		err = flush()
	}
	if err != nil {
		cancel(err)
	}
	close(lines)
	<-done
	return context.Cause(ctx)
}
