//go:build !sailry_no_remote

package link

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
	"golang.org/x/net/idna"
)

const maxPairingResponse = 12 * 1024
const pairingRetryDelay = 500 * time.Millisecond

type PairingClaim struct {
	mu      sync.Mutex
	origin  string
	pin     string
	request string
}

func (*PairingClaim) String() string   { return "PairingClaim([REDACTED])" }
func (*PairingClaim) GoString() string { return "PairingClaim([REDACTED])" }

type pairingRelay struct {
	outage linkOutage
	base   *url.URL
	client *http.Client
	now    func() time.Time
}

type pairingCode struct {
	code        string
	expiresAtMS uint64
	cancelToken string
}

type pairingRetryError struct {
	*protocol.Fault
	delay time.Duration
}

func (failure *pairingRetryError) Unwrap() error { return failure.Fault }

func newPairingRelay(origin string, now func() time.Time) (*pairingRelay, error) {
	if origin == "" {
		origin = DefaultPairingService
	}
	base, err := url.Parse(origin)
	if err != nil {
		return nil, invalidPairingExchange()
	}
	ip := net.ParseIP(base.Hostname())
	loopback := ip != nil && ip.IsLoopback()
	if !(base.Scheme == "https" || base.Scheme == "http" && loopback) || base.Hostname() == "" ||
		urlHasCredentials(base) || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" ||
		strings.Contains(origin, "#") || base.Opaque != "" || base.Path != "" && base.Path != "/" {
		return nil, invalidPairingExchange()
	}
	if err := normalizeURLHost(base); err != nil {
		return nil, invalidPairingExchange()
	}
	base.Path = "/"
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true
	transport.ForceAttemptHTTP2 = false
	transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	if loopback {
		transport.Proxy = nil
	}
	client := &http.Client{
		Transport: transport, Timeout: ioTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &pairingRelay{base: base, client: client, now: now}, nil
}

func (link *Link) PairPIN(ctx context.Context, origin, pin string, claim *PairingClaim) (EndpointAddress, error) {
	return link.PairPINForRole(ctx, origin, pin, claim, PairingRemote)
}

func (link *Link) PairPINForRole(ctx context.Context, origin, pin string, claim *PairingClaim, role PairingRole) (EndpointAddress, error) {
	if !role.public() {
		return EndpointAddress{}, invalidLink("invalid pairing role")
	}
	return link.pairPINSelected(ctx, origin, pin, nil, claim, role)
}

func (link *Link) PairPINOnNetwork(ctx context.Context, origin, pin string, selection protocol.NetworkSelection, claim *PairingClaim) (EndpointAddress, error) {
	relays, err := NetworkRelayURLs(ctx, selection)
	if err != nil {
		return EndpointAddress{}, err
	}
	return link.pairPINSelected(ctx, origin, pin, relays, claim, PairingRemote)
}

func normalizeURLHost(relay *url.URL) error {
	host := strings.ToLower(relay.Hostname())
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	} else {
		canonical, err := idna.Lookup.ToASCII(host)
		if err != nil || strings.Contains(host, ":") {
			return invalidLink("invalid relay URL")
		}
		host = canonical
	}
	port := relay.Port()
	if port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return invalidLink("invalid relay URL")
		}
		port = strconv.FormatUint(number, 10)
	}
	relay.Host = host
	if strings.Contains(host, ":") {
		relay.Host = "[" + host + "]"
	}
	defaultPort := relay.Scheme == "https" && port == "443" || relay.Scheme == "http" && port == "80"
	if port != "" && !defaultPort {
		relay.Host = net.JoinHostPort(host, port)
	}
	if relay.User != nil && !urlHasCredentials(relay) {
		relay.User = nil
	}
	return nil
}

func urlHasCredentials(value *url.URL) bool {
	if value.User == nil {
		return false
	}
	_, password := value.User.Password()
	return value.User.Username() != "" || password
}

