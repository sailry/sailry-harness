package telemetry

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/node/logging"
)

// The interface's two failures are kept in the application's log directory
// as reduced traces: every goroutine's state, and each frame's function name
// and line number. A reduced trace has no panic message, no argument, no
// file path and no register.
const (
	HangFile  = "interface-hang.txt"
	CrashFile = "interface-crash.txt"
	// crashOutput receives the runtime's own traceback of a fatal panic. It
	// is reduced and removed at the next launch and never leaves the device.
	crashOutput = "interface-crash.raw"

	watchInterval = time.Second
	// HangAfter is how long the interface thread may leave a heartbeat
	// unanswered before it counts as hung.
	HangAfter = 5 * time.Second
	// watchLinger is how long the heartbeat continues after the interface's
	// last frame. An idle interface is not woken at all.
	watchLinger = 30 * time.Second
	stackLimit  = 4 << 20
)

// crashClasses are the only words a crash's cause is reported in.
var crashClasses = []struct{ prefix, contains, class string }{
	{"panic: ", "nil pointer dereference", "panic.nil_dereference"},
	{"panic: ", "index out of range", "panic.index_out_of_range"},
	{"panic: ", "slice bounds out of range", "panic.slice_out_of_range"},
	{"panic: ", "integer divide by zero", "panic.divide_by_zero"},
	{"panic: ", "interface conversion", "panic.type_assertion"},
	{"panic: ", "nil map", "panic.nil_map"},
	{"panic: ", "closed channel", "panic.closed_channel"},
	{"panic: ", "runtime error", "panic.runtime_error"},
	{"panic: ", "", "panic.other"},
	{"fatal error: ", "concurrent map", "fatal.concurrent_map"},
	{"fatal error: ", "all goroutines are asleep", "fatal.deadlock"},
	{"fatal error: ", "out of memory", "fatal.out_of_memory"},
	{"fatal error: ", "stack overflow", "fatal.stack_overflow"},
	{"fatal error: ", "", "fatal.other"},
	{"[signal ", "", "signal"},
	{"SIG", "", "signal"},
}

// reduce rewrites a Go traceback as goroutine headers and "function:line"
// frames. Whatever precedes the first goroutine, a panic's message included,
// becomes one word of crashClasses.
func reduce(raw []byte) []byte {
	var out bytes.Buffer
	class, started := "", false
	lines := strings.Split(string(raw), "\n")
	for index := 0; index < len(lines); index++ {
		line := strings.TrimRight(lines[index], "\r")
		if rest, found := strings.CutPrefix(line, "goroutine "); found && strings.HasSuffix(line, "]:") {
			if !started && class != "" {
				out.WriteString(class + "\n")
			}
			started = true
			out.WriteString("goroutine")
			id, _, _ := strings.Cut(rest, " ")
			if _, err := strconv.ParseUint(id, 10, 64); err == nil {
				out.WriteString(" " + id)
			}
			if at := strings.LastIndex(rest, "["); at >= 0 {
				if state := strings.TrimSuffix(rest[at+1:], "]:"); words(state) {
					out.WriteString(" [" + state + "]")
				}
			}
			out.WriteByte('\n')
			continue
		}
		if !started {
			// A panic raised while another unwinds follows it, indented:
			// the last one named is the one that ended the process.
			header := strings.TrimSpace(line)
			for _, known := range crashClasses {
				if strings.HasPrefix(header, known.prefix) && strings.Contains(header, known.contains) {
					if class == "" || known.class != "signal" {
						class = known.class
					}
					break
				}
			}
			continue
		}
		if line == "" {
			out.WriteByte('\n')
			continue
		}
		if line[0] == '\t' || line[0] == ' ' {
			continue
		}
		name, prefix := line, ""
		if rest, found := strings.CutPrefix(line, "created by "); found {
			name, _, _ = strings.Cut(rest, " in goroutine ")
			prefix = "created by "
		} else if at := strings.LastIndexByte(line, '('); at > 0 {
			name = line[:at]
		} else {
			// Registers and notes that follow a signal's goroutines.
			continue
		}
		if strings.ContainsRune(name, ' ') {
			continue
		}
		if !symbol(name) || strings.ContainsAny(name, ":,;!?'") {
			name = "unknown"
		}
		number := "0"
		if index+1 < len(lines) && strings.HasPrefix(lines[index+1], "\t") {
			// "<file>:<line> +0x<offset>"; the file may hold spaces.
			location := strings.TrimRight(lines[index+1], "\r")
			if at := strings.LastIndex(location, " +0x"); at >= 0 {
				location = location[:at]
			}
			if at := strings.LastIndexByte(location, ':'); at >= 0 {
				if _, err := strconv.ParseUint(strings.TrimSpace(location[at+1:]), 10, 31); err == nil {
					number = strings.TrimSpace(location[at+1:])
				}
			}
		}
		out.WriteString(prefix + name + ":" + number + "\n")
	}
	if !started && class != "" {
		out.WriteString(class)
	}
	return append(bytes.TrimRight(out.Bytes(), "\n"), '\n')
}

