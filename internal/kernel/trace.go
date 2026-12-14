package kernel

import (
	"encoding/json"
	"log/slog"
	"os"
	"sync"
	"time"
)

// TraceStep uses opaque diagnostic IDs. Never attach text, credentials,
// tool arguments, event payloads or error messages to this format.
type TraceStep struct {
	Turn    string        `json:"turn"`
	Phase   string        `json:"phase"`
	Owner   string        `json:"owner"`
	Elapsed time.Duration `json:"elapsedNs"`
	Failed  bool          `json:"failed"`
}

// Delivery records an actual dispatch, independently of startup snapshots.
type Delivery struct {
	Name     string        `json:"name"`
	Owner    string        `json:"owner,omitempty"`
	Listener string        `json:"listener,omitempty"`
	Order    int           `json:"order"`
	Isolated bool          `json:"isolated,omitempty"`
	Elapsed  time.Duration `json:"elapsedNs"`
	Failed   bool          `json:"failed"`
}

type traceWriter struct {
	mu   sync.Mutex
	file *os.File
	enc  *json.Encoder
}

func openTrace(prefix string) *traceWriter {
	dir := os.Getenv("SAILRY_TRACE_DIR")
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		slog.Warn("cannot create trace directory", "error", err)
		return nil
	}
	f, err := os.CreateTemp(dir, prefix+"-*.jsonl")
	if err != nil {
		slog.Warn("cannot open diagnostic trace", "error", err)
		return nil
	}
	return &traceWriter{file: f, enc: json.NewEncoder(f)}
}
func (w *traceWriter) write(record any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return
	}
	if err := w.enc.Encode(record); err != nil {
		_ = w.file.Close()
		w.file = nil
		slog.Warn("diagnostic trace stopped", "error", err)
	}
}
func (w *traceWriter) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		if err := w.file.Close(); err != nil {
			slog.Warn("cannot close trace", "error", err)
		}
		w.file = nil
	}
}

// TurnTrace is scoped to a native turn and safe for parallel tool calls.
type TurnTrace struct {
	writer *traceWriter
	id     string
}

func OpenTurnTrace(id string) *TurnTrace {
	if w := openTrace("turn"); w != nil {
		return &TurnTrace{w, id}
	}
	return nil
}
func (t *TurnTrace) Close() {
	if t != nil {
		t.writer.close()
	}
}
func (t *TurnTrace) Begin(phase, owner string) func(bool) {
	if t == nil {
		return ignoreResult
	}
	start := time.Now()
	return func(failed bool) {
		t.writer.write(TraceStep{Turn: t.id, Phase: phase, Owner: owner, Elapsed: time.Since(start), Failed: failed})
	}
}
func ignoreResult(bool) {}

func (k *Kit) traceEvents() {
	if w := openTrace("deliveries"); w != nil {
		if !k.bus.trace.CompareAndSwap(nil, w) {
			w.close()
			return
		}
		k.trace = w
	}
}

func (b *EventBus) beginDelivery(name string, index int, l eventListener) func(error) {
	w := b.trace.Load()
	if w == nil {
		return ignoreDelivery
	}
	start := time.Now()
	return func(err error) {
		w.write(Delivery{Name: name, Owner: l.owner, Listener: l.name, Order: index + 1, Isolated: l.isolate, Elapsed: time.Since(start), Failed: err != nil})
	}
}
func ignoreDelivery(error) {}
