package live

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/egoist/mygo/ui"
	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/node/agent/compact"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var sessionPerfCPU = func() (time.Duration, bool) { return 0, false }

type sessionPerfLink struct {
	*link.Local
	requests atomic.Uint64
}

func (l *sessionPerfLink) Dispatch(ctx context.Context, req protocol.Request) (link.Admission, error) {
	l.requests.Add(1)
	return l.Local.Dispatch(ctx, req)
}

func (l *sessionPerfLink) Subscribe(ctx context.Context, topic protocol.Topic) (link.Subscription, error) {
	l.requests.Add(1)
	return l.Local.Subscribe(ctx, topic)
}

// The same binding may be reused across turns. Tag each scripted response
// so Find never mistakes a clipped earlier reply or the previous pane for it.
type sessionPerfModel struct {
	staticReplyModel
	turn      atomic.Pointer[sessionPerfTarget]
	summaries atomic.Int64
}

// Automatic compaction uses the same model as the next ordinary reply.
// Never let an out-of-date prompt pass by blindly returning the expected text.
const fixtureHandoff = `{"user_intent":["Exercise session switching"],"current_work":"Recording lifecycle messages","next_step":"Answer the latest lifecycle message"}`

func sessionPerfPrompt(call fantasy.Call) string {
	for i := len(call.Prompt) - 1; i >= 0; i-- {
		msg := call.Prompt[i]
		if msg.Role == fantasy.MessageRoleUser {
			var text strings.Builder
			for _, part := range msg.Content {
				if v, ok := fantasy.AsMessagePart[fantasy.TextPart](part); ok {
					text.WriteString(v.Text)
				}
			}
			if !strings.HasPrefix(text.String(), "<turn-context>") {
				return text.String()
			}
		}
	}
	return ""
}

func (m *sessionPerfModel) response(call fantasy.Call) (staticReplyModel, error) {
	prompt := sessionPerfPrompt(call)
	if strings.HasPrefix(prompt, compact.Request) {
		m.summaries.Add(1)
		return staticReplyModel{reply: fixtureHandoff}, nil
	}
	target := m.turn.Load()
	if !strings.Contains(prompt, target.last) {
		return staticReplyModel{}, fmt.Errorf("latest user input missing %q in %.200q", target.last, prompt)
	}
	return staticReplyModel{reply: target.reply}, nil
}

func (m *sessionPerfModel) Stream(ctx context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	reply, err := m.response(call)
	if err != nil {
		return nil, err
	}
	return reply.Stream(ctx, call)
}

func (m *sessionPerfModel) Generate(ctx context.Context, call fantasy.Call) (*fantasy.Response, error) {
	reply, err := m.response(call)
	if err != nil {
		return nil, err
	}
	return reply.Generate(ctx, call)
}

