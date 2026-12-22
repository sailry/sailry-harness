package model

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cenkalti/backoff/v5"
	"github.com/sailry/sailry-harness/internal/node/agent/clock"
)

const (
	retryWaitBudget            = 10 * time.Minute
	mainTCPDialTimeoutAttempts = 3
	statusOriginTimeout        = 524
)

type retryPolicy struct {
	schedule       backoff.ExponentialBackOff
	waited         time.Duration
	dialTimeouts   uint64
	emptyResponses uint64
	httpRetried    bool
	originDeadline time.Time
	retryAt        time.Time
	quotaDeadline  time.Time
	watchReplay    bool
	// nativeResends counts the provider errors of a native compaction, which
	// share its quick resend whatever waits came between them.
	nativeResends uint64
}

// nativeRetries is the quick resend a native compaction gets for a provider
// error before Sailry's own summary replaces it. A rate limit, overload, spent
// balance or refused account waits as other requests do, since the summary
// would meet it too.
const nativeRetries = 1

func newRetryPolicy() retryPolicy {
	// Most transient failures clear at once, so the first resend is quick.
	// Rate limits and overload share the schedule: a provider that needs a
	// slower pace says so through its wait hint.
	policy := retryPolicy{
		schedule: backoff.ExponentialBackOff{InitialInterval: 300 * time.Millisecond, RandomizationFactor: 0.2, Multiplier: 2, MaxInterval: 30 * time.Second},
	}
	policy.schedule.Reset()
	return policy
}

// A received HTTP rejection gets one resend even when its diagnosis is not
// transient. It shares the request's budgets, not its exponential schedule.
func (policy *retryPolicy) takeHTTPRetry(attempt Attempt) bool {
	if policy.httpRetried || attempt.Index >= MainRetries || attempt.Failure.Kind == Cancelled ||
		attempt.Status == nil || *attempt.Status < 400 || *attempt.Status >= 600 {
		return false
	}
	policy.httpRetried = true
	policy.dialTimeouts = 0
	return true
}

func (policy *retryPolicy) limit(purpose Purpose, attempt Attempt, streamed bool) uint64 {
	if purpose == NativePurpose && attempt.Failure.nativeFallback() {
		policy.nativeResends++
		return min(MainRetries, attempt.Index+nativeRetries+1-policy.nativeResends)
	}
	if purpose == Main && attempt.Failure.tcpDialTimeout && !streamed && attempt.RequestSentUs == nil && attempt.Status == nil {
		policy.dialTimeouts++
		return min(MainRetries, attempt.Index+mainTCPDialTimeoutAttempts-policy.dialTimeouts)
	}
	policy.dialTimeouts = 0
	if attempt.Failure.EmptyResponse {
		// At most three empty resends, sharing the same ceiling as transport failures.
		policy.emptyResponses++
		return min(MainRetries, attempt.Index+4-policy.emptyResponses)
	}
	if attempt.Status != nil && *attempt.Status == statusOriginTimeout {
		if !policy.originDeadline.IsZero() {
			return attempt.Index
		}
		policy.originDeadline = attempt.RequestStarted.Add(retryWaitBudget)
		return min(MainRetries, attempt.Index+1)
	}
	return MainRetries
}

func (policy *retryPolicy) fits(ctx context.Context, attempt Attempt, now time.Time, delay time.Duration) bool {
	deadline, bounded := ctx.Deadline()
	if policy.originDeadline.IsZero() {
		return !bounded || delay < deadline.Sub(now)
	}
	// An origin timeout has already consumed wall time. Later failures on the
	// same request share the remaining window, even if the HTTP status changes.
	remaining := policy.originDeadline.Sub(now)
	if bounded {
		remaining = min(remaining, deadline.Sub(now))
	}
	return delay < remaining && attempt.Finished.Sub(attempt.Started) < remaining-delay
}

// After a gateway failure or truncation, SSE heartbeats do not prove the replay is
// making progress. Productive streams keep their ordinary transport idle timer.
func (policy *retryPolicy) firstOutputTimer(start time.Time, cancel context.CancelFunc) (*time.Timer, time.Duration) {
	if !policy.originDeadline.IsZero() {
		return time.AfterFunc(max(0, policy.originDeadline.Sub(start)), cancel), 0
	}
	if policy.watchReplay {
		remaining := retryWaitBudget - policy.waited
		if remaining <= 0 {
			return time.AfterFunc(0, cancel), 0
		}
		idle := min(stallTimeout, remaining)
		return time.AfterFunc(idle, cancel), idle
	}
	return nil, 0
}