// words reports whether a goroutine state is the runtime's own wording:
// letters, digits, spaces and commas.
func words(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for _, b := range []byte(value) {
		if !(b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == ' ' || b == ',') {
			return false
		}
	}
	return true
}

// trace reads a reduced trace: its class, when it has one, and the frames of
// the wanted goroutine, oldest first as a report lists them. A trace without
// that goroutine gives its first one.
func trace(reduced []byte, wanted string) (class string, frames *sentry.Stacktrace) {
	frames = &sentry.Stacktrace{Frames: []sentry.Frame{}}
	block, chosen := 0, false
	for line := range strings.SplitSeq(string(reduced), "\n") {
		if strings.HasPrefix(line, "goroutine") {
			if chosen {
				break
			}
			block++
			if line == wanted || strings.HasPrefix(line, wanted+" ") {
				frames.Frames, chosen = frames.Frames[:0], true
			}
			continue
		}
		if block == 0 {
			if line != "" {
				class = line
			}
			continue
		}
		if block > 1 && !chosen || line == "" || strings.HasPrefix(line, "created by ") {
			continue
		}
		at := strings.LastIndexByte(line, ':')
		if at < 0 || len(frames.Frames) >= keptFrames {
			continue
		}
		number, _ := strconv.Atoi(line[at+1:])
		frame := sentry.Frame{Function: line[:at], Lineno: number}
		// A function is "<import path>.<name>": the package ends at the
		// first dot after the last slash.
		if dot := strings.IndexByte(line[strings.LastIndexByte(line[:at], '/')+1:at], '.'); dot >= 0 {
			cut := strings.LastIndexByte(line[:at], '/') + 1 + dot
			frame.Module, frame.Function = line[:cut], line[cut+1:at]
		}
		if _, inside := isReportModule(frame.Module); inside {
			frame.InApp = true
		}
		frames.Frames = append(frames.Frames, frame)
	}
	for left, right := 0, len(frames.Frames)-1; left < right; left, right = left+1, right-1 {
		frames.Frames[left], frames.Frames[right] = frames.Frames[right], frames.Frames[left]
	}
	return class, frames
}

// report sends one interface failure while error reports are on, under the
// same hourly limit as every other report. kind is "hang" or "crash".
func (c *Control) report(kind string, reduced []byte) {
	if send := c.prepareReport(kind, reduced); send != nil {
		send(reduced)
	}
}

