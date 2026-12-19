package link

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"syscall"
	"time"
)

// A single owner (the reservation worker, share session or outgoing dial
// token) tracks each outage. Do not emit every backoff attempt.
type linkOutage struct {
	seen map[[3]string]bool
}

func (o *linkOutage) failed(ctx context.Context, operation, stage, reason string, since time.Time) {
	// A single outage can alternate between timeout and transport failures.
	// Keep the first report for each bounded classification until recovery.
	key := [3]string{operation, stage, reason}
	if ctx.Err() != nil || o.seen[key] {
		return
	}
	if o.seen == nil {
		o.seen = make(map[[3]string]bool)
	}
	o.seen[key] = true
	// The process logging handler routes "sailry" records to the configured
	// reporter. Never pass peer IDs, multiaddrs, tickets or raw errors.
	code := "unavailable"
	if reason == "http_429" {
		code = "busy"
	}
	slog.LogAttrs(ctx, slog.LevelError, "sailry",
		slog.String("area", "link"), slog.String("operation", operation),
		slog.String("phase", "failed"), slog.String("code", code),
		slog.String("stage", stage), slog.String("reason", reason),
		slog.Int64("duration_us", time.Since(since).Microseconds()))
}

func linkFailureReason(err error) string {
	var dns *net.DNSError
	var networkErr net.Error
	switch {
	case errors.As(err, &dns):
		return "dns"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkErr) && networkErr.Timeout():
		return "timeout"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "unreachable"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "reset"
	case errors.Is(err, net.ErrClosed), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "closed"
	default:
		return "transport"
	}
}
