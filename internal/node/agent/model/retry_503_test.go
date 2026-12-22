package model

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/clock"
)

// The gateway accepts a replay but only sends SSE comments. The transport is
// alive; the same request must recover without a new user turn.
func TestHTTP503HeartbeatReplay(t *testing.T) {
	for _, mode := range []string{"recover", "stop", "exhaust"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
				defer cancel()
				hits := 0
				start := time.Now()
				success := fixture(t, "responses-text.sse")
				trip := pluginRoundTripper(func(req *http.Request) (*http.Response, error) {
					defer req.Body.Close()
					hits++
					if hits <= 2 {
						return &http.Response{StatusCode: 503, Header: http.Header{"Content-Type": {"application/json"}, "Retry-After": {"45"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"Upstream rate limit exceeded, please retry later"}}`))}, nil
					}
					if hits == 3 || mode == "exhaust" {
						if mode == "stop" {
							time.AfterFunc(time.Minute, cancel)
						}
						return heartbeatResponse(req.Context()), nil
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(bytes.NewReader(success))}, nil
				})
				language := &sdkModel{config: transportConfig{Kind: "responses", Model: "fixture", Endpoint: "https://fixture.invalid"}, client: &http.Client{Transport: responseTransport{base: trip, stall: stallTimeout}}}
				err := Run(ctx, language, requestCall(t, "responses"), Main, clock.System{}, func(a Attempt) error {
					if a.Index < 2 {
						if a.Failure == nil || a.Failure.Kind != RateLimited || a.RetryDelay == nil || *a.RetryDelay != 45*time.Second {
							t.Fatalf("503 observation: %+v", a)
						}
						if elapsed := time.Since(start); elapsed != time.Duration(a.Index)*45*time.Second {
							t.Fatalf("Retry-After double counted: %s", elapsed)
						}
						time.Sleep(30 * time.Second)
					}
					return nil
				}, nil, nil)
				f := Classify(err)
				switch mode {
				case "recover":
					if hits != 4 || err != nil {
						t.Fatalf("requests=%d: %v", hits, err)
					}
				case "stop":
					if hits != 3 || f == nil || f.Kind != Cancelled {
						t.Fatalf("requests=%d: %+v", hits, f)
					}
				case "exhaust":
					if hits != 4 || f == nil || !f.WaitExhausted || f.Kind != Network {
						t.Fatalf("requests=%d: %+v", hits, f)
					}
				}
			})
		})
	}
}

func heartbeatResponse(ctx context.Context) *http.Response {
	r, w := io.Pipe()
	context.AfterFunc(ctx, func() { r.CloseWithError(ctx.Err()) })
	go func() {
		defer w.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(15 * time.Second):
				if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
					return
				}
			}
		}
	}()
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: r}
}