func (link *Link) pairPINSelected(ctx context.Context, origin, pin string, relays []string, claim *PairingClaim, role PairingRole) (EndpointAddress, error) {
	if claim == nil || !validPairingPIN(pin) {
		return EndpointAddress{}, invalidPairingExchange()
	}
	relay, err := newPairingRelay(strings.TrimSpace(origin), link.now)
	if err != nil {
		return EndpointAddress{}, err
	}
	defer relay.client.CloseIdleConnections()
	scoped, cancel := link.operation(ctx, false)
	defer cancel()
	request, err := claim.requestID(relay.base.String(), pin, relay.now())
	if err != nil {
		return EndpointAddress{}, err
	}
	ticket, err := link.redeemPIN(scoped, relay, request, pin)
	if err != nil {
		return EndpointAddress{}, err
	}
	// The relay released the ticket and the sharer decides whether it is
	// still valid; this clock is not compared with theirs.
	return link.pairSelected(scoped, ticket, relays, role)
}

func (link *Link) redeemPIN(ctx context.Context, relay *pairingRelay, request, pin string) (string, error) {
	var redemption struct {
		Ticket      string `json:"ticket"`
		ExpiresAtMS uint64 `json:"expires_at_ms"`
	}
	body := struct {
		RequestID string `json:"request_id"`
		Code      string `json:"code"`
	}{request, pin}
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		err := relay.post(ctx, "v1/codes/redeem", body, http.StatusOK, &redemption, []string{"ticket", "expires_at_ms"})
		if err == nil {
			return redemption.Ticket, nil
		}
		if cancelled := ctx.Err(); cancelled != nil {
			return "", cancelled
		}
		var retry *pairingRetryError
		if attempt == 1 || !errors.As(err, &retry) {
			return "", err
		}
		// Retry once with the same claim. A short rate window may end
		// before the PIN changes, but never wait a full PIN lifetime.
		waiting, release := link.timeoutContext(ctx, retry.delay)
		<-waiting.Done()
		release()
	}
}

func (claim *PairingClaim) requestID(origin, pin string, now time.Time) (string, error) {
	claim.mu.Lock()
	defer claim.mu.Unlock()
	if claim.request == "" || claim.origin != origin || claim.pin != pin {
		request, err := newPairingRequestID(now)
		if err != nil {
			return "", err
		}
		claim.origin, claim.pin, claim.request = origin, pin, request
	}
	return claim.request, nil
}

func (relay *pairingRelay) publish(ctx context.Context, invitation *Invitation, request string) (pairingCode, error) {
	now, err := pairingNowMS(relay.now())
	if err != nil {
		return pairingCode{}, err
	}
	if invitation.ExpiresAtMS() <= now {
		return pairingCode{}, pairingCodeExpired()
	}
	var code struct {
		Code        string `json:"code"`
		ExpiresAtMS uint64 `json:"expires_at_ms"`
		CancelToken string `json:"cancel_token"`
	}
	if err := relay.post(ctx, "v1/codes", struct {
		RequestID   string `json:"request_id"`
		Ticket      string `json:"ticket"`
		ExpiresAtMS uint64 `json:"expires_at_ms"`
	}{request, invitation.Ticket(), invitation.ExpiresAtMS()}, http.StatusCreated, &code, []string{"code", "expires_at_ms", "cancel_token"}); err != nil {
		return pairingCode{}, err
	}
	if !validPairingPIN(code.Code) || !validPairingRequestID(code.CancelToken) {
		return pairingCode{}, invalidPairingExchange()
	}
	code.ExpiresAtMS = min(code.ExpiresAtMS, invitation.ExpiresAtMS())
	now, err = pairingNowMS(relay.now())
	if err != nil {
		return pairingCode{}, err
	}
	if code.ExpiresAtMS <= now {
		return pairingCode{}, pairingCodeExpired()
	}
	return pairingCode{code.Code, code.ExpiresAtMS, code.CancelToken}, nil
}

func (relay *pairingRelay) cancel(ctx context.Context, code pairingCode) error {
	return relay.post(ctx, "v1/codes/cancel", struct {
		Code        string `json:"code"`
		CancelToken string `json:"cancel_token"`
	}{code.code, code.cancelToken}, http.StatusNoContent, nil, nil)
}