func (policy *retryPolicy) next(ctx context.Context, attempt Attempt, now time.Time) (time.Duration, bool) {
	// An expired transport watchdog spent this interval waiting for bytes.
	// Only charge it if the attempt never produced model output.
	if attempt.FirstToken == nil {
		policy.waited += attempt.Failure.streamIdle
	}
	delay := policy.schedule.InitialInterval
	if attempt.Failure.Retryable() {
		// The library caps the nominal interval, before jitter. Keep our actual
		// local wait within its cap; a provider's minimum may still exceed it.
		delay = min(policy.schedule.NextBackOff(), policy.schedule.MaxInterval)
	}
	hint := retryHint(attempt.Failure, now)
	if attempt.Failure.quotaWindow {
		// A spent account without a reset time must not spin. The user
		// can resume it explicitly when the account is available again.
		if hint <= 0 {
			return 0, false
		}
		if !policy.quotaDeadline.IsZero() {
			delay = max(delay, hint)
			policy.retryAt = now.Add(delay)
			return delay, policy.retryAt.Before(policy.quotaDeadline) && policy.fits(ctx, attempt, now, delay)
		}
	}
	delay = max(delay, hint)
	gatewayRetry := attempt.Status != nil && *attempt.Status == http.StatusServiceUnavailable && attempt.Failure.Retryable()
	policy.retryAt = time.Time{}
	if !policy.originDeadline.IsZero() || hint > 0 && gatewayRetry || attempt.Failure.truncated {
		// The previous stream has already ended. Time spent cancelling
		// speculative reads and committing its retry counts toward backoff.
		policy.retryAt = now.Add(delay)
	}
	policy.watchReplay = policy.watchReplay || gatewayRetry || attempt.Failure.truncated
	// Never shorten the provider's minimum to fit the remaining budget.
	remaining := retryWaitBudget - policy.waited
	return delay, remaining > 0 && delay <= remaining && policy.fits(ctx, attempt, now, delay)
}

func (policy *retryPolicy) wait(ctx context.Context, timer clock.Clock, attempt Attempt) (bool, error) {
	delay := *attempt.RetryDelay
	// Persisting the retry also lets time pass toward the gateway's minimum.
	now := timer.Now()
	if !policy.retryAt.IsZero() {
		delay = max(0, policy.retryAt.Sub(now))
	}
	if !policy.fits(ctx, attempt, now, delay) {
		return false, ctx.Err()
	}
	if err := timer.Sleep(ctx, delay); err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if attempt.Failure.quotaWindow && !policy.quotaDeadline.IsZero() {
		now := timer.Now()
		return now.Before(policy.quotaDeadline) && policy.fits(ctx, attempt, now, 0), nil
	}
	policy.waited += delay
	return policy.fits(ctx, attempt, timer.Now(), 0), nil
}

// waitAttemptSlot checks Retry-After on both sides of the slot wait. A sibling
// can publish a cooldown while the request is queued; in that case, give back
// the slot before waiting out the new window.
func (policy *retryPolicy) waitAttemptSlot(ctx context.Context, timer clock.Clock, cooldowns *Cooldowns, key string, retry bool, refresh func() error) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ready, err := policy.waitCooldown(ctx, timer, cooldowns, key)
		if err != nil {
			return nil, err
		}
		if !ready {
			return nil, &Failure{Kind: RateLimited, Message: "Rate limit cooldown exceeds remaining retry wait budget", WaitExhausted: true}
		}
		// A login can block until the controller renews it. Do not hold an
		// in-flight slot while waiting for that renewal.
		if refresh != nil && (retry || policy.waited > 0) {
			if err := refresh(); err != nil {
				return nil, err
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		release, ready, err := policy.waitConcurrencySlot(ctx, timer, cooldowns, key)
		if err != nil {
			return nil, err
		}
		if !ready {
			return nil, &Failure{Kind: RateLimited, Message: "Concurrency wait exceeds remaining retry wait budget", WaitExhausted: true}
		}
		if err := ctx.Err(); err != nil {
			release()
			return nil, err
		}
		// Login and queued requests can outlive the gateway retry window.
		// Check before dispatch even when a slot was immediately available.
		if !policy.originDeadline.IsZero() && !timer.Now().Before(policy.originDeadline) {
			release()
			return nil, &Failure{Kind: Network, Message: "Model retry window expired after HTTP 524", WaitExhausted: true}
		}
		if cooldowns == nil || key == "" {
			return release, nil
		}
		if _, active := cooldowns.Until(key, timer.Now()); !active {
			return release, nil
		}
		release()
	}
}