// Snapshot the original timestamp, stack, breadcrumbs and consent before the
// follow-up. A later opt-in must never authorize an earlier hang.
func (c *Control) prepareReport(kind string, reduced []byte) func([]byte) {
	if c == nil {
		return nil
	}
	wanted := ""
	if kind == "hang" {
		wanted = "goroutine 1"
	}
	class, frames := trace(reduced, wanted)
	if kind == "hang" {
		class = "unresponsive"
	} else if class == "" {
		class = "unknown"
	}
	c.mu.Lock()
	if !c.errorsLocked() || c.closing {
		c.mu.Unlock()
		return nil
	}
	area := "interface"
	if c.application == "host" && kind == "crash" {
		area = "host"
	}
	event := c.eventLocked(kind, logging.Fields{"area": area, "operation": kind, "code": class}, frames)
	// These are observed stack components, not inferred causes. They are
	// intentionally excluded from the grouping key.
	for _, frame := range frames.Frames {
		switch frame.Module {
		case "github.com/egoist/mygo/internal/gpu/metal", "github.com/egoist/mygo/internal/gpu/d3d11", "github.com/egoist/mygo/internal/gpu/gl":
			event.Contexts["sailry"]["stack_component"] = filepath.Base(frame.Module)
		case "github.com/egoist/mygo/internal/windows":
			event.Contexts["sailry"]["stack_component"] = "windows"
		case "turso.tech/database/tursogo":
			event.Contexts["sailry"]["stack_component"] = "turso"
		}
	}
	scope := c.errorScope
	c.mu.Unlock()
	return func(payload []byte) {
		c.mu.Lock()
		if c.closing || scope.Err() != nil || c.inFlight >= reportsInFlight || !c.admitLocked(event.Fingerprint[0], time.Now()) {
			c.mu.Unlock()
			return
		}
		event.Attachments = []*sentry.Attachment{{Filename: "goroutines.txt", ContentType: "text/plain", Payload: payload}}
		c.inFlight++
		c.reports.Add(1)
		c.mu.Unlock()
		go func() {
			defer c.reports.Done()
			c.mu.Lock()
			allowed := c.errorsLocked() && scope.Err() == nil
			c.mu.Unlock()
			if allowed {
				c.send(scope, event)
			}
			c.mu.Lock()
			c.inFlight--
			c.mu.Unlock()
		}()
	}
}

// Crash is the reduced trace of the fatal panic that ended the previous run.
type Crash struct{ reduced []byte }

// CatchCrashes makes the runtime copy a fatal panic's traceback into the
// application's log directory, besides printing it and exiting as before.
// MyGo offers no hook that recovers a panic on the interface thread or in an
// interface callback, so the process still ends; the next launch calls this
// again, which reduces the copy into CrashFile, removes the copy and returns
// the reduced trace for ReportCrash. It returns nil when the previous run
// did not crash.
func CatchCrashes(directory string) (*Crash, error) {
	output := filepath.Join(directory, crashOutput)
	var crash *Crash
	// Bound recovery memory even when the runtime wrote a very large dump.
	var raw []byte
	if previous, err := os.Open(output); err == nil {
		raw, err = io.ReadAll(io.LimitReader(previous, stackLimit))
		_ = previous.Close()
		if err != nil {
			return nil, err
		}
	}
	if len(raw) > 0 {
		crash = &Crash{reduced: reduce(raw)}
		if err := os.WriteFile(filepath.Join(directory, CrashFile), crash.reduced, 0o600); err != nil {
			return nil, err
		}
	}
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return crash, err
	}
	defer file.Close()
	return crash, debug.SetCrashOutput(file, debug.CrashOptions{})
}

// ReportCrash sends the previous run's crash once, while error reports are
// on. While they are off the trace stays in the log directory only.
func (c *Control) ReportCrash(crash *Crash) {
	if crash != nil {
		c.report("crash", crash.reduced)
	}
}

// WatchdogOptions configures a Watchdog.
type WatchdogOptions struct {
	// Ping runs done on the interface thread without drawing anything. It
	// may block until done has run.
	Ping func(done func())
	// ProbeNativeWindow samples native message dispatch after a hang stack
	// is captured. A bounded probe returns (replied, measured).
	ProbeNativeWindow func() (bool, bool)
	// Directory is the application's log directory.
	Directory string
	// Control sends the report; nil sends nothing.
	Control *Control
	// Clock is the real clock by default.
	Clock clockwork.Clock
}

