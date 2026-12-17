//go:build !sailry_no_remote

package link

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type recoveringShareEndpoint struct {
	fixturePairEndpoint
	ready chan struct{}
}

func (ep *recoveringShareEndpoint) Online(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-ep.ready:
		return nil
	}
}

func TestShareSurvivesRelayBackoff(t *testing.T) {
	for _, action := range []string{"recover", "cancel"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				node := newFixtureLink(t)
				node.timeout = context.WithTimeout
				node.handler = fixtureHandler{}
				ep := &recoveringShareEndpoint{ready: make(chan struct{})}
				ep.local = EndpointAddress{ID: node.nodeID, Addrs: []json.RawMessage{json.RawMessage(`{"Libp2p":"/ip4/127.0.0.1/tcp/4003"}`)}}
				node.endpoint = ep
				session, err := node.Share(t.Context(), "https://link.example")
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				synctest.Wait()
				session.relay.client.Transport = pairingRoundTripper(func(req *http.Request) (*http.Response, error) {
					if req.URL.Path == "/v1/codes/cancel" {
						return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
					}
					reply := `{"code":"123456","expires_at_ms":160000,"cancel_token":"` + strings.Repeat("a", 64) + `"}`
					return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(reply))}, nil
				})
				// A relay reservation can back off for 15s, longer than one Online call.
				time.Sleep(15 * time.Second)
				synctest.Wait()
				state, err := session.Next(t.Context())
				if err != nil || state.Kind != "retrying" || state.Fault == nil || state.Fault.Code != protocol.ErrorCodeUnavailable || node.offer != nil {
					t.Fatalf("offline share: %s, %v", state.Kind, err)
				}
				if action == "cancel" {
					session.Close()
					close(ep.ready)
					synctest.Wait()
					if node.offer != nil || ep.addresses != 0 {
						t.Fatal("closed session published after recovery")
					}
					return
				}
				close(ep.ready)
				synctest.Wait()
				state, err = session.Next(t.Context())
				if err != nil || state.Kind != "ready" || state.Code != "123456" || ep.addresses != 1 {
					t.Fatalf("share did not recover: %s, %v", state.Kind, err)
				}
			})
		})
	}
}
