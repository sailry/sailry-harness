package model

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	link "github.com/sailry/sailry-harness/internal/link/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
	"golang.org/x/net/http/httpguts"
)

const pluginStallTimeout = 600 * time.Second

func pluginAddress(value string) (*url.URL, error) {
	address, err := url.Parse(value)
	if err != nil || address.Host == "" || address.User != nil || address.Fragment != "" {
		return nil, &Failure{Kind: InvalidRequest, Message: "model request has an invalid URL or header"}
	}
	if address.Scheme == "https" {
		return address, nil
	}
	if address.Scheme == "http" && (address.Hostname() == "localhost" || net.ParseIP(address.Hostname()).IsLoopback()) {
		return address, nil
	}
	return nil, &Failure{Kind: InvalidRequest, Message: "model request has an invalid URL or header"}
}

func pluginOrigin(address *url.URL) string {
	port := address.Port()
	if address.Scheme == "https" && port == "443" || address.Scheme == "http" && port == "80" {
		port = ""
	}
	return strings.ToLower(address.Scheme) + "://" + strings.ToLower(address.Hostname()) + ":" + port
}

func validPluginHeader(name, value string) bool {
	if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
		return false
	}
	switch strings.ToLower(name) {
	case "host", "connection", "content-length", "transfer-encoding", "proxy-authorization", "proxy-authenticate", "upgrade", "trailer":
		return false
	}
	return true
}