// Watchdog notices an interface thread that stops answering. While the
// interface draws frames, and for watchLinger after its last one, it asks
// the thread for a heartbeat every second. A heartbeat left unanswered for
// HangAfter while a window is visible and the system is awake is one hang:
// every goroutine's reduced trace is written to HangFile, and reported once
// while error reports are on. A second without the watchdog's own tick (the
// system slept, a debugger stopped the process) restarts the measurement
// instead. An idle interface has no heartbeat and no timer.
type Watchdog struct {
	options WatchdogOptions

	mu        sync.Mutex
	visible   bool
	suspended bool
	paused    int
	closed    bool
	running   bool
	touched   time.Time
	// pending is when the unanswered heartbeat was asked for, or when the
	// measurement last restarted.
	pending   time.Time
	waiting   bool
	hungSince time.Time     // start of the heartbeat that crossed HangAfter
	recovered time.Duration // elapsed heartbeat time, drained on the watchdog thread
	graceSeq  uint64
	grace     map[uint64]time.Time
	stop      chan struct{}
	done      sync.WaitGroup
}

// NewWatchdog returns a stopped watchdog; Touch starts it.
func NewWatchdog(options WatchdogOptions) *Watchdog {
	if options.Clock == nil {
		options.Clock = clockwork.NewRealClock()
	}
	return &Watchdog{options: options, stop: make(chan struct{})}
}

// Touch records interface activity: a frame was drawn.
func (w *Watchdog) Touch() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.touched = w.options.Clock.Now()
	if w.running || w.closed {
		return
	}
	w.running = true
	w.done.Add(1)
	go w.watch()
}

// Visible records whether any window is on screen.
func (w *Watchdog) Visible(visible bool) {
	w.mu.Lock()
	w.visible = visible
	w.mu.Unlock()
}

// Suspended records whether the system is asleep.
func (w *Watchdog) Suspended(suspended bool) {
	w.mu.Lock()
	w.suspended = suspended
	w.mu.Unlock()
}

// Pause increments the modal pause count while an OS-owned loop (such as a
// native dialog) blocks the interface thread, returning a release callback.
func (w *Watchdog) Pause() func() {
	if w == nil {
		return func() {}
	}
	w.mu.Lock()
	w.paused++
	w.mu.Unlock()
	var released bool
	return func() {
		w.mu.Lock()
		if released {
			w.mu.Unlock()
			return
		}
		released = true
		w.paused--
		if w.paused == 0 {
			w.pending = w.options.Clock.Now()
		}
		w.mu.Unlock()
	}
}

// Extend adds a bounded grace window for expected long warmup work (such as
// first-frame GPU shader compilation), returning a release callback.
func (w *Watchdog) Extend(limit time.Duration) func() {
	if w == nil || limit <= 0 {
		return func() {}
	}
	w.mu.Lock()
	if w.grace == nil {
		w.grace = make(map[uint64]time.Time)
	}
	w.graceSeq++
	id := w.graceSeq
	w.grace[id] = w.options.Clock.Now().Add(limit)
	w.mu.Unlock()
	var released bool
	return func() {
		w.mu.Lock()
		if released {
			w.mu.Unlock()
			return
		}
		released = true
		if _, active := w.grace[id]; active {
			delete(w.grace, id)
			if len(w.grace) == 0 && w.waiting {
				w.pending = w.options.Clock.Now()
			}
		}
		w.mu.Unlock()
	}
}

func (w *Watchdog) inGraceLocked(now time.Time) bool {
	active := false
	for id, deadline := range w.grace {
		if now.Before(deadline) {
			active = true
		} else {
			delete(w.grace, id)
		}
	}
	return active
}

// Close stops the heartbeat.
func (w *Watchdog) Close() {
	w.mu.Lock()
	already := w.closed
	w.closed = true
	stop := w.stop
	w.mu.Unlock()
	if !already && stop != nil {
		close(stop)
	}
	w.done.Wait()
}

