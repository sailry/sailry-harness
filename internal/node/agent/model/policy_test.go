package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type policyModel struct {
	fantasy.LanguageModel
	calls       int
	responses   [][]fantasy.StreamPart
	startErrors []error
	onCall      func(int)
}

func (model *policyModel) Stream(context.Context, fantasy.Call) (fantasy.StreamResponse, error) {
	index := model.calls
	model.calls++
	if model.onCall != nil {
		model.onCall(index)
	}
	if index < len(model.startErrors) && model.startErrors[index] != nil {
		return nil, model.startErrors[index]
	}
	if index >= len(model.responses) {
		return nil, errors.New("unexpected extra attempt")
	}
	return func(yield func(fantasy.StreamPart) bool) {
		for _, part := range model.responses[index] {
			if !yield(part) {
				return
			}
		}
	}, nil
}

type policyClock struct {
	mu          sync.Mutex
	now         time.Time
	delays      []time.Duration
	cancel      context.CancelFunc
	beforeSleep func()
}

func (clock *policyClock) Now() time.Time {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	clock.now = clock.now.Add(time.Millisecond)
	return clock.now
}
func (clock *policyClock) Sleep(ctx context.Context, duration time.Duration) error {
	if clock.beforeSleep != nil {
		clock.beforeSleep()
	}
	clock.delays = append(clock.delays, duration)
	clock.mu.Lock()
	clock.now = clock.now.Add(duration)
	clock.mu.Unlock()
	if clock.cancel != nil {
		clock.cancel()
	}
	return ctx.Err()
}

func errorPart(kind FailureKind) fantasy.StreamPart {
	return fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &Failure{Kind: kind, Message: string(kind)}}
}
func finishPart() fantasy.StreamPart {
	return fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop}
}
func textPart(text string) fantasy.StreamPart {
	return fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, Delta: text}
}

func TestAttemptTimingIncludesDispatchAndStreamTail(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	timer := &policyClock{}
	advance := func(delay time.Duration) {
		if err := timer.Sleep(ctx, delay); err != nil {
			t.Fatal(err)
		}
	}
	fake := &policyModel{onCall: func(int) { advance(17 * time.Second) }, responses: [][]fantasy.StreamPart{{textPart("answer"), finishPart()}}}
	var observed Attempt
	err := Run(ctx, fake, fantasy.Call{}, Main, timer, func(attempt Attempt) error { observed = attempt; return nil }, func(part fantasy.StreamPart) bool {
		if part.Type == fantasy.StreamPartTypeFinish {
			advance(4 * time.Second)
		}
		return true
	}, nil)
	if err != nil || observed.FirstToken == nil {
		t.Fatalf("attempt timing = %+v, error %v", observed, err)
	}
	if wait, tail := observed.FirstToken.Sub(observed.Started), observed.Finished.Sub(*observed.FirstToken); wait < 17*time.Second || tail < 4*time.Second {
		t.Fatalf("first token wait = %s, stream tail = %s", wait, tail)
	}
}

func TestRetryEndOfStreamBeforeFinish(t *testing.T) {
	t.Parallel()
	fake := &policyModel{responses: [][]fantasy.StreamPart{
		{{Type: fantasy.StreamPartTypeError, Error: io.EOF}},
		{textPart("Recovered"), finishPart()},
	}}
	if err := Run(t.Context(), fake, fantasy.Call{}, Main, &policyClock{}, nil, nil, nil); err != nil || fake.calls != 2 {
		t.Fatalf("calls=%d err=%v", fake.calls, err)
	}
}

