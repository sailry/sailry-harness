package engine

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Measure real elapsed time, independently of provider timestamps and the
// scheduling clock. The desktop measures admission, including queue dwell;
// this span starts with the attempt to claim work and ends before model I/O.
type turnStartup struct {
	started, locked, claimed, published time.Time
	load, input                         time.Duration
}

func (s *turnStartup) observe(turn protocol.TurnID, projection time.Duration, records int, encoded uint64) {
	if s.started.IsZero() {
		return
	}
	elapsed := time.Since(s.started)
	if elapsed >= time.Second {
		logging.Emit(slog.LevelInfo, slog.String("area", "agent"), slog.String("operation", "turn_startup"),
			slog.String("turn", turn.String()), slog.Int64("duration_us", elapsed.Microseconds()),
			slog.String("detail", fmt.Sprintf("lock_ms=%d claim_ms=%d publish_ms=%d load_ms=%d input_ms=%d projection_ms=%d records=%d history_bytes=%d",
				s.locked.Sub(s.started).Milliseconds(), s.claimed.Sub(s.locked).Milliseconds(), s.published.Sub(s.claimed).Milliseconds(),
				s.load.Milliseconds(), s.input.Milliseconds(), projection.Milliseconds(), records, encoded)))
	}
	*s = turnStartup{}
}
