package engine

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"time"

	"github.com/sailry/sailry-harness/internal/node/logging"
)

func observePublication(caller, owner uintptr, wait, held time.Duration) {
	if wait < time.Second && held < time.Second {
		return
	}
	detail := fmt.Sprintf("holder=%s wait_us=%d hold_us=%d", publicationSite(caller), wait.Microseconds(), held.Microseconds())
	// Several holders can pass during one wait. This is only the owner seen
	// at entry, not necessarily responsible for the whole delay.
	if wait >= time.Second && owner != 0 {
		detail += " owner_at_entry=" + publicationSite(owner)
	}
	logging.Emit(slog.LevelInfo, slog.String("area", "agent"), slog.String("operation", "slow_publication"),
		slog.Int64("duration_us", (wait+held).Microseconds()), slog.String("detail", detail))
}

func publicationSite(pc uintptr) string {
	frame, _ := runtime.CallersFrames([]uintptr{pc}).Next()
	return fmt.Sprintf("%s:%d", filepath.Base(frame.File), frame.Line)
}
