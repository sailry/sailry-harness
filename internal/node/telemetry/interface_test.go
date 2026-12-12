package telemetry

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNativeProbeAnnotatesEveryHangOutcome(t *testing.T) {
	for _, tc := range []struct {
		status, heartbeat string
		replied, measured bool
	}{
		{"replied", "pending", true, true},
		{"replied", "recovered", true, true},
		{"timeout", "pending", false, true},
		{"unavailable", "pending", false, false},
	} {
		t.Run(tc.status+"/"+tc.heartbeat, func(t *testing.T) {
			dir := t.TempDir()
			w := NewWatchdog(WatchdogOptions{Directory: dir, ProbeNativeWindow: func() (bool, bool) { return tc.replied, tc.measured }})
			w.waiting = tc.heartbeat == "pending"
			w.hang()
			raw, err := os.ReadFile(filepath.Join(dir, HangFile))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(raw, []byte("native_window."+tc.status+"\nheartbeat."+tc.heartbeat+"\ngoroutine ")) {
				t.Fatal("missing native dispatch outcome or goroutines")
			}
			assertReduced(t, raw)
		})
	}
}

func TestWatchdogPauseSuppressesModalHangs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir, clock := t.TempDir(), clockwork.NewFakeClock()
	var blocked atomic.Bool
	blocked.Store(true)
	held := make(chan func(), 64)
	w := NewWatchdog(WatchdogOptions{
		Directory: dir,
		Clock:     clock,
		Ping: func(done func()) {
			if blocked.Load() {
				held <- done
				return
			}
			done()
		},
	})
	defer func() {
		blocked.Store(false)
		closeHeld := func() {
			for {
				select {
				case done := <-held:
					done()
				default:
					return
				}
			}
		}
		closeHeld()
		w.Close()
		closeHeld()
	}()
	tick := func(step time.Duration) {
		t.Helper()
		if err := clock.BlockUntilContext(ctx, 1); err != nil {
			t.Fatal("the watchdog stopped ticking")
		}
		clock.Advance(step)
		if err := clock.BlockUntilContext(ctx, 1); err != nil {
			t.Fatal("the watchdog stopped ticking")
		}
	}
	traces := func() int {
		if _, err := os.Stat(filepath.Join(dir, HangFile)); err != nil {
			return 0
		}
		return 1
	}

	w.Visible(true)
	release1 := w.Pause()
	release2 := w.Pause()
	w.Touch()

	for range 15 {
		tick(watchInterval)
	}
	if traces() != 0 {
		t.Fatal("paused watchdog reported a modal hang")
	}
	// Duplicate releases and partial unnesting must keep pause active.
	release1()
	release1()
	for range int(HangAfter/watchInterval) + 2 {
		tick(watchInterval)
	}
	if traces() != 0 {
		t.Fatal("duplicate release or nested pause allowed a hang report")
	}

	release2()
	for range int(HangAfter/watchInterval) - 1 {
		tick(watchInterval)
	}
	if traces() != 0 {
		t.Fatalf("reported before %v after final resume", HangAfter)
	}
	tick(watchInterval)
	if traces() != 1 {
		t.Fatalf("did not report hang %v after modal resume", HangAfter)
	}
}

func TestWatchdogExtendAllowsBoundedWarmupAndStillDetectsDeadlock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir, clock := t.TempDir(), clockwork.NewFakeClock()
	var blocked atomic.Bool
	held := make(chan func(), 64)
	w := NewWatchdog(WatchdogOptions{
		Directory: dir,
		Clock:     clock,
		Ping: func(done func()) {
			if blocked.Load() {
				held <- done
				return
			}
			done()
		},
	})
	settle := func() {
		for {
			select {
			case done := <-held:
				done()
				continue
			default:
			}
			w.mu.Lock()
			waiting := w.waiting
			w.mu.Unlock()
			if !waiting {
				return
			}
			time.Sleep(50 * time.Microsecond)
		}
	}
	defer func() {
		blocked.Store(false)
		settle()
		w.Close()
	}()
	tick := func(step time.Duration) {
		t.Helper()
		if err := clock.BlockUntilContext(ctx, 1); err != nil {
			t.Fatal("the watchdog stopped ticking")
		}
		clock.Advance(step)
		if err := clock.BlockUntilContext(ctx, 1); err != nil {
			t.Fatal("the watchdog stopped ticking")
		}
		if !blocked.Load() {
			settle()
		}
	}
	traces := func() int {
		if _, err := os.Stat(filepath.Join(dir, HangFile)); err != nil {
			return 0
		}
		return 1
	}

	w.Visible(true)
	blocked.Store(true)
	end := w.Extend(15 * time.Second)
	w.Touch()
	for range 10 {
		tick(watchInterval)
	}
	if traces() != 0 {
		t.Fatal("grace period reported a warmup hang too early")
	}
	end()
	end()
	blocked.Store(false)
	settle()
	if traces() != 0 {
		t.Fatal("recovered warmup produced a hang trace")
	}

	// A genuine deadlock exceeding the bounded grace must still report.
	blocked.Store(true)
	_ = w.Extend(15 * time.Second)
	for range 15 {
		tick(watchInterval)
	}
	if traces() != 1 {
		t.Fatal("deadlock past grace window did not report a hang")
	}
}