// waitCooldown waits out an active credential-wide rate-limit cooldown before
// sending an attempt so concurrent requests sharing the same credential do not
// bypass an in-progress Retry-After window.
func (policy *retryPolicy) waitCooldown(ctx context.Context, timer clock.Clock, cooldowns *Cooldowns, key string) (bool, error) {
	if cooldowns == nil || key == "" {
		return true, nil
	}
	var lastUntil time.Time
	for {
		now := timer.Now()
		var until time.Time
		var stagger time.Duration
		var active bool
		if lastUntil.IsZero() {
			until, stagger, active = cooldowns.WaitWindow(key, now)
		} else {
			until, active = cooldowns.Until(key, now)
			if active && !until.Equal(lastUntil) {
				until, stagger, active = cooldowns.WaitWindow(key, now)
			}
		}
		if !active || !until.After(now) {
			return true, nil
		}
		lastUntil = until
		base := until.Sub(now)
		deadline, bounded := ctx.Deadline()
		remaining := retryWaitBudget - policy.waited
		if remaining <= 0 || base > remaining || bounded && base >= deadline.Sub(now) {
			return false, nil
		}
		if !policy.originDeadline.IsZero() && base >= policy.originDeadline.Sub(now) {
			return false, nil
		}
		headroom := remaining - base
		if bounded {
			headroom = min(headroom, deadline.Sub(now)-base-time.Nanosecond)
		}
		if !policy.originDeadline.IsZero() {
			headroom = min(headroom, policy.originDeadline.Sub(now)-base-time.Nanosecond)
		}
		delay := base + max(0, min(stagger, headroom))
		if err := timer.Sleep(ctx, delay); err != nil {
			return false, err
		}
		if err := ctx.Err(); err != nil {
			return false, err
		}
		policy.waited += delay
	}
}

// waitConcurrencySlot blocks until an adaptive in-flight slot opens for key,
// bounded by the remaining retry wait budget and ctx deadline.
func (policy *retryPolicy) waitConcurrencySlot(ctx context.Context, timer clock.Clock, cooldowns *Cooldowns, key string) (func(), bool, error) {
	if cooldowns == nil || key == "" {
		return func() {}, true, nil
	}
	started := timer.Now()
	maxWait := retryWaitBudget - policy.waited
	// A slot that is already available costs no extra wait.
	if maxWait < 0 {
		return nil, false, nil
	}
	if deadline, bounded := ctx.Deadline(); bounded {
		maxWait = min(maxWait, deadline.Sub(started))
	}
	if !policy.originDeadline.IsZero() {
		maxWait = min(maxWait, policy.originDeadline.Sub(started))
	}
	release, ok, err := cooldowns.AcquireSlot(ctx, key, started, maxWait)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	if elapsed := timer.Now().Sub(started); elapsed > 0 {
		policy.waited += elapsed
	}
	return release, true, nil
}

func retryHint(failure *Failure, now time.Time) time.Duration {
	delay := max(failure.quotaDelay, failure.quotaReset.Sub(now))
	for _, raw := range failure.retryAfter {
		value := strings.TrimSpace(raw)
		seconds, err := strconv.ParseUint(value, 10, 64)
		switch {
		case err == nil:
			delay = max(delay, retryHintDuration(seconds, time.Second))
		case errors.Is(err, strconv.ErrRange):
			delay = time.Duration(1<<63 - 1)
		default:
			if date, err := http.ParseTime(value); err == nil {
				delay = max(delay, date.Sub(now))
			}
		}
	}
	if failure.retryAfterMs != nil {
		delay = max(delay, retryHintDuration(*failure.retryAfterMs, time.Millisecond))
	}
	return delay
}

func retryHintDuration(value uint64, unit time.Duration) time.Duration {
	const limit = time.Duration(1<<63 - 1)
	if value > uint64(limit/unit) {
		return limit
	}
	return time.Duration(value) * unit
}