func TestRetryTransient(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		body string
		wait time.Duration
	}{
		{"service unavailable", `{"error":{"code":"service_unavailable","message":"unavailable"}}`, 300 * time.Millisecond},
		// Overload shares the quick schedule; a provider that needs a slower
		// pace sends a wait hint.
		{"explicit overload", `{"error":{"code":"api_error","type":"overloaded_error","message":"busy"}}`, 300 * time.Millisecond},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := &policyModel{responses: [][]fantasy.StreamPart{{{
				Type: fantasy.StreamPartTypeError, Error: &fantasy.ProviderError{StatusCode: 503, ResponseBody: []byte(test.body)},
			}}, {finishPart()}}}
			timer := &policyClock{}
			if err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, nil, nil, nil); err != nil || fake.calls != 2 {
				t.Fatalf("HTTP retry: calls=%d error=%v", fake.calls, err)
			}
			if len(timer.delays) != 1 || timer.delays[0] < test.wait*4/5 || timer.delays[0] > test.wait*6/5 {
				t.Fatalf("HTTP retry waits=%v, expected %v with jitter", timer.delays, test.wait)
			}
		})
	}
	for _, purpose := range []Purpose{Main, SummaryPurpose} {
		for _, kind := range []FailureKind{RateLimited, Network, Unavailable} {
			t.Run(string(purpose)+"_"+string(kind), func(t *testing.T) {
				fake := &policyModel{responses: [][]fantasy.StreamPart{{errorPart(kind)}, {textPart("result"), finishPart()}}}
				timer := &policyClock{}
				var observations []Attempt
				var output []fantasy.StreamPart
				err := Run(t.Context(), fake, fantasy.Call{}, purpose, timer, func(a Attempt) error { observations = append(observations, a); return nil }, func(part fantasy.StreamPart) bool { output = append(output, part); return true }, nil)
				if err != nil || fake.calls != 2 || len(observations) != 2 || len(output) != 2 {
					t.Fatalf("retry result: calls=%d observations=%d output=%d error=%v", fake.calls, len(observations), len(output), err)
				}
				// Main and summary requests, and every transient cause, use the
				// same schedule.
				want := 300 * time.Millisecond
				if len(timer.delays) != 1 || timer.delays[0] < want*4/5 || timer.delays[0] > want*6/5 {
					t.Errorf("retry delays = %v", timer.delays)
				}
				if observations[0].RetryDelay == nil || *observations[0].RetryDelay != timer.delays[0] || observations[1].RetryDelay != nil {
					t.Errorf("announced delays = %v, %v", observations[0].RetryDelay, observations[1].RetryDelay)
				}
				if observations[0].Failure == nil || observations[1].Failure != nil || observations[1].FirstToken == nil {
					t.Errorf("attempt facts = %+v", observations)
				}
				if observations[0].RequestID == "" || observations[0].RequestID != observations[1].RequestID || !observations[0].RequestStarted.Equal(observations[1].RequestStarted) || observations[1].Index != observations[0].Index+1 {
					t.Fatal("retry attempts lost their logical request identity")
				}
			})
		}
	}
	t.Run("main_exhausts_ten_retries", func(t *testing.T) {
		fake := &policyModel{}
		for i := 0; i < 12; i++ {
			fake.responses = append(fake.responses, []fantasy.StreamPart{errorPart(Network)})
		}
		timer := &policyClock{}
		var announced []*time.Duration
		err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, func(attempt Attempt) error { announced = append(announced, attempt.RetryDelay); return nil }, nil, nil)
		if err == nil || fake.calls != 11 || len(timer.delays) != 10 || len(announced) != 11 || announced[10] != nil {
			t.Fatalf("exhaustion: calls=%d delays=%v error=%v", fake.calls, timer.delays, err)
		}
		fault := Fault(err)
		if fault.Details.Kind != "model_recovery" || fault.Details.Data.(protocol.FaultDetailsModelRecoveryPayload).Reason != protocol.ConversationRecoveryStopAttemptsExhausted {
			t.Fatalf("exhaustion lost its recovery reason: %+v", fault)
		}
		intervals := []time.Duration{300, 600, 1200, 2400, 4800, 9600, 19200, 30000, 30000, 30000}
		for index, delay := range timer.delays {
			base := intervals[index] * time.Millisecond
			if delay < base*4/5 || delay > min(base*6/5, 30*time.Second) || *announced[index] != delay {
				t.Fatalf("delay %d = %v, announced %v", index, delay, *announced[index])
			}
		}
	})
	t.Run("summary_retries_as_a_main_request", func(t *testing.T) {
		fake := &policyModel{}
		for i := 0; i < 12; i++ {
			fake.responses = append(fake.responses, []fantasy.StreamPart{errorPart(Network)})
		}
		timer := &policyClock{}
		if err := Run(t.Context(), fake, fantasy.Call{}, SummaryPurpose, timer, nil, nil, nil); err == nil || fake.calls != 11 || len(timer.delays) != 10 {
			t.Fatalf("summary: calls=%d delays=%v error=%v", fake.calls, timer.delays, err)
		}
		intervals := []time.Duration{300, 600, 1200, 2400, 4800, 9600, 19200, 30000, 30000, 30000}
		for index, delay := range timer.delays {
			base := intervals[index] * time.Millisecond
			if delay < base*4/5 || delay > min(base*6/5, 30*time.Second) {
				t.Fatalf("summary delay %d = %v", index, delay)
			}
		}
	})
	t.Run("summary_discards_failed_output", func(t *testing.T) {
		fake := &policyModel{responses: [][]fantasy.StreamPart{{textPart("discard"), errorPart(Network)}, {textPart("keep"), finishPart()}}}
		var texts []string
		err := Run(t.Context(), fake, fantasy.Call{}, SummaryPurpose, &policyClock{}, nil, func(part fantasy.StreamPart) bool {
			if part.Type == fantasy.StreamPartTypeTextDelta {
				texts = append(texts, part.Delta)
			}
			return true
		}, nil)
		if err != nil || !reflect.DeepEqual(texts, []string{"keep"}) {
			t.Fatalf("buffered output = %v, %v", texts, err)
		}
	})
	t.Run("sleep_cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		fake := &policyModel{responses: [][]fantasy.StreamPart{{errorPart(Network)}}}
		timer := &policyClock{cancel: cancel}
		err := Run(ctx, fake, fantasy.Call{}, Main, timer, nil, nil, nil)
		if Classify(err).Kind != Cancelled || fake.calls != 1 {
			t.Fatalf("cancellation = %v, calls=%d", err, fake.calls)
		}
	})
}

