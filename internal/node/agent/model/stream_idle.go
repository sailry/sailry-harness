package model

import (
	"context"
	"time"
)

type streamIdleKey struct{}

// WithStreamIdle limits silence before the first stream part and between
// parts of each attempt. Cooldown, queue and backoff waits are excluded.
func WithStreamIdle(ctx context.Context, idle time.Duration) context.Context {
	return context.WithValue(ctx, streamIdleKey{}, idle)
}

func streamIdleTimer(ctx context.Context, cancel context.CancelFunc) (*time.Timer, time.Duration) {
	idle, _ := ctx.Value(streamIdleKey{}).(time.Duration)
	if idle <= 0 {
		return nil, 0
	}
	return time.AfterFunc(idle, cancel), idle
}