func sessionPerfStart(t *testing.T, profile string, script fantasy.LanguageModel) (*client.Client, *sessionPerfLink, func()) {
	t.Helper()
	env := process.NewEnvironment([]string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir(), "SAILRY_TELEMETRY=off"})
	owner, err := node.StartWithOptions(t.Context(), profile, node.Options{
		Environment: &env, Assembly: hostassembly.Harness(),
		Model: func(context.Context, model.Binding) (fantasy.LanguageModel, error) {
			if script == nil {
				return nil, fmt.Errorf("unexpected model request on restart")
			}
			return script, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	transport := &sessionPerfLink{Local: link.NewLocal(owner.ID(), owner.ID(), owner)}
	ctrl := client.New(transport)
	stop := func() {
		_ = ctrl.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := owner.Stop(ctx); err != nil {
			t.Fatalf("stop fixture node: %v", err)
		}
	}
	if err := ctrl.Start(t.Context()); err != nil {
		stop()
		t.Fatal(err)
	}
	return ctrl, transport, stop
}

type sessionPerfTarget struct{ id, last, reply string }

// Seed real completed turns without opening a transcript in the measured client.
func sessionPerfSeed(t *testing.T, profile string, turns int) (targets [2]sessionPerfTarget) {
	t.Helper()
	script := &sessionPerfModel{}
	ctrl, _, stop := sessionPerfStart(t, profile, script)
	defer stop()
	cfg := saveRealisticProvider(t, t.Context(), ctrl)
	for pane := range targets {
		out, err := ctrl.Do(t.Context(), protocol.Command{Kind: "create_session", Data: protocol.CommandCreateSessionPayload{Config: &cfg}})
		if err != nil {
			t.Fatal(err)
		}
		s, ok := detail[protocol.Session](out.Data)
		if !ok {
			t.Fatalf("create_session returned %T", out.Data)
		}
		for i := range turns {
			text := fmt.Sprintf("Lifecycle %d message %d.", pane+1, i+1)
			reply := fmt.Sprintf("Fixture %d response %d.", pane+1, i+1)
			target := sessionPerfTarget{s.ID.String(), text, reply}
			script.turn.Store(&target)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			out, err = ctrl.Do(ctx, protocol.Command{Kind: "submit_turn", Data: protocol.CommandSubmitTurnPayload{
				Session: s.ID, ExpectedRevision: s.Revision, Message: protocol.ConversationInput{Text: text},
			}})
			if err != nil {
				cancel()
				t.Fatalf("submit %s: %v", text, err)
			}
			ack, ok := detail[protocol.QueuedTurn](out.Data)
			if !ok {
				cancel()
				t.Fatalf("submit_turn returned %T", out.Data)
			}
			for {
				for _, current := range ctrl.Snapshot().Sessions {
					if current.ID == s.ID {
						s = current
					}
				}
				if run := s.Activity.Run; run != nil && run.Turn == ack.ID {
					if run.Status == protocol.ConversationStatusCompleted {
						break
					}
					if run.Status == protocol.ConversationStatusFailed || run.Status == protocol.ConversationStatusInterrupted {
						cancel()
						t.Fatalf("fixture %s: %s (%v)", text, run.Status, run.Error)
					}
				}
				select {
				case <-ctx.Done():
					cancel()
					t.Fatalf("no completed run for %s", text)
				case <-time.After(5 * time.Millisecond):
				}
			}
			cancel()
			targets[pane] = target
		}
	}
	t.Logf("seeded %d turns per session, %d summary requests", turns, script.summaries.Load())
	return targets
}

// The native view mounts once. Measure each frame that delivers a publication
// or advances the test clock, not the lifetime of the mounted window.
type sessionPerfUI struct {
	idleSince                  time.Time
	rt                         *Runtime
	link                       *sessionPerfLink
	tester                     *ui.Tester
	wake                       chan struct{}
	target                     sessionPerfTarget
	start, frameStart, visible time.Time
	first, frame               time.Duration
	requests                   uint64
}

func (p *sessionPerfUI) observe(now time.Time) {
	if p.frameStart.IsZero() || !p.visible.IsZero() {
		return
	}
	if p.first == 0 {
		p.first = now.Sub(p.frameStart)
	}
	if p.rt.App.Sidebar.Selected != p.target.id {
		return
	}
	input, ok := p.tester.Find(p.target.last)
	reply, found := p.tester.Find(p.target.reply)
	if ok && found && input.W > 0 && input.H > 0 && reply.W > 0 && reply.H > 0 {
		p.visible, p.frame, p.requests = now, now.Sub(p.frameStart), p.link.requests.Load()
	}
}

type sessionPerfSample struct {
	latency, first, frame time.Duration
	requests              uint64
}

func (p *sessionPerfUI) open(t *testing.T, target sessionPerfTarget) sessionPerfSample {
	t.Helper()
	if p.rt.App.Sidebar.Selected == target.id {
		t.Fatalf("target %s already selected before measurement", target.id)
	}
	p.target, p.frameStart, p.visible, p.first = target, time.Time{}, time.Time{}, 0
	before := p.link.requests.Load()
	p.start = time.Now()
	p.rt.OpenSession(target.id)
	p.rt.App.Notify()
	for {
		p.frameStart = time.Now()
		p.tester.Frame()
		p.observe(time.Now())
		if !p.visible.IsZero() {
			s := sessionPerfSample{p.visible.Sub(p.start), p.first, p.frame, p.requests - before}
			p.idleSince = time.Now()
			p.start = time.Time{}
			return s
		}
		if time.Since(p.start) >= 20*time.Second || t.Context().Err() != nil {
			input, _ := p.tester.Find(target.last)
			reply, _ := p.tester.Find(target.reply)
			t.Fatalf("timed out opening %s: selected=%s input=%v reply=%v", target.id, p.rt.App.Sidebar.Selected, input, reply)
		}
		select {
		case <-p.wake:
		case <-time.After(time.Second / 60):
			p.frameStart = time.Now()
			p.tester.Advance(time.Second / 60)
			p.observe(time.Now())
		}
	}
}

// Poll posted work without manufacturing a paint on every poll. The tester
// advances its clock by another 16 ms at the end of Advance. Keep unspent
// time across short waits so a longer timer can still become due.
func (p *sessionPerfUI) idle(d time.Duration) {
	started := time.Now()
	if p.idleSince.IsZero() {
		p.idleSince = started
	}
	tick := time.NewTicker(time.Second / 60)
	defer tick.Stop()
	for time.Since(started) < d {
		select {
		case <-p.wake:
		case <-tick.C:
			if !p.tester.FrameRequested() {
				if delay, ok := p.tester.NextTimer(); !ok || delay > time.Since(p.idleSince) {
					continue
				}
			}
		}
		now := time.Now()
		const frame = 16 * time.Millisecond
		p.tester.Advance(max(0, now.Sub(p.idleSince)-frame))
		p.idleSince = now
	}
}

func TestSessionIdleServicesOnlyRequestedFrames(t *testing.T) {
	var fired bool
	tt := uitest.Fast(func(c *ui.Context) {
		ui.Text("Idle")
		c.After(80*time.Millisecond, func() { fired = true })
		c.After(time.Hour, func() {})
	}, 250, 140, "en")
	defer tt.Close()
	tt.Frame()
	p := sessionPerfUI{tester: tt, wake: make(chan struct{}, 1)}
	for range 10 {
		if fired {
			break
		}
		p.idle(time.Millisecond)
	}
	if !fired {
		t.Fatal("short waits starved a scheduled callback")
	}
	// A clean frame still advances the clock, even when the painter
	// reuses every node. Measure elapsed tester time via the pending timer.
	before, ok := tt.NextTimer()
	if !ok {
		t.Fatal("missing timer")
	}
	p.idle(40 * time.Millisecond)
	if after, _ := tt.NextTimer(); after != before {
		t.Fatal("idle poll advanced the frame clock")
	}
	p.wake <- struct{}{}
	p.idle(time.Millisecond)
	if after, _ := tt.NextTimer(); after >= before {
		t.Fatal("missed a runtime invalidation")
	}
}

func sessionPerfPositive(t *testing.T, key string, fallback int) int {
	t.Helper()
	value, set := os.LookupEnv(key)
	if !set {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		t.Fatalf("%s must be a positive integer", key)
	}
	return n
}

func TestPerfSessionLifecycle(t *testing.T) {
	mode := os.Getenv("SAILRY_PERF")
	var duration time.Duration
	turns, switches := 8, 10
	switch mode {
	case "":
		t.Skip("set SAILRY_PERF=quick, full or soak")
	case "quick":
	case "full", "soak":
		turns, switches = 64, 100
		if mode == "soak" {
			var err error
			duration, err = time.ParseDuration(os.Getenv("SAILRY_PERF_DURATION"))
			if err != nil || duration <= 0 {
				t.Fatal("soak requires positive SAILRY_PERF_DURATION")
			}
		}
	default:
		t.Fatal("unknown SAILRY_PERF mode")
	}
	t.Setenv("SAILRY_TELEMETRY", "off")
	turns = sessionPerfPositive(t, "SAILRY_PERF_TURNS", turns)
	switches = sessionPerfPositive(t, "SAILRY_PERF_SWITCHES", switches)
	profile := filepath.Join(t.TempDir(), "profile")
	targets := sessionPerfSeed(t, profile, turns)
	ctrl, transport, stop := sessionPerfStart(t, profile, nil)
	defer stop()
	rt, err := NewWithPreferences(t.Context(), ctrl, preferences.ForStartup(profile))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	p := &sessionPerfUI{rt: rt, link: transport, wake: make(chan struct{}, 1)}
	rt.SetInvalidate(func() {
		select {
		case p.wake <- struct{}{}:
		default:
		}
	})
	p.tester = uitest.Fast(rt.App.View, 1280, 820, "en")
	defer p.tester.Close()
	if rt.App.Sidebar.Selected == targets[0].id {
		targets[0], targets[1] = targets[1], targets[0]
	}
	cold := p.open(t, targets[0])
	log := func(metric string, value float64) { t.Logf("PERF %s %.6f", metric, value) }
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	log("cold_open_ms", ms(cold.latency))
	log("frame_ms", ms(cold.first))
	log("visible_frame_ms", ms(cold.frame))
	log("cold_requests_count", float64(cold.requests))

	p.idle(250 * time.Millisecond)
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	cpu0, ok0 := sessionPerfCPU()
	frames := p.tester.Stats().Frames
	idleStart := time.Now()
	p.idle(time.Second)
	elapsed := time.Since(idleStart)
	cpu1, ok1 := sessionPerfCPU()
	runtime.ReadMemStats(&b)
	log("idle_frames_count", float64(p.tester.Stats().Frames-frames))
	log("idle_alloc_bytes_per_sec", float64(b.TotalAlloc-a.TotalAlloc)/elapsed.Seconds())
	if ok0 && ok1 {
		log("idle_cpu_percent", 100*float64(cpu1-cpu0)/float64(elapsed))
	}

	// Keep the recorder outside both heap snapshots. In soak mode spread
	// samples across the whole interval; still verify every switch.
	limit := switches
	if duration > 0 {
		limit = min(512, switches)
	}
	samples := make([]sessionPerfSample, 0, limit)
	runtime.GC()
	runtime.ReadMemStats(&a)
	g0 := runtime.NumGoroutine()
	started := time.Now()
	count := 0
	var worst time.Duration
	var requests uint64
	// Track high-water samples in constant space, outside timed opens.
	peakHeap, peakG := a.HeapAlloc, g0
	nextProbe := time.Second
	for {
		age := time.Since(started)
		if duration == 0 && count >= switches || duration > 0 && age >= duration && count > 0 {
			break
		}
		s := p.open(t, targets[(count+1)%2])
		worst = max(worst, s.latency)
		requests += s.requests
		if duration > 0 && age >= nextProbe {
			runtime.ReadMemStats(&b)
			peakHeap, peakG = max(peakHeap, b.HeapAlloc), max(peakG, runtime.NumGoroutine())
			nextProbe = age + time.Second
		}
		if len(samples) < limit && (duration == 0 || age >= duration/time.Duration(limit)*time.Duration(len(samples))) {
			samples = append(samples, s)
		}
		count++
		if duration > 0 {
			p.idle(min(100*time.Millisecond, duration-time.Since(started)))
		}
	}
	p.idle(250 * time.Millisecond)
	runtime.ReadMemStats(&b)
	g1 := runtime.NumGoroutine()
	runtime.GC()
	var final runtime.MemStats
	runtime.ReadMemStats(&final)
	runtime.KeepAlive(p)
	for _, s := range samples {
		log("switch_ms", ms(s.latency))
		log("frame_ms", ms(s.first))
		log("visible_frame_ms", ms(s.frame))
		log("requests_per_switch", float64(s.requests))
	}
	log("switch_count", float64(count))
	log("switch_max_ms", ms(worst))
	log("switch_requests_count", float64(requests))
	if duration > 0 {
		log("sampled_heap_peak_bytes", float64(max(peakHeap, b.HeapAlloc)))
		log("sampled_goroutine_peak_count", float64(max(peakG, g1)))
	}
	log("heap_growth_bytes", float64(final.HeapAlloc)-float64(a.HeapAlloc))
	log("goroutine_growth_count", float64(g1-g0))
	log("gc_count", float64(b.NumGC-a.NumGC))
	log("gc_pause_ms", float64(b.PauseTotalNs-a.PauseTotalNs)/1e6)
}
