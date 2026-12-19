//go:build !sailry_no_remote

package link

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"
)

func captureLinkReports(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestLinkOutageDiagnostics(t *testing.T) {
	buf := captureLinkReports(t)
	var outage linkOutage
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	outage.failed(canceled, "peer_reconnect", "dial", "closed", time.Now())
	for range 50 {
		err := &net.DNSError{Name: "private.example", Err: "private-error"}
		outage.failed(t.Context(), "peer_reconnect", "dial", linkFailureReason(err), time.Now())
	}
	outage.failed(t.Context(), "peer_reconnect", "inspect", linkFailureReason(context.DeadlineExceeded), time.Now())
	// Flapping between failures during one outage must not re-arm either alert.
	outage.failed(t.Context(), "peer_reconnect", "dial", "dns", time.Now())
	outage.failed(t.Context(), "peer_reconnect", "inspect", "timeout", time.Now())
	if strings.Contains(buf.String(), "private") || strings.Count(buf.String(), "\n") != 2 || !strings.Contains(buf.String(), `"reason":"dns"`) || !strings.Contains(buf.String(), `"reason":"timeout"`) {
		t.Fatalf("unexpected diagnostics: %s", buf.String())
	}
	for err, want := range map[error]string{syscall.ECONNRESET: "reset", syscall.EHOSTUNREACH: "unreachable", syscall.ECONNREFUSED: "refused", io.EOF: "closed", errors.New("private"): "transport"} {
		if got := linkFailureReason(err); got != want {
			t.Fatalf("reason = %s, want %s", got, want)
		}
	}
}

func TestOnlyUnexpectedActiveRelayDisconnectReported(t *testing.T) {
	buf := captureLinkReports(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	leg := &livenessPath{}
	relay := &libp2pRelay{leg: leg, wake: make(chan struct{}, 1)}
	ep := &libp2pEndpoint{ctx: ctx, reservations: map[*libp2pRelay]struct{}{relay: {}}, reservationsReady: make(chan struct{})}
	ep.pathChanged("", leg)
	if buf.Len() != 0 {
		t.Fatal("reported a retired relay")
	}
	ep.activeRelays = []*libp2pRelay{relay}
	relay.leg = leg
	ep.pathChanged("", leg)
	ep.pathChanged("", leg)
	cancel()
	relay.leg = leg
	ep.pathChanged("", leg)
	if strings.Count(buf.String(), "relay_disconnect") != 1 {
		t.Fatalf("disconnect reports = %s", buf.String())
	}
}

func TestPairingServiceDiagnostics(t *testing.T) {
	buf := captureLinkReports(t)
	relay, err := newPairingRelay("https://private.example", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	status := 503
	relay.client.Transport = pairingRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("private-payload"))}, nil
	})
	for _, code := range []int{503, 503, 204, 503, 429, 404} {
		status = code
		_ = relay.post(t.Context(), "v1/codes", struct{}{}, 204, nil, nil)
	}
	if strings.Count(buf.String(), "http_503") != 2 || strings.Count(buf.String(), "http_429") != 1 || strings.Count(buf.String(), "\n") != 3 || strings.Contains(buf.String(), "private") {
		t.Fatalf("unexpected HTTP diagnostics: %s", buf.String())
	}
}