// Expiration is driven by the model call, not a real timer, so the request is
// already in flight when its parent deadline ends.
type policyDeadlineContext struct {
	context.Context
	done chan struct{}
}

func (ctx *policyDeadlineContext) Done() <-chan struct{} { return ctx.done }
func (ctx *policyDeadlineContext) Err() error {
	select {
	case <-ctx.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

func TestExpiredParentDoesNotAnnounceRetry(t *testing.T) {
	t.Parallel()
	for _, finalIndex := range []int{0, MainRetries} {
		t.Run(fmt.Sprintf("attempt_%d", finalIndex+1), func(t *testing.T) {
			ctx := &policyDeadlineContext{Context: t.Context(), done: make(chan struct{})}
			fake := &policyModel{onCall: func(index int) {
				if index == finalIndex {
					close(ctx.done)
				}
			}}
			for range MainRetries + 1 {
				fake.responses = append(fake.responses, []fantasy.StreamPart{errorPart(Network)})
			}
			timer := &policyClock{}
			var observed []Attempt
			err := Run(ctx, fake, fantasy.Call{}, Main, timer, func(attempt Attempt) error {
				observed = append(observed, attempt)
				return nil
			}, nil, nil)
			if err == nil || Classify(err).Kind != Network || fake.calls != finalIndex+1 || len(timer.delays) != finalIndex || len(observed) != finalIndex+1 {
				t.Fatalf("expired parent: calls=%d waits=%v observed=%d error=%v", fake.calls, timer.delays, len(observed), err)
			}
			if observed[finalIndex].RetryDelay != nil || Fault(err).Details.Kind == "model_recovery" {
				t.Fatalf("expired parent announced another retry or exhaustion: %+v", observed[finalIndex])
			}
		})
	}
}

func TestRetryExhaustionRequiresRecoverableRetryableFailure(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"transient", "partial", "keepalive", "permanent", "http_permanent", "canceled", "consumer_release", "observer_canceled", "summary_partial"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			fake := &policyModel{}
			for range MainRetries {
				fake.responses = append(fake.responses, []fantasy.StreamPart{errorPart(Network)})
			}
			last, purpose := []fantasy.StreamPart{errorPart(Network)}, Main
			switch scenario {
			case "partial", "consumer_release", "summary_partial":
				last = []fantasy.StreamPart{textPart("Visible only if unbuffered"), errorPart(Network)}
				if scenario == "summary_partial" {
					purpose = SummaryPurpose
				}
			case "keepalive":
				last = []fantasy.StreamPart{{Type: fantasy.StreamPartTypeKeepalive}, errorPart(Network)}
			case "permanent":
				last = []fantasy.StreamPart{errorPart(Authentication)}
			case "http_permanent":
				last = []fantasy.StreamPart{{Type: fantasy.StreamPartTypeError, Error: &fantasy.ProviderError{StatusCode: http.StatusUnauthorized}}}
			case "canceled":
				fake.onCall = func(index int) {
					if index == MainRetries {
						cancel()
					}
				}
			}
			fake.responses = append(fake.responses, last)
			timer := &policyClock{}
			var observed []Attempt
			err := Run(ctx, fake, fantasy.Call{}, purpose, timer, func(attempt Attempt) error {
				observed = append(observed, attempt)
				if scenario == "observer_canceled" && attempt.Index == MainRetries {
					cancel()
				}
				return nil
			}, func(fantasy.StreamPart) bool { return scenario != "consumer_release" }, nil)
			if err == nil || fake.calls != MainRetries+1 || len(timer.delays) != MainRetries || len(observed) != MainRetries+1 {
				t.Fatalf("unexpected recovery boundary: calls=%d waits=%v observed=%d error=%v", fake.calls, timer.delays, len(observed), err)
			}
			fault := Fault(err)
			exhausted := fault.Details.Kind == "model_recovery"
			if exhausted != (scenario == "transient" || scenario == "keepalive" || scenario == "summary_partial") {
				t.Fatalf("%s reported the wrong exhaustion outcome: %+v", scenario, fault)
			}
			if exhausted && (observed[MainRetries].Failure.Kind != Network || observed[MainRetries].RetryDelay != nil || fault.Message != string(Network)) {
				t.Fatalf("exhaustion changed the underlying attempt or diagnostic: %+v, %+v", observed[MainRetries], fault)
			}
			if strings.Contains(scenario, "canceled") || scenario == "consumer_release" {
				if Classify(err).Kind != Cancelled {
					t.Fatalf("cancellation was replaced by %v", err)
				}
			}
		})
	}
}

