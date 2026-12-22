package model

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/clock"
)

func TestTruncatedStreamHeartbeatReplay(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), retryWaitBudget)
		defer cancel()
		start := time.Now()
		hits := 0
		language, call := requestObservationModel(t, "responses", func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			hits++
			var data []byte
			switch hits {
			case 1:
				data = []byte(": ping\n\n")
			case 2:
				return heartbeatResponse(req.Context()), nil
			default:
				data = fixture(t, "responses-text.sse")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(bytes.NewReader(data))}, nil
		})
		err := Run(ctx, language, call, Main, clock.System{}, nil, nil, nil)
		if hits != 3 || err != nil || time.Since(start) < stallTimeout || time.Since(start) > stallTimeout+2*time.Second {
			t.Fatalf("truncated recovery: requests=%d, elapsed=%s, error=%v", hits, time.Since(start), err)
		}
	})
}

func TestTruncatedStreamReplayProgress(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var stages []RetryPhase
		var attempts []Attempt
		requests := 0
		language, call := requestObservationModel(t, "responses", func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			requests++
			body := fixture(t, "responses-tool.sse")
			if requests == 1 {
				body = []byte("data: {\"type\":\"response.output_text.delta\",\"item_id\":\"message\",\"delta\":\"partial\"}\n\n")
			} else if requests != 2 || !slices.Equal(stages, []RetryPhase{RetrySending}) {
				t.Fatalf("request %d started with progress %v", requests, stages)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(bytes.NewReader(body))}, nil
		})
		err := RunWithRecovery(t.Context(), language, call, Main, clock.System{}, func(a Attempt) error {
			attempts = append(attempts, a)
			if a.Index == 0 {
				if a.RetryDelay == nil || len(stages) != 0 {
					t.Fatalf("before backoff: delay %v, progress %v", a.RetryDelay, stages)
				}
				// A slow draft commit has already covered the first backoff.
				time.Sleep(time.Second)
			}
			return nil
		}, nil, StreamRecovery{Reset: func() {}, Progress: func(phase RetryPhase) { stages = append(stages, phase) }})
		if err != nil || len(attempts) != 2 || !slices.Equal(stages, []RetryPhase{RetrySending, RetryWaiting, RetryReceiving}) {
			t.Fatalf("attempts %d, progress %v, error %v", len(attempts), stages, err)
		}
		if gap := attempts[1].Started.Sub(attempts[0].Finished); gap != time.Second {
			t.Fatalf("backoff counted twice: %s", gap)
		}
	})
}