func (w *Watchdog) watch() {
	defer w.done.Done()
	clock := w.options.Clock
	last := clock.Now()
	var followUp func([]byte)
	flush := func(sample bool) {
		w.mu.Lock()
		elapsed := w.recovered
		w.recovered = 0
		sample = followUp != nil && sample && w.waiting && !w.closed && w.visible &&
			!w.suspended && w.paused == 0 && !w.inGraceLocked(clock.Now())
		w.mu.Unlock()

		var supplement []byte
		if sample {
			supplement = mainSample()
			// The UI might have resumed while the runtime stopped the world.
			w.mu.Lock()
			if !w.waiting {
				supplement = nil
				elapsed, w.recovered = w.recovered, 0
			}
			w.mu.Unlock()
		}
		if elapsed > 0 {
			supplement = append(supplement, "heartbeat.recovered_ms:"...)
			supplement = strconv.AppendInt(supplement, elapsed.Milliseconds(), 10)
			supplement = append(supplement, '\n')
		}
		if len(supplement) != 0 {
			// Never recreate a deleted trace or block the UI on disk writes.
			if f, err := os.OpenFile(filepath.Join(w.options.Directory, HangFile), os.O_APPEND|os.O_WRONLY, 0); err == nil {
				_, _ = f.Write(supplement)
				_ = f.Close()
			}
		}
		if followUp != nil {
			followUp(supplement)
			followUp = nil
		}
	}
	defer flush(false)
	for {
		timer := clock.NewTimer(watchInterval)
		select {
		case <-timer.Chan():
		case <-w.stop:
			timer.Stop()
			w.mu.Lock()
			w.running = false
			w.mu.Unlock()
			return
		}
		now := clock.Now()
		stalled := now.Sub(last) >= 2*watchInterval
		last = now
		flush(!stalled)

		w.mu.Lock()
		if w.closed {
			w.running = false
			w.mu.Unlock()
			return
		}
		if stalled || w.suspended || w.paused > 0 || !w.visible {
			// Not the interface's fault: measure again from here.
			w.pending = now
		}
		switch {
		case !w.waiting && now.Sub(w.touched) >= watchLinger:
			w.running = false
			w.mu.Unlock()
			return
		case !w.waiting:
			w.waiting, w.pending = true, now
			w.mu.Unlock()
			go w.options.Ping(func() {
				w.mu.Lock()
				w.waiting = false
				if !w.hungSince.IsZero() {
					w.recovered = clock.Now().Sub(w.hungSince)
					w.hungSince = time.Time{}
				}
				w.mu.Unlock()
			})
		case w.hungSince.IsZero() && !w.inGraceLocked(now) && now.Sub(w.pending) >= HangAfter:
			w.hungSince = w.pending
			w.mu.Unlock()
			followUp = w.hang()
			// Writing the trace took time the interface is not charged for.
			last = clock.Now()
		default:
			w.mu.Unlock()
		}
	}
}

// hang saves the trace immediately. The next tick completes the one report
// with a second sample only when the same heartbeat is still pending.
func (w *Watchdog) hang() func([]byte) {
	buffer := make([]byte, stackLimit)
	reduced := reduce(buffer[:runtime.Stack(buffer, true)])
	send := w.options.Control.prepareReport("hang", reduced)
	if probe := w.options.ProbeNativeWindow; probe != nil {
		status := "native_window.unavailable\n"
		if replied, measured := probe(); measured {
			status = "native_window.timeout\n"
			if replied {
				status = "native_window.replied\n"
			}
		}
		// The interface may have recovered since the stack was taken. This
		// watch loop cannot post a new heartbeat until hang returns.
		w.mu.Lock()
		waiting := w.waiting
		w.mu.Unlock()
		if waiting {
			status += "heartbeat.pending\n"
		} else {
			status += "heartbeat.recovered\n"
		}
		reduced = append([]byte(status), reduced...)
	}
	// A trace that cannot be kept is still reported.
	_ = os.WriteFile(filepath.Join(w.options.Directory, HangFile), reduced, 0o600)
	if send != nil {
		return func(supplement []byte) { send(append(reduced, supplement...)) }
	}
	// A follow-up is still useful locally when telemetry is off.
	return func([]byte) {}
}

// mainSample retains only the interface goroutine. Taking another full
// attachment would duplicate unrelated goroutines and increase report size.
func mainSample() []byte {
	buffer := make([]byte, stackLimit)
	raw := buffer[:runtime.Stack(buffer, true)]
	const header = "goroutine 1 "
	if !bytes.HasPrefix(raw, []byte(header)) {
		start := bytes.Index(raw, []byte("\n"+header))
		if start < 0 {
			return nil
		}
		raw = raw[start+1:]
	}
	main, _, _ := bytes.Cut(raw, []byte("\n\n"))
	return append([]byte("\nheartbeat.follow_up\n"), reduce(main)...)
}