func TestFirstTokenRequiresOutput(t *testing.T) {
	t.Parallel()
	accumulator := &pluginAccumulator{}
	parts, err := accumulator.push(pluginDeltas(t, `[{"kind":"tool_call","index":0,"id":"call"},{"kind":"tool_call","index":0,"name":"read"}]`))
	if err != nil || len(parts) != 2 {
		t.Fatalf("plugin tool deltas = %v, %v", parts, err)
	}
	replayOnly, err := (&pluginAccumulator{}).push(pluginDeltas(t, `[{"kind":"reasoning","replay":"signature"}]`))
	if err != nil || len(replayOnly) != 1 {
		t.Fatalf("reasoning replay = %v, %v", replayOnly, err)
	}
	for _, part := range []fantasy.StreamPart{parts[0], replayOnly[0], {Type: fantasy.StreamPartTypeToolInputStart, ID: "call"}, {Type: fantasy.StreamPartTypeToolInputDelta, ID: "call"}} {
		if firstTokenPart(part) || !outputPart(part) {
			t.Fatalf("stream bookkeeping must preserve retry state without marking first token: %+v", part)
		}
	}
	for _, part := range []fantasy.StreamPart{parts[1], {Type: fantasy.StreamPartTypeToolInputStart, ToolCallName: "read"}, {Type: fantasy.StreamPartTypeToolInputDelta, Delta: "{"}, {Type: fantasy.StreamPartTypeReasoningDelta, Delta: "plan"}, textPart("answer")} {
		if !firstTokenPart(part) {
			t.Fatalf("model output did not mark first token: %+v", part)
		}
	}
}

