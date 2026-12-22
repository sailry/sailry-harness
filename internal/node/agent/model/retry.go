package model

import (
	"context"
	"errors"
	"io"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/clock"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type Purpose string

const (
	Main           Purpose = "main"
	SummaryPurpose Purpose = "summary"
	// NativePurpose is a route's own compaction. Sailry's summary can take
	// its place, so it resends once and then leaves the work to that summary.
	NativePurpose Purpose = "native"
)

type Attempt struct {
	RequestID      string
	RequestStarted time.Time
	Index          uint64
	Started        time.Time
	Finished       time.Time
	FirstToken     *time.Time
	Usage          canonical.Usage
	// Context is what the last request of a reply that took several
	// occupied; nil when Usage describes one request.
	Context *uint64
	Failure *Failure
	// RetryLimit is the last resend allowed if the current failure streak continues.
	RetryLimit uint64
	// RetryDelay is the wait before the next attempt; nil on the last attempt.
	RetryDelay         *time.Duration
	Status             *uint16
	ResponseUs         *uint64
	RequestBytes       *uint64
	DispatchUs         *uint64
	RequestSentUs      *uint64
	Categories         []protocol.ConversationObservationCategory
	CompleteContext    bool
	ReasoningStreamed  bool
	PersistentFallback bool
	ResponsesBoundary  *protocol.ConversationResponsesBoundary
}

func PartUsage(part fantasy.StreamPart) canonical.Usage {
	var result canonical.Usage
	metadata, ok := part.ProviderMetadata[UsageMetadataKey].(*UsageMetadata)
	if !ok || metadata == nil || !metadata.Reported {
		return result
	}
	count := func(value *int64) *uint64 {
		if value == nil || *value < 0 {
			return nil
		}
		v := uint64(*value)
		return &v
	}
	result.Input = count(metadata.Input)
	result.Output = count(metadata.Output)
	result.Total = count(metadata.Total)
	result.CacheRead = count(metadata.CacheRead)
	result.CacheWrite = count(metadata.CacheWrite)
	result.Reasoning = count(metadata.Reasoning)
	result.Provider = append([]byte(nil), metadata.Raw...)
	return result
}
func mergeUsage(previous, current canonical.Usage) canonical.Usage {
	for _, pair := range []struct {
		from *uint64
		to   **uint64
	}{{current.Input, &previous.Input}, {current.Output, &previous.Output}, {current.Total, &previous.Total}, {current.CacheRead, &previous.CacheRead}, {current.CacheWrite, &previous.CacheWrite}, {current.Reasoning, &previous.Reasoning}} {
		if pair.from != nil {
			*pair.to = pair.from
		}
	}
	if len(current.Provider) > 0 {
		previous.Provider = current.Provider
	}
	return previous
}

type accountRefreshKey struct{}

type accountRefresh struct {
	binding   Binding
	authorize func(context.Context) (Binding, error)
	build     func(context.Context, Binding) (fantasy.LanguageModel, error)
}

// WithAccountRefresh rechecks the captured account after backoff or a shared
// cooldown. Only the transport credentials may change during a request.
func WithAccountRefresh(ctx context.Context, binding Binding, authorize func(context.Context) (Binding, error), build func(context.Context, Binding) (fantasy.LanguageModel, error)) context.Context {
	if binding.Provider.Authentication == protocol.AuthenticationApiKey || authorize == nil || build == nil {
		return ctx
	}
	return context.WithValue(ctx, accountRefreshKey{}, accountRefresh{binding, authorize, build})
}

// MainRetries bounds resends of one main or summary request. Both also share
// the request's cumulative wait budget, regardless of the transient cause.
const MainRetries = 10

// Run uses reset to discard provisional output before replaying an interrupted attempt.
// Without it, main output that escaped to the consumer cannot be retried safely.
func Run(ctx context.Context, languageModel fantasy.LanguageModel, call fantasy.Call, purpose Purpose, timer clock.Clock, observe func(Attempt) error, yield func(fantasy.StreamPart) bool, reset func()) error {
	return RunWithRecovery(ctx, languageModel, call, purpose, timer, observe, yield, StreamRecovery{Reset: reset})
}

// RetryPhase reports actual progress of a resend. Text and reasoning already
// have their own stream events.
type RetryPhase string

const (
	RetrySending   RetryPhase = "sending"
	RetryWaiting   RetryPhase = "waiting"
	RetryReceiving RetryPhase = "receiving"
)

// StreamRecovery describes provisional state owned by the stream consumer.
type StreamRecovery struct {
	// QuotaDeadline permits a long task to pause until a declared account
	// reset. Ordinary requests retain the transport retry wait budget.
	QuotaDeadline time.Time
	Reset         func()
	// Progress runs only after a resend has cleared backoff, credential
	// renewal and admission. It never starts or schedules a request.
	Progress func(RetryPhase)
	// Empty certifies that a completed main response has no usable content
	// and can be discarded. It is called only when Reset is available.
	Empty func() bool
}

// RunWithRecovery keeps transport failures and empty responses within one
// logical request, including its wait budget, attempts and diagnostics.
func RunWithRecovery(ctx context.Context, languageModel fantasy.LanguageModel, call fantasy.Call, purpose Purpose, timer clock.Clock, observe func(Attempt) error, yield func(fantasy.StreamPart) bool, recovery StreamRecovery) error {
	reset := recovery.Reset
	seenStream := false
	buffered := purpose == SummaryPurpose || purpose == NativePurpose
	schedule := newRetryPolicy()
	if purpose == Main {
		schedule.quotaDeadline = recovery.QuotaDeadline
	}
	cooldowns, cooldownKey := cooldownFromContext(ctx)
	var observation requestObservation
	requestID, requestStarted := protocol.NewRequestID().String(), timer.Now()
	sdk, _ := languageModel.(*sdkModel)
	origin := sdk.origin()
	tryHTTP1 := sdk != nil && (sdk.preferHTTP1.Load() || defaultHTTP1Origins.preferred(origin, requestStarted))
	triedHTTP1 := false
	skipHTTP1 := false
	var refresh func() error
	if account, ok := ctx.Value(accountRefreshKey{}).(accountRefresh); ok {
		refresh = func() error {
			fresh, err := account.authorize(ctx)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return err
			}
			if fresh.Secret == nil {
				return &Failure{Kind: Authentication, Message: "The provider account requires sign-in"}
			}
			if account.binding.Secret != nil && *account.binding.Secret == *fresh.Secret {
				return nil
			}
			account.binding.Secret, account.binding.Config.Credential = fresh.Secret, fresh.Config.Credential
			updated, err := account.build(ctx, account.binding)
			if err != nil {
				return err
			}
			previous := sdk
			languageModel = updated
			sdk, _ = updated.(*sdkModel)
			// A credential renewal cannot undo an encoding rejection.
			// The same account's next attempt is still the 415 fallback.
			if previous != nil && previous.config.codex != nil && previous.config.codex.rejected.Load() &&
				sdk != nil && sdk.config.codex != nil {
				sdk.config.codex.rejected.Store(true)
			}
			origin = sdk.origin()
			return nil
		}
	}
	for index := uint64(0); ; index++ {
		releaseSlot, waitErr := schedule.waitAttemptSlot(ctx, timer, cooldowns, cooldownKey, index > 0, refresh)
		if waitErr != nil {
			failure := Classify(waitErr)
			if failure.WaitExhausted {
				failure.requestObserved = observation.finish(ctx, true)
			}
			return failure
		}
		attempt := Attempt{RequestID: requestID, RequestStarted: requestStarted, Index: index, Started: timer.Now(), RetryLimit: MainRetries}
		owner, cancel := context.WithCancel(ctx)
		firstOutputTimer, replayIdle := schedule.firstOutputTimer(attempt.Started, cancel)
		owner, capture := captureAttempt(owner, call, timer, attempt.Started)
		owner, largeHTTP1 := withLargeHTTP1State(owner, skipHTTP1)
		nextModel := languageModel
		var releaseHTTP1 func()
		if tryHTTP1 && sdk != nil {
			triedHTTP1, tryHTTP1 = true, false
			if alternative, release := sdk.http1Fallback(); alternative != nil {
				nextModel, releaseHTTP1 = alternative, release
			}
		}
		if index > 0 && recovery.Progress != nil {
			recovery.Progress(RetrySending)
			capture.onResponse = recovery.Progress
		}
		idleTimer, idle := streamIdleTimer(owner, cancel)
		stream, err := nextModel.Stream(owner, call)
		var pending []fantasy.StreamPart
		streamed, escaped, finished, released := false, false, false, false
		var finishReason fantasy.FinishReason
		if err == nil && stream != nil {
			for part := range stream {
				if idleTimer != nil {
					// A part racing an expired timer cannot revive this attempt.
					if !idleTimer.Stop() {
						break
					}
					idleTimer.Reset(idle)
				}
				attempt.Usage = mergeUsage(attempt.Usage, PartUsage(part))
				if metadata, ok := part.ProviderMetadata[UsageMetadataKey].(*UsageMetadata); ok && metadata.Context != nil && *metadata.Context >= 0 {
					context := uint64(*metadata.Context)
					attempt.Context = &context
				}
				if part.Type == fantasy.StreamPartTypeReasoningDelta && part.Delta != "" {
					attempt.ReasoningStreamed = true
				}
				if metadata, ok := part.ProviderMetadata[responseMetadataKey].(*responseMetadata); ok {
					attempt.Status = metadata.Status
				}
				firstOutput := attempt.FirstToken == nil && firstTokenPart(part)
				if firstOutputTimer != nil && (firstOutput || part.Type == fantasy.StreamPartTypeFinish) {
					if !firstOutputTimer.Stop() {
						break
					}
					firstOutputTimer = nil
				}
				if firstOutput {
					first := timer.Now()
					attempt.FirstToken = &first
					if index > 0 && recovery.Progress != nil && part.Type != fantasy.StreamPartTypeTextDelta && part.Type != fantasy.StreamPartTypeReasoningDelta {
						recovery.Progress(RetryReceiving)
					}
				}
				if part.Type == fantasy.StreamPartTypeError {
					err = part.Error
					if err == nil {
						err = &Failure{Kind: InvalidResponse, Message: "model stream failed without an error"}
					}
					break
				}
				streamed = true
				if part.Type == fantasy.StreamPartTypeFinish {
					finished, finishReason = true, part.FinishReason
				}
				if buffered {
					pending = append(pending, part)
				} else {
					escaped = escaped || yield != nil && outputPart(part)
					if yield != nil && !yield(part) {
						released = true
						err = context.Canceled
						break
					}
				}
			}
		}
		stalled := idleTimer != nil && !idleTimer.Stop() && !released
		waitExhausted := firstOutputTimer != nil && !firstOutputTimer.Stop() && !released
		// An adapter may signal end-of-stream explicitly instead of ending
		// its iterator. Neither counts as a response without a finish event.
		if !finished && (err == nil || err == io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		if ctx.Err() != nil {
			err, waitExhausted = ctx.Err(), false
		} else if stalled && !waitExhausted {
			err = stallError{idle: idle}
		} else if waitExhausted && schedule.originDeadline.IsZero() {
			// Charge a heartbeat-only replay like a transport stall and let the
			// remaining retry budget decide whether another attempt is safe.
			err, waitExhausted = stallError{idle: replayIdle}, false
		}
		cancel()
		seenStream = seenStream || streamed
		discardEmpty := err == nil && purpose == Main && reset != nil && recovery.Empty != nil && finishReason != fantasy.FinishReasonLength && recovery.Empty()
		if discardEmpty {
			if finishReason == fantasy.FinishReasonContentFilter {
				err = &Failure{Kind: InvalidResponse, Message: "The provider filtered the response"}
			} else {
				err = &Failure{Kind: InvalidResponse, Message: "The model returned an empty response", EmptyResponse: true}
			}
		}
		attempt.Finished = timer.Now()
		if releaseHTTP1 != nil {
			releaseHTTP1()
			if err == nil || streamed && errors.Is(err, context.Canceled) {
				sdk.preferHTTP1.Store(true)
				defaultHTTP1Origins.remember(origin, attempt.Finished)
			}
		}
		capture.apply(&attempt)
		exhausted := false
		if err != nil {
			var secrets []protocol.Secret
			if sdk != nil {
				secrets = append(secrets, sdk.config.Protection...)
				if sdk.config.Key != "" {
					secrets = append(secrets, protocol.NewSecret(sdk.config.Key))
				}
			}
			attempt.Failure = Classify(err, capture.redact(secrets)...)
			if waitExhausted {
				if attempt.Failure.Kind == Cancelled || attempt.Failure.truncated {
					attempt.Failure = &Failure{Kind: Network, Message: "Model retry timed out waiting for output after HTTP 524"}
				}
				waitExhausted = attempt.Failure.Retryable()
			}
			usedHTTP1 := releaseHTTP1 != nil || largeHTTP1.used.Load()
			// Only a wire response on the selected transport can reject its HTTP version.
			http1Rejected := usedHTTP1 && http1ProtocolRejected(attempt.Status)
			if usedHTTP1 {
				if http1Rejected || attempt.Failure.Kind == Network || attempt.Failure.Kind == Unavailable && !attempt.Failure.overloaded {
					// Disable both the explicit probe and the automatic large-body route.
					tryHTTP1, skipHTTP1 = false, true
					if sdk != nil {
						sdk.preferHTTP1.Store(false)
						defaultHTTP1Origins.forget(origin)
					}
				} else if releaseHTTP1 != nil {
					// A provider rejection reached its destination on HTTP/1.1.
					tryHTTP1 = true
				}
			}
			if attempt.Failure.status != nil {
				attempt.Status = attempt.Failure.status
			}
			committed := finished && !buffered && yield != nil && !discardEmpty
			canReplay := !attempt.Failure.invalidImage && !released && !committed && (!escaped || reset != nil)
			sharedRetry := attempt.Failure.Retryable()
			// A protocol rejection can switch routes once even if an earlier HTTP
			// error used the ordinary resend. It still shares the attempt and wait budgets.
			protocolRetry := http1Rejected && attempt.Failure.Kind != Cancelled && index < MainRetries
			if !waitExhausted && canReplay && ctx.Err() == nil && (sharedRetry || schedule.takeHTTPRetry(attempt) || protocolRetry) {
				attempt.RetryLimit = index + 1
				if sharedRetry {
					attempt.RetryLimit = schedule.limit(purpose, attempt, streamed)
				}
				if index >= attempt.RetryLimit {
					exhausted = true
				} else {
					now := timer.Now()
					if delay, allowed := schedule.next(ctx, attempt, now); allowed {
						attempt.RetryDelay = &delay
					} else {
						waitExhausted = true
					}
				}
			}
			if cooldowns != nil && cooldownKey != "" && (attempt.Failure.Kind == RateLimited || attempt.Failure.Kind == Unavailable && attempt.Failure.overloaded) {
				var retryDelay time.Duration
				if attempt.RetryDelay != nil {
					retryDelay = *attempt.RetryDelay
				}
				cooldowns.ObserveThrottle(cooldownKey, attempt.Failure, timer.Now(), retryDelay)
			}
			if purpose == Main && sdk != nil && !seenStream && attempt.RetryDelay != nil &&
				attempt.Failure.Kind == InvalidRequest && persistentRejected(call, err) {
				attempt.PersistentFallback = true
				call = ManagedPersistentCall(call)
			}
		} else if cooldowns != nil && cooldownKey != "" {
			cooldowns.ObserveSuccess(cooldownKey, timer.Now())
		}
		// Publish a throttle before a queued sibling can acquire this slot.
		releaseSlot()
		observation.record(attempt)
		if observe != nil {
			if observationErr := observe(attempt); observationErr != nil {
				return observationErr
			}
		}
		if attempt.RetryDelay != nil && reset != nil {
			// The observer may have durably replaced the old draft. Release
			// its local output even if cancellation arrived during that commit.
			reset()
		}
		if contextErr := ctx.Err(); contextErr != nil {
			return Classify(contextErr)
		}
		if err == nil {
			if buffered && yield != nil {
				for _, part := range pending {
					if !yield(part) {
						return Classify(context.Canceled)
					}
				}
			}
			observation.finish(ctx, false)
			return nil
		}
		if attempt.RetryDelay != nil {
			ready, waitErr := schedule.wait(ctx, timer, attempt)
			if waitErr != nil {
				return Classify(waitErr)
			}
			waitExhausted = !ready
		}
		if exhausted || waitExhausted || attempt.RetryDelay == nil {
			// Observations retain the provider failure. Only the terminal
			// result names the exhausted recovery for the turn's final fault.
			failure := *attempt.Failure
			if attempt.Failure.Retryable() && (exhausted || waitExhausted) {
				failure.Exhausted, failure.WaitExhausted = exhausted, waitExhausted
			}
			failure.requestObserved = observation.finish(ctx, true)
			return &failure
		}
		if sdk != nil && !triedHTTP1 && !skipHTTP1 && attempt.Failure.Kind == Network && http2ProtocolFailure(err) {
			tryHTTP1 = true
		}
	}
}

// A call ID or an empty arguments frame can establish provisional stream state
// for retry purposes before the provider delivers any model output.
func firstTokenPart(part fantasy.StreamPart) bool {
	switch part.Type {
	case fantasy.StreamPartTypeTextDelta, fantasy.StreamPartTypeReasoningDelta:
		return part.Delta != ""
	case fantasy.StreamPartTypeToolInputStart:
		return part.ToolCallName != ""
	case fantasy.StreamPartTypeToolInputDelta:
		return part.Delta != ""
	case fantasy.StreamPartTypeToolCall:
		return part.ToolCallName != "" || part.ToolCallInput != ""
	case fantasy.StreamPartTypeKeepalive:
		return PluginOutput(part) && (part.ToolCallName != "" || part.Delta != "")
	default:
		return false
	}
}

func outputPart(part fantasy.StreamPart) bool {
	if PluginOutput(part) {
		return true
	}
	switch part.Type {
	case fantasy.StreamPartTypeTextDelta:
		return part.Delta != ""
	case fantasy.StreamPartTypeToolInputStart, fantasy.StreamPartTypeToolInputDelta, fantasy.StreamPartTypeToolCall:
		return true
	case fantasy.StreamPartTypeReasoningDelta:
		if part.Delta != "" {
			return true
		}
		fallthrough
	case fantasy.StreamPartTypeReasoningEnd:
		return providerOutput(part)
	}
	return false
}
