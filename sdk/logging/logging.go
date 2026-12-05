// Package logging exposes Sailry Harness's privacy-filtered structured
// diagnostic logging channel to downstream products and native modules.
//
// Records emitted here carry the Harness logging target so they flow into
// logs/<application>/current.log and Sentry breadcrumbs while remaining
// strictly subject to Harness's closed field allowlist and disclosure policy.
package logging

import (
	"context"
	"log/slog"

	internalLogging "github.com/sailry/sailry-harness/internal/node/logging"
)

// Emit writes one structured diagnostic record through the active slog default
// handler under Harness's logging target. Non-allowlisted attributes are
// dropped by the handler.
func Emit(level slog.Level, attrs ...slog.Attr) {
	slog.Default().LogAttrs(context.Background(), level, internalLogging.Target, attrs...)
}

// Debug emits a debug-level diagnostic record for area and operation.
func Debug(area, operation string, attrs ...slog.Attr) {
	emitScoped(slog.LevelDebug, area, operation, attrs)
}

// Info emits an info-level diagnostic record for area and operation.
func Info(area, operation string, attrs ...slog.Attr) {
	emitScoped(slog.LevelInfo, area, operation, attrs)
}

// Warn emits a warning-level diagnostic record for area and operation.
func Warn(area, operation string, attrs ...slog.Attr) {
	emitScoped(slog.LevelWarn, area, operation, attrs)
}

// Error emits an error-level diagnostic record for area and operation.
func Error(area, operation string, attrs ...slog.Attr) {
	emitScoped(slog.LevelError, area, operation, attrs)
}

func emitScoped(level slog.Level, area, operation string, attrs []slog.Attr) {
	all := make([]slog.Attr, 0, len(attrs)+2)
	if area != "" {
		all = append(all, Area(area))
	}
	if operation != "" {
		all = append(all, Operation(operation))
	}
	all = append(all, attrs...)
	Emit(level, all...)
}

// Allowlisted attribute constructors matching Harness's closed logging policy.
func Area(v string) slog.Attr      { return slog.String("area", v) }
func Phase(v string) slog.Attr     { return slog.String("phase", v) }
func Operation(v string) slog.Attr { return slog.String("operation", v) }
func Code(v string) slog.Attr      { return slog.String("code", v) }
func Detail(v string) slog.Attr    { return slog.String("detail", v) }
func Reason(v string) slog.Attr    { return slog.String("reason", v) }
func CauseCode(v string) slog.Attr { return slog.String("cause_code", v) }
func Stage(v string) slog.Attr     { return slog.String("stage", v) }
func Count(v int) slog.Attr        { return slog.Int("count", v) }
func Package(v string) slog.Attr   { return slog.String("package", v) }
func Session(v string) slog.Attr   { return slog.String("session", v) }
func Turn(v string) slog.Attr      { return slog.String("turn", v) }
func Request(v string) slog.Attr   { return slog.String("request", v) }
func DurationUs(v int64) slog.Attr { return slog.Int64("duration_us", v) }

// ErrorDetail formats err as a local-only "detail" attribute. The underlying
// logging handler strips control characters and truncates values to 256 runes,
// and never transmits local fields outside the process.
func ErrorDetail(err error) slog.Attr {
	if err == nil {
		return slog.Attr{}
	}
	return Detail(err.Error())
}