func (relay *pairingRelay) post(ctx context.Context, path string, body any, expected int, result any, fields []string) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return invalidPairingExchange()
	}
	endpoint := relay.base.ResolveReference(&url.URL{Path: path})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), io.NopCloser(bytes.NewReader(encoded)))
	if err != nil {
		return invalidPairingExchange()
	}
	request.ContentLength = int64(len(encoded))
	request.Header.Set("Content-Type", "application/json")
	stage := "publish"
	if path == "v1/codes/redeem" {
		stage = "redeem"
	}
	if path == "v1/codes/cancel" {
		stage = "cancel"
	}
	started := time.Now()
	response, err := relay.client.Do(request)
	if err != nil {
		relay.outage.failed(ctx, "pairing", stage, linkFailureReason(err), started)
		fault := &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "pairing service request failed"}
		if ctx.Err() == nil && pairingNetworkRetryable(err) {
			return &pairingRetryError{fault, pairingRetryDelay}
		}
		return fault
	}
	defer response.Body.Close()
	if response.StatusCode != expected {
		if response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500 {
			reason := "http_5xx"
			switch response.StatusCode {
			case 429, 500, 502, 503, 504:
				reason = "http_" + strconv.Itoa(response.StatusCode)
			}
			relay.outage.failed(ctx, "pairing", stage, reason, started)
		}
		switch response.StatusCode {
		case http.StatusNotFound, http.StatusGone:
			return pairingCodeExpired()
		case http.StatusConflict:
			return &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "pairing request conflict"}
		case http.StatusTooManyRequests:
			fault := &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "pairing service rate limit"}
			if seconds, err := strconv.ParseUint(response.Header.Get("Retry-After"), 10, 8); err == nil && seconds > 0 && seconds <= 5 {
				return &pairingRetryError{fault, time.Duration(seconds) * time.Second}
			}
			return fault
		default:
			fault := &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: fmt.Sprintf("pairing service returned HTTP %d", response.StatusCode)}
			if pairingResponseRetryable(response) {
				return &pairingRetryError{fault, pairingRetryDelay}
			}
			return fault
		}
	}
	relay.outage = linkOutage{}
	if expected == http.StatusNoContent {
		return nil
	}
	if response.ContentLength > maxPairingResponse {
		return invalidPairingExchange()
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxPairingResponse+1))
	if len(data) > maxPairingResponse {
		return invalidPairingExchange()
	}
	if err != nil {
		fault := &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "pairing service response failed"}
		if ctx.Err() == nil && pairingNetworkRetryable(err) {
			return &pairingRetryError{fault, pairingRetryDelay}
		}
		return fault
	}
	if protocol.DecodeObject(data, result, fields, true) != nil {
		return invalidPairingExchange()
	}
	return nil
}

func pairingResponseRetryable(response *http.Response) bool {
	if response.StatusCode != http.StatusBadGateway && response.StatusCode != http.StatusServiceUnavailable && response.StatusCode != http.StatusGatewayTimeout {
		return false
	}
	if response.ContentLength > maxPairingResponse {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxPairingResponse+1))
	if err != nil || len(data) > maxPairingResponse {
		return false
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return true
	}
	var failure struct {
		Error string `json:"error"`
	}
	return protocol.DecodeObject(data, &failure, []string{"error"}, true) == nil && failure.Error == "unavailable"
}

func pairingNetworkRetryable(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return !dns.IsNotFound && (dns.IsTimeout || dns.IsTemporary)
	}
	var network net.Error
	if errors.As(err, &network) && network.Timeout() {
		return true
	}
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH)
}

func newPairingRequestID(now time.Time) (string, error) {
	milliseconds, err := pairingNowMS(now)
	if err != nil {
		return "", err
	}
	var random [26]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "pairing exchange is unavailable"}
	}
	return fmt.Sprintf("%012x%s", milliseconds, hex.EncodeToString(random[:])), nil
}

func pairingNowMS(now time.Time) (uint64, error) {
	if now.UnixMilli() < 0 {
		return 0, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "pairing exchange is unavailable"}
	}
	return uint64(now.UnixMilli()), nil
}

func validPairingPIN(pin string) bool {
	if len(pin) != 6 {
		return false
	}
	for _, character := range []byte(pin) {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func validPairingRequestID(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range []byte(value) {
		if !(character >= '0' && character <= '9' || character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}

func invalidPairingExchange() error {
	return invalidLink("invalid pairing exchange")
}

func pairingCodeExpired() error {
	return &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "pairing code is unavailable"}
}