func (model *pluginModel) send(ctx context.Context, prepared protocol.PluginModelAdapterWirePrepared, budget int) (*http.Response, error) {
	endpoint, err := pluginAddress(model.binding.Provider.Endpoint)
	if err != nil {
		return nil, err
	}
	target, err := pluginAddress(prepared.Url)
	if err != nil {
		return nil, err
	}
	sameOrigin := pluginOrigin(endpoint) == pluginOrigin(target)
	declared := sameOrigin
	for _, origin := range model.capture.Declaration.Origins {
		candidate, err := pluginAddress(origin)
		if err == nil && pluginOrigin(candidate) == pluginOrigin(target) {
			declared = true
		}
	}
	if !declared {
		return nil, &Failure{Kind: InvalidRequest, Message: "model request origin was not declared"}
	}
	headers := http.Header{}
	for name, value := range prepared.Headers {
		if !validPluginHeader(name, value) {
			return nil, &Failure{Kind: InvalidRequest, Message: "model request has an invalid URL or header"}
		}
		if previous := headers.Values(name); len(previous) > 0 && previous[0] != value {
			return nil, &Failure{Kind: InvalidRequest, Message: "model translation returned conflicting values for the same HTTP header"}
		}
		headers.Set(name, value)
	}
	if sameOrigin {
		for name, values := range model.capture.Headers {
			for _, value := range values {
				if !validPluginHeader(name, value) {
					return nil, &Failure{Kind: InvalidRequest, Message: "model credential header is invalid"}
				}
			}
			headers[name] = append([]string(nil), values...)
		}
	}
	if injection := prepared.Credential; injection != nil {
		if !sameOrigin {
			return nil, &Failure{Kind: InvalidRequest, Message: "model credentials cannot leave the configured origin"}
		}
		value := injection.Template
		for _, slot := range []struct {
			token  string
			secret *protocol.Secret
		}{{"{access}", model.capture.Access}, {"{key}", model.capture.Key}} {
			if strings.Contains(value, slot.token) {
				if slot.secret == nil {
					return nil, &Failure{Kind: NotConfigured, Message: "model credential is unavailable"}
				}
				value = strings.ReplaceAll(value, slot.token, slot.secret.Expose())
			}
		}
		if strings.ContainsAny(value, "{}") || !validPluginHeader(injection.Header, value) {
			return nil, &Failure{Kind: InvalidRequest, Message: "model credential header is invalid"}
		}
		headers.Set(injection.Header, value)
	}
	hasUserAgent := false
	for name := range headers {
		if strings.EqualFold(name, "user-agent") {
			hasUserAgent = true
			break
		}
	}
	if !hasUserAgent {
		headers.Set("User-Agent", "Sailry/"+link.CurrentProductVersion())
	}
	body := ""
	if prepared.Body != nil {
		body = *prepared.Body
	}
	size := len(prepared.Url) + len(body)
	for name, values := range headers {
		for _, value := range values {
			size += len(name) + len(value)
		}
	}
	if size > min(budget, pluginRequestBytes) {
		return nil, pluginResourceFailure()
	}
	method := ""
	switch prepared.Method {
	case protocol.PluginModelAuthMethodGet:
		method = http.MethodGet
	case protocol.PluginModelAuthMethodPost:
		method = http.MethodPost
	default:
		return nil, &Failure{Kind: InvalidRequest, Message: "model request method is invalid"}
	}
	owner, cancel := context.WithCancel(ctx)
	request, err := http.NewRequestWithContext(owner, method, target.String(), bytes.NewBufferString(body))
	if err != nil {
		cancel()
		return nil, &Failure{Kind: InvalidRequest, Message: "model request is invalid"}
	}
	request.Header = headers
	captureDispatch(request.Context())
	stalled := &atomic.Bool{}
	timer := time.AfterFunc(pluginStallTimeout, func() { stalled.Store(true); cancel() })
	response, err := model.client.Do(request)
	headersInTime := timer.Stop()
	if err != nil || !headersInTime {
		cancel()
		if response != nil && response.Body != nil {
			response.Body.Close()
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !headersInTime {
			return nil, stallError{idle: pluginStallTimeout}
		}
		if response == nil {
			if failure := certificateVerificationFailure(err, model.capture.Secrets...); failure != nil {
				return nil, failure
			}
		}
		return nil, &Failure{Kind: Network, Message: "model connection failed", tcpDialTimeout: response == nil && isTCPDialTimeout(err)}
	}
	response.Body = &stallBody{ReadCloser: response.Body, limit: pluginStallTimeout, timer: timer, cancel: cancel, stalled: stalled}
	return response, nil
}

func (model *pluginModel) containsCredential(value string) bool {
	for _, secret := range model.capture.ResponseCredentials {
		if token := secret.Expose(); token != "" && strings.Contains(value, token) {
			return true
		}
	}
	return false
}

// Redact echoes before translation without rejecting the entire stream. Edit
// only JSON strings so credentials cannot invalidate numbers or framing.
func (model *pluginModel) redactResponse(value string) string {
	secrets := model.capture.ResponseCredentials
	if len(secrets) == 0 || !model.containsCredential(value) && strings.IndexByte(value, '\\') < 0 {
		return value
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || !strings.ContainsRune(`[{"`, rune(trimmed[0])) {
		return safeDiagnostic(value, secrets)
	}
	decoder := jsontext.NewDecoder(strings.NewReader(value), jsontext.AllowDuplicateNames(true))
	var out strings.Builder
	last := 0
	for {
		before := int(decoder.InputOffset())
		token, err := decoder.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			// Adapters can also receive plain text events and error bodies.
			return safeDiagnostic(value, secrets)
		}
		if token.Kind() != '"' {
			continue
		}
		text := token.String()
		if !model.containsCredential(text) {
			continue
		}
		end := int(decoder.InputOffset())
		start := before + strings.IndexByte(value[before:end], '"')
		out.WriteString(value[last:start])
		quoted, _ := json.Marshal(safeDiagnostic(text, secrets))
		out.Write(quoted)
		last = end
	}
	if last == 0 {
		return value
	}
	out.WriteString(value[last:])
	return out.String()
}

func (model *pluginModel) publicHeaders(headers http.Header) map[string][]string {
	result := map[string][]string{}
	for _, name := range []string{"content-type", "retry-after"} {
		for _, value := range headers.Values(name) {
			if !model.containsCredential(value) {
				result[name] = append(result[name], value)
			}
		}
	}
	return result
}

func pluginHTTPClass(status int) FailureKind {
	switch {
	case status == 401 || status == 403:
		return Authentication
	case status == 429:
		return RateLimited
	case status == 408 || status >= 500 && status <= 599:
		return Unavailable
	case status >= 400 && status <= 499:
		return InvalidRequest
	default:
		return Unavailable
	}
}