func TestWatchdogFollowUp(t *testing.T) {
	for _, tc := range []struct {
		name                              string
		recoverEarly, withdraw, stopEarly bool
	}{
		{name: "still blocked"},
		{name: "already recovered", recoverEarly: true},
		{name: "withdrawn consent", withdraw: true},
		{name: "closing between samples", stopEarly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, remote := control(true, false)
			defer c.Close()
			dir, clock := t.TempDir(), clockwork.NewFakeClock()
			held := make(chan func(), 4)
			w := NewWatchdog(WatchdogOptions{
				Directory: dir, Clock: clock, Control: c,
				Ping: func(done func()) { held <- done },
			})
			defer w.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			w.Visible(true)
			w.Touch()
			tick := func() {
				t.Helper()
				if err := clock.BlockUntilContext(ctx, 1); err != nil {
					t.Fatal(err)
				}
				clock.Advance(watchInterval)
				if err := clock.BlockUntilContext(ctx, 1); err != nil {
					t.Fatal(err)
				}
			}
			tick()
			var done func()
			select {
			case done = <-held:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			for range int(HangAfter / watchInterval) {
				tick()
			}
			if tc.withdraw {
				c.Configure(protocol.TelemetrySettings{Errors: false})
				c.Configure(protocol.TelemetrySettings{Errors: true})
			}
			if tc.recoverEarly {
				done()
			}
			if !tc.stopEarly {
				tick()
				if !tc.recoverEarly {
					done()
				}
				tick()
			}
			w.Close()
			c.Close()
			local, err := os.ReadFile(filepath.Join(dir, HangFile))
			if err != nil {
				t.Fatal(err)
			}
			assertReduced(t, local)
			persistent := !tc.recoverEarly && !tc.stopEarly
			follow := []byte("heartbeat.follow_up\n")
			_, extra, found := bytes.Cut(local, follow)
			if found != persistent || found && (!bytes.HasPrefix(extra, []byte("goroutine 1 ")) || bytes.Count(extra, []byte("goroutine ")) != 1) {
				t.Fatal("a persistent hang should add exactly one interface goroutine")
			}
			if !tc.stopEarly {
				duration := "heartbeat.recovered_ms:6000"
				if tc.recoverEarly {
					duration = "heartbeat.recovered_ms:5000"
				}
				if bytes.Count(local, []byte(duration)) != 1 {
					t.Fatalf("missing %s", duration)
				}
			}
			_, reports := remote.sent()
			if tc.withdraw {
				if len(reports) != 0 {
					t.Fatal("a new consent scope received the earlier hang")
				}
				return
			}
			if len(reports) != 1 || bytes.Contains(reports[0], follow) != persistent {
				t.Fatal("expected a single report with the applicable samples")
			}
			assertClean(t, "hang report", reports[0])
		})
	}
}

func TestInterfaceStackComponent(t *testing.T) {
	for _, tc := range []struct{ module, component string }{
		{"github.com/egoist/mygo/internal/gpu/metal", "metal"},
		{"github.com/egoist/mygo/internal/windows", "windows"},
		{"turso.tech/database/tursogo", "turso"},
		{"example.org/user/package", ""},
	} {
		t.Run(tc.module, func(t *testing.T) {
			c, remote := control(true, false)
			raw := "goroutine 1 [running]:\n" + tc.module + ".wait(0xff)\n\t" + plantedPath + ":231 +0x1c4\n"
			c.report("hang", reduce([]byte(raw)))
			c.Close()
			_, reports := remote.sent()
			if len(reports) != 1 {
				t.Fatalf("got %d reports", len(reports))
			}
			assertClean(t, "hang report", reports[0])
			event := productReportEvent(t, reports[0])
			if got, _ := event.Contexts["sailry"]["stack_component"].(string); got != tc.component {
				t.Fatalf("component = %q, want %q", got, tc.component)
			}
		})
	}
}
