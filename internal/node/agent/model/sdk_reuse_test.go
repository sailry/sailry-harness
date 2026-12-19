package model

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
)

func TestSDKResponsesHTTP1Reuse(t *testing.T) {
	const terminal = `data: {"type":"response.completed","response":{"status":"completed","output":[],"usage":{"output_tokens":7}}}` + "\n\n"
	for _, tc := range []struct {
		name  string
		call  fantasy.Call
		split bool
	}{
		{name: "complete body"},
		{name: "late trailer", split: true},
		{name: "late trailer large request", call: largeResponsesCall(t), split: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			trailer := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if r.ProtoMajor != 1 {
					t.Errorf("expected HTTP/1, got %s", r.Proto)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, terminal)
				if requests.Add(1) == 1 && tc.split {
					w.(http.Flusher).Flush()
					select {
					case <-trailer:
						_, _ = io.WriteString(w, "data: [DONE]\n\n")
					case <-r.Context().Done():
					}
				}
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			idle := make(chan error, 2)
			got := make(chan httptrace.GotConnInfo, 2)
			ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
				GotConn:     func(info httptrace.GotConnInfo) { got <- info },
				PutIdleConn: func(err error) { idle <- err },
			})
			// Build a fresh SDK client each time, as for separate model turns.
			generate := func() httptrace.GotConnInfo {
				t.Helper()
				language, err := newSDK(ctx, transportConfig{Kind: "responses", Model: "fixture", Endpoint: server.URL, Key: "fixture-key"})
				if err != nil {
					t.Fatal(err)
				}
				response, err := language.Generate(ctx, tc.call)
				if err != nil || response.Usage.OutputTokens != 7 {
					t.Fatalf("terminal response = %+v, error = %v", response, err)
				}
				select {
				case info := <-got:
					return info
				case <-ctx.Done():
					t.Fatal("no connection trace")
					return httptrace.GotConnInfo{}
				}
			}
			first := generate()
			// The terminal must be delivered before the HTTP body ends. Wait
			// for the pool, not an arbitrary sleep, before the next turn.
			close(trailer)
			select {
			case err := <-idle:
				if err != nil {
					t.Errorf("put idle connection: %v", err)
				}
			case <-time.After(500 * time.Millisecond):
				t.Error("first connection did not return to the idle pool")
			}
			second := generate()
			if !second.Reused || second.Conn != first.Conn || requests.Load() != 2 {
				t.Fatalf("second reused=%v, same socket=%v, requests=%d", second.Reused, second.Conn == first.Conn, requests.Load())
			}
		})
	}
}