func TestNoRetryAfterOutputWithoutReset(t *testing.T) {
	t.Parallel()
	for _, event := range []fantasy.StreamPart{textPart("partial"), {Type: fantasy.StreamPartTypeToolInputDelta, ID: "call", Delta: "{"}} {
		t.Run(string(event.Type), func(t *testing.T) {
			fake := &policyModel{responses: [][]fantasy.StreamPart{{event, errorPart(Network)}}}
			timer := &policyClock{}
			observed := 0
			err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, func(Attempt) error { observed++; return nil }, func(fantasy.StreamPart) bool { return true }, nil)
			if err == nil || fake.calls != 1 || observed != 1 || len(timer.delays) != 0 {
				t.Fatalf("replayed escaped stream: calls=%d observed=%d delays=%v error=%v", fake.calls, observed, timer.delays, err)
			}
		})
	}
	t.Run("HTTP rejection after escaped or committed output", func(t *testing.T) {
		rejection := fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &fantasy.ProviderError{StatusCode: http.StatusBadRequest, Message: "Request rejected"}}
		for _, committed := range []bool{false, true} {
			parts := []fantasy.StreamPart{textPart("draft"), rejection}
			var reset func()
			if committed {
				parts = []fantasy.StreamPart{textPart("answer"), finishPart(), rejection}
				reset = func() { t.Fatal("retry attempted to replace committed output") }
			}
			fake := &policyModel{responses: [][]fantasy.StreamPart{parts}}
			timer := &policyClock{}
			err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, nil, func(fantasy.StreamPart) bool { return true }, reset)
			if err == nil || fake.calls != 1 || len(timer.delays) != 0 {
				t.Fatalf("escaped output replayed (committed=%t): calls=%d waits=%v error=%v", committed, fake.calls, timer.delays, err)
			}
		}
	})
	t.Run("consumer_release", func(t *testing.T) {
		fake := &policyModel{responses: [][]fantasy.StreamPart{{textPart("partial"), finishPart()}}}
		var attempt Attempt
		err := Run(t.Context(), fake, fantasy.Call{}, Main, &policyClock{}, func(a Attempt) error { attempt = a; return nil }, func(fantasy.StreamPart) bool { return false }, nil)
		if Classify(err).Kind != Cancelled || attempt.Failure == nil || attempt.Failure.Kind != Cancelled || fake.calls != 1 {
			t.Fatalf("release = %v, attempt=%+v", err, attempt)
		}
	})
}
func TestPermanentErrorTerminal(t *testing.T) {
	t.Parallel()
	for _, kind := range []FailureKind{NotConfigured, Authentication, ContextOverflow, InvalidRequest, InvalidResponse, Unsupported, Cancelled, Other} {
		t.Run(string(kind), func(t *testing.T) {
			fake := &policyModel{responses: [][]fantasy.StreamPart{{errorPart(kind)}}}
			timer := &policyClock{}
			err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, nil, nil, nil)
			if err == nil || fake.calls != 1 || len(timer.delays) != 0 {
				t.Fatalf("terminal error retried: %v", err)
			}
		})
	}
	t.Run("observation_failure", func(t *testing.T) {
		failure := errors.New("observation storage unavailable")
		fake := &policyModel{responses: [][]fantasy.StreamPart{{errorPart(Network)}}}
		timer := &policyClock{}
		err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, func(Attempt) error { return failure }, nil, nil)
		if !errors.Is(err, failure) || fake.calls != 1 || len(timer.delays) != 0 {
			t.Fatalf("observer failure = %v", err)
		}
	})
	t.Run("truncated", func(t *testing.T) {
		fake := &policyModel{responses: [][]fantasy.StreamPart{{textPart("partial")}}}
		err := Run(t.Context(), fake, fantasy.Call{}, Main, &policyClock{}, nil, func(fantasy.StreamPart) bool { return true }, nil)
		if Classify(err).Kind != InvalidResponse || fake.calls != 1 {
			t.Fatalf("truncated = %v", err)
		}
	})
}
func TestForbiddenAndBalanceRetries(t *testing.T) {
	t.Parallel()
	providerPart := func(status int, body string) fantasy.StreamPart {
		return fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &fantasy.ProviderError{StatusCode: status, ResponseBody: []byte(body), ResponseHeaders: map[string]string{"Retry-After": "2"}}}
	}
	balance := providerPart(403, `{"error":{"code":"insufficient_balance","message":"insufficient balance"}}`)
	t.Run("balance_recovers", func(t *testing.T) {
		fake := &policyModel{responses: [][]fantasy.StreamPart{{balance}, {balance}, {balance}, {textPart("ok"), finishPart()}}}
		timer := &policyClock{}
		err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, nil, func(fantasy.StreamPart) bool { return true }, nil)
		if err != nil || fake.calls != 4 || len(timer.delays) != 3 {
			t.Fatalf("balance recovery: err=%v calls=%d delays=%v", err, fake.calls, timer.delays)
		}
		for _, delay := range timer.delays {
			if delay < 2*time.Second {
				t.Fatalf("Retry-After was not honored: %v", timer.delays)
			}
		}
	})
	t.Run("balance_exhausts", func(t *testing.T) {
		fake := &policyModel{}
		for range MainRetries + 1 {
			fake.responses = append(fake.responses, []fantasy.StreamPart{balance})
		}
		timer := &policyClock{}
		err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, nil, nil, nil)
		failure := Classify(err)
		if fake.calls != MainRetries+1 || len(timer.delays) != MainRetries || failure.Kind != Quota || !failure.Exhausted {
			t.Fatalf("balance exhaustion: calls=%d failure=%+v", fake.calls, failure)
		}
		fault := Fault(err)
		if fault.Details.Kind != "model_recovery" || fault.Details.Data.(protocol.FaultDetailsModelRecoveryPayload).Reason != protocol.ConversationRecoveryStopQuotaExceeded || !strings.Contains(fault.Message, "insufficient balance (HTTP 403)") {
			t.Fatalf("exhausted balance lost its reason: %+v", fault)
		}
	})
	t.Run("forbidden_exhausts", func(t *testing.T) {
		fake := &policyModel{}
		for range MainRetries + 1 {
			fake.responses = append(fake.responses, []fantasy.StreamPart{providerPart(403, `{"error":{"message":"forbidden"}}`)})
		}
		timer := &policyClock{}
		err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, nil, nil, nil)
		if failure := Classify(err); fake.calls != MainRetries+1 || failure.Kind != Authentication || !failure.Exhausted {
			t.Fatalf("forbidden exhaustion: calls=%d failure=%+v", fake.calls, failure)
		}
		// A message without a declared code is reported as the provider wrote it.
		if fault := Fault(err); fault.Details.Data.(protocol.FaultDetailsModelRecoveryPayload).Reason != protocol.ConversationRecoveryStopAttemptsExhausted || !strings.Contains(fault.Message, "forbidden (HTTP 403)") {
			t.Fatalf("forbidden exhaustion reason: %+v", fault)
		}
	})
	for _, body := range []string{`{"error":{"message":"Unauthorized"}}`, `{"error":{"code":"invalid_api_key","message":"Incorrect API key"}}`} {
		t.Run("rejected_key", func(t *testing.T) {
			part := providerPart(401, body)
			fake := &policyModel{responses: [][]fantasy.StreamPart{{part}, {part}}}
			timer := &policyClock{}
			err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, nil, nil, nil)
			fault := Fault(err)
			if fake.calls != 2 || !reflect.DeepEqual(timer.delays, []time.Duration{2 * time.Second}) || fault.Details.Kind != "model_request" || fault.Details.Data.(protocol.FaultDetailsModelRequestPayload).Reason != protocol.ModelFailureUnauthorized {
				t.Fatalf("rejected key changed its retry limit, wait hint or fault: calls=%d waits=%v fault=%+v", fake.calls, timer.delays, fault)
			}
		})
	}
}

