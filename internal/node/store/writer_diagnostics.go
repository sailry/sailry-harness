package store

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"time"

	"github.com/sailry/sailry-harness/internal/node/logging"
)

// Only the writer records these stages. Sending the result on job.done makes
// them visible to the caller, which logs after releasing its storage lease.
type writeTiming struct {
	admitted                   time.Time
	begin, savepoint, callback time.Duration
	batchWait, commit, settle  time.Duration
	batchSize                  int
}

func observeWrite(started, acquired time.Time, job *writeJob) {
	finished := time.Now()
	elapsed := finished.Sub(started)
	if elapsed < time.Second {
		return
	}
	timing := writeTiming{admitted: acquired}
	if job != nil {
		timing = job.timing
		if timing.admitted.IsZero() {
			// An abandoned send waited until cancellation.
			timing.admitted = finished
		}
	}
	_, file, line, _ := runtime.Caller(2) // deferred by Handle.Write
	logging.Emit(slog.LevelInfo, slog.String("area", "storage"), slog.String("operation", "slow_write"),
		slog.Int64("duration_us", elapsed.Microseconds()),
		slog.String("detail", fmt.Sprintf("caller=%s:%d acquire_us=%d queue_us=%d begin_us=%d savepoint_us=%d callback_us=%d batch_wait_us=%d commit_us=%d settle_us=%d batch_size=%d",
			filepath.Base(file), line, acquired.Sub(started).Microseconds(), timing.admitted.Sub(acquired).Microseconds(),
			timing.begin.Microseconds(), timing.savepoint.Microseconds(), timing.callback.Microseconds(),
			timing.batchWait.Microseconds(), timing.commit.Microseconds(), timing.settle.Microseconds(), timing.batchSize)))
}