func TestHTTPResponseRetryRequiresReceivedStatus(t *testing.T) {
	t.Parallel()
	invalidKey := []byte(`{"error":{"code":"invalid_api_key","status":401,"message":"Incorrect API key (HTTP 401)"}}`)
	hints := http.Header{"Retry-After": {"4", "7"}}
	for _, row := range []struct {
		name   string
		err    error
		status uint16
		resend bool
	}{
		{"4xx only in transport hints", withResponseHints(&Failure{Kind: InvalidResponse, Message: "Cannot decode the response"}, 422, hints), 422, true},
		{"5xx only in transport hints", withResponseHints(&Failure{Kind: InvalidRequest, Message: "Cannot classify the response"}, 503, hints), 503, true},
		{"HTTP 200 with reported 401", &fantasy.ProviderError{StatusCode: 200, ResponseBody: invalidKey}, 200, false},
		{"error envelope without HTTP", &fantasy.ProviderError{ResponseBody: invalidKey}, 0, false},
		{"status in local error text", errors.New("model preparation failed (HTTP 401)"), 0, false},
		{"cancelled after headers", withResponseHints(context.Canceled, 403, hints), 403, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			part := fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: row.err}
			fake := &policyModel{responses: [][]fantasy.StreamPart{{part}, {part}}}
			timer := &policyClock{}
			var first Attempt
			err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, func(attempt Attempt) error {
				if attempt.Index == 0 {
					first = attempt
				}
				return nil
			}, nil, nil)
			wantCalls := 1
			var wantsWait []time.Duration
			if row.resend {
				wantCalls++
				wantsWait = []time.Duration{7 * time.Second}
			}
			if fake.calls != wantCalls || !reflect.DeepEqual(timer.delays, wantsWait) || err == nil || err.Error() != Classify(row.err).Message {
				t.Fatalf("calls=%d waits=%v error=%v, want %d calls and waits %v", fake.calls, timer.delays, err, wantCalls, wantsWait)
			}
			if status := first.Status; row.status == 0 && status != nil || row.status != 0 && (status == nil || *status != row.status) {
				t.Fatalf("observed status = %v, want %d (0 means absent)", status, row.status)
			}
		})
	}
}

func TestHTTPResendDoesNotConsumeSharedBackoff(t *testing.T) {
	t.Parallel()
	status := func(code int) fantasy.StreamPart {
		return fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &fantasy.ProviderError{StatusCode: code}}
	}
	busy, rejected, unauthorized := status(503), status(422), status(401)
	fake := &policyModel{responses: [][]fantasy.StreamPart{{busy}, {rejected}, {busy}, {unauthorized}}}
	timer := &policyClock{}
	err := Run(t.Context(), fake, fantasy.Call{}, Main, timer, nil, nil, nil)
	if failure := Classify(err); fake.calls != 4 || failure == nil || failure.Kind != Authentication || failure.Exhausted || failure.WaitExhausted {
		t.Fatalf("mixed failure sequence: calls=%d failure=%+v", fake.calls, failure)
	}
	if d := timer.delays; len(d) != 3 || d[0] < 240*time.Millisecond || d[0] > 360*time.Millisecond ||
		d[1] != 300*time.Millisecond || d[2] < 480*time.Millisecond || d[2] > 720*time.Millisecond {
		t.Fatalf("the single HTTP resend changed shared backoff: waits=%v", d)
	}
}

func TestErrorMapping(t *testing.T) {
	t.Parallel()
	sdkFailureFixtures(t)
	for _, row := range []struct {
		name   string
		status int
		code   string
		kind   FailureKind
	}{{"redirect", 302, "", InvalidRequest}, {"context", 400, "context_length_exceeded", ContextOverflow}, {"unauthorized", 401, "", Authentication}, {"forbidden", 403, "", Authentication}, {"payment", 402, "", Quota}, {"auth_code", 400, "invalid_api_key", Authentication}, {"quota_before_429", 429, "insufficient_quota", Quota}, {"credits", 400, "credits_exhausted", Quota}, {"rate", 429, "", RateLimited}, {"stream_rate", 200, "rate_limit_error", RateLimited}, {"unavailable", 503, "", Unavailable}, {"overloaded", 200, "overloaded_error", Unavailable}, {"bad_request", 400, "", InvalidRequest}} {
		t.Run(row.name, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{"error": map[string]any{"code": row.code, "message": "private-long and private"}})
			failure := Classify(&fantasy.ProviderError{Message: "failed", StatusCode: row.status, ResponseBody: raw, ResponseHeaders: map[string]string{"retry-after": "7"}}, protocol.NewSecret("private"), protocol.NewSecret("private-long"))
			if failure.Kind != row.kind || strings.Contains(failure.Message, "private") {
				t.Fatalf("classification = %+v", failure)
			}
			fault := Fault(failure)
			if fault == nil || fault.Details == nil {
				t.Fatal("missing protocol model failure")
			}
		})
	}
	for _, row := range []struct {
		err  error
		kind FailureKind
	}{{context.Canceled, Cancelled}, {io.ErrUnexpectedEOF, InvalidResponse}, {context.DeadlineExceeded, Network}} {
		if failure := Classify(row.err); failure.Kind != row.kind {
			t.Errorf("%v classified %s", row.err, failure.Kind)
		}
	}
	t.Run("nested_diagnostic", func(t *testing.T) {
		failure := Classify(&fantasy.ProviderError{StatusCode: 400, ResponseBody: []byte(`{"response":{"error":{"code":"invalid_request","message":"nested diagnostic"}}}`)})
		if !strings.Contains(failure.Message, "nested diagnostic") {
			t.Fatalf("diagnostic = %s", failure.Message)
		}
	})
}
func TestUsagePerAttempt(t *testing.T) {
	t.Parallel()
	zero, first, second := int64(0), int64(11), int64(7)
	reported := func(input, output *int64) fantasy.StreamPart {
		part := finishPart()
		part.ProviderMetadata = fantasy.ProviderMetadata{UsageMetadataKey: &UsageMetadata{Reported: true, Precise: true, Input: input, Output: output}}
		return part
	}
	fake := &policyModel{responses: [][]fantasy.StreamPart{{{Type: fantasy.StreamPartTypeError, Error: &Failure{Kind: Network, Message: "temporary"}, ProviderMetadata: fantasy.ProviderMetadata{UsageMetadataKey: &UsageMetadata{Reported: true, Precise: true, Input: &first}}}}, {reported(&zero, &second)}}}
	var observations []Attempt
	err := Run(t.Context(), fake, fantasy.Call{}, Main, &policyClock{}, func(a Attempt) error { observations = append(observations, a); return nil }, func(fantasy.StreamPart) bool { return true }, nil)
	if err != nil || len(observations) != 2 {
		t.Fatalf("attempt usage: %v, %+v", err, observations)
	}
	if observations[0].Usage.Input == nil || *observations[0].Usage.Input != 11 || observations[0].Usage.Output != nil {
		t.Fatalf("partial failure usage = %+v", observations[0].Usage)
	}
	if observations[1].Usage.Input == nil || *observations[1].Usage.Input != 0 || observations[1].Usage.Output == nil || *observations[1].Usage.Output != 7 || observations[1].Usage.CacheRead != nil {
		t.Fatalf("success usage = %+v", observations[1].Usage)
	}
	if usage := PartUsage(finishPart()); usage.Input != nil || usage.Output != nil || usage.Total != nil {
		t.Fatalf("unknown usage became zero: %+v", usage)
	}
}
