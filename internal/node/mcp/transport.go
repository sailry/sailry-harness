package mcp

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/egoist/mygo/netproxy"
	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type Launch struct {
	Kind            string
	ProtocolVersion string
	Command         string
	Args            []string
	Env             map[string]string
	Directory       string
	URL             string
	Headers         map[string]string
	OAuth           auth.OAuthHandler
	Client          *http.Client
	Environment     []string
	OnToolsChanged  func()
}

func (launch Launch) identity() any {
	environment := make(map[string]string, len(launch.Env))
	for name, value := range launch.Env {
		if name != "SAILRY_PLUGIN_SETTINGS_FILE" {
			environment[name] = value
		}
	}
	return []any{launch.Kind, launch.Command, launch.Args, environment, launch.Directory, launch.URL, launch.Headers, launch.Environment, launch.ProtocolVersion}
}

func Open(ctx context.Context, launch Launch, elicit func(context.Context, *sdk.ElicitRequest) (*sdk.ElicitResult, error)) (*sdk.ClientSession, error) {
	options := &sdk.ClientOptions{
		Capabilities: &sdk.ClientCapabilities{Elicitation: &sdk.ElicitationCapabilities{
			Form: &sdk.FormElicitationCapabilities{}, URL: &sdk.URLElicitationCapabilities{},
		}}, ElicitationHandler: elicit,
	}
	if launch.OnToolsChanged != nil {
		onChange := launch.OnToolsChanged
		options.ToolListChangedHandler = func(context.Context, *sdk.ToolListChangedRequest) { onChange() }
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "Sailry", Version: "1"}, options)
	var transport sdk.Transport
	lastStatus := new(atomic.Int32)
	switch launch.Kind {
	case "stdio":
		command, err := stdioCommand(launch)
		if err != nil {
			return nil, err
		}
		transport = commandTransport{command: command}
	case "streamable-http", "sse":
		httpClient := launch.Client
		if httpClient == nil {
			httpClient = &http.Client{Transport: netproxy.Transport()}
		}
		configured := *httpClient
		base := configured.Transport
		if base == nil {
			base = http.DefaultTransport
		}
		origin, err := url.Parse(launch.URL)
		if err != nil || origin.Host == "" || origin.User != nil || origin.Scheme != "http" && origin.Scheme != "https" {
			return nil, invalid("MCP URL is invalid")
		}
		configured.Transport = headerTransport{base: base, headers: launch.Headers, origin: origin, lastStatus: lastStatus}
		configured.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		if launch.Kind == "sse" {
			transport = &sdk.SSEClientTransport{Endpoint: launch.URL, HTTPClient: &configured, MaxEventSize: maxMessage}
		} else {
			transport = &sdk.StreamableClientTransport{
				Endpoint: launch.URL, HTTPClient: &configured, OAuthHandler: launch.OAuth, MaxRetries: -1, MaxEventSize: maxMessage,
			}
		}
	default:
		return nil, invalid("unsupported MCP transport")
	}
	session, err := client.Connect(ctx, transport, &sdk.ClientSessionOptions{ProtocolVersion: launch.ProtocolVersion})
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, cancelled()
		}
		var fault *protocol.Fault
		if errors.As(err, &fault) {
			// The SDK may wrap a local fault with the request URL.
			return nil, fault
		}
		status := int(lastStatus.Load())
		reason := classifyConnectError(launch.Kind, err, status)
		if status != 0 {
			slog.Warn("mcp connect failed", "kind", launch.Kind, "status", status, "reason", reason)
		} else {
			if launch.Kind != "stdio" && reason == "MCP server is unavailable" {
				reason = "MCP connection failed before receiving an HTTP response"
			}
			slog.Warn("mcp connect failed", "kind", launch.Kind, "reason", reason)
		}
		return nil, unavailableWith(reason)
	}
	return session, nil
}

// StdioHandshakeExit identifies a helper that terminated during initialize,
// before any tool calls could have been sent.
const StdioHandshakeExit = "MCP process exited before handshake completed"

func classifyConnectError(kind string, err error, status int) string {
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "MCP server connection timed out"
		}
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return "MCP server connection timed out"
		}
	}
	if status == http.StatusMethodNotAllowed {
		switch kind {
		case "sse":
			return "MCP server rejected SSE (HTTP 405); try Streamable HTTP"
		case "streamable-http":
			return "MCP server rejected Streamable HTTP (HTTP 405); try SSE"
		default:
			return "MCP server returned HTTP 405 (Method Not Allowed)"
		}
	}
	if status == http.StatusUnauthorized {
		return "MCP server requires authentication (HTTP 401)"
	}
	if status == http.StatusForbidden {
		return "MCP server denied access (HTTP 403)"
	}
	if status >= 300 && status < 400 {
		return fmt.Sprintf("MCP server redirected (HTTP %d); check the endpoint URL", status)
	}
	if status >= 400 {
		if text := http.StatusText(status); text != "" {
			return fmt.Sprintf("MCP server returned HTTP %d (%s)", status, text)
		}
		return fmt.Sprintf("MCP server returned HTTP %d", status)
	}
	if err == nil {
		return "MCP server is unavailable"
	}
	msg := err.Error()
	if kind == "sse" && strings.Contains(msg, "missing endpoint") {
		return "MCP SSE endpoint did not send an event stream; try Streamable HTTP"
	}
	if kind == "streamable-http" || kind == "sse" {
		var incomplete *responseReadError
		switch {
		case errors.As(err, &incomplete):
			return "MCP handshake response was too large or interrupted"
		case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.ECONNABORTED), errors.Is(err, syscall.EPIPE):
			return "MCP server connection was reset"
		case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETDOWN):
			return "MCP server network is unreachable"
		case status == 0 && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)):
			return "MCP server closed the connection before responding"
		}
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "MCP server refused connection"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "MCP server host could not be resolved"
	}
	var unknownAuth x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var certErr x509.CertificateInvalidError
	var tlsRecord tls.RecordHeaderError
	if errors.As(err, &unknownAuth) || errors.As(err, &hostErr) || errors.As(err, &certErr) || errors.As(err, &tlsRecord) {
		return "MCP server TLS handshake failed"
	}
	if strings.Contains(strings.ToLower(msg), "protocol version") {
		return "MCP server protocol version is not supported"
	}
	if status >= 200 && status < 300 {
		return fmt.Sprintf("MCP handshake failed after HTTP %d", status)
	}
	if kind == "stdio" && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(msg, "connection closed")) {
		return StdioHandshakeExit
	}
	return "MCP server is unavailable"
}

type headerTransport struct {
	base       http.RoundTripper
	headers    map[string]string
	origin     *url.URL
	lastStatus *atomic.Int32
}

// responseReadError distinguishes an incomplete response from a request the
// server rejected. The SDK wraps RoundTripper errors as rejections, but this
// response has already arrived and the operation's result remains unknown.
type responseReadError struct{ err error }

func (failure *responseReadError) Error() string { return failure.err.Error() }
func (failure *responseReadError) Unwrap() error { return failure.err }

func (transport headerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	copy := request.Clone(request.Context())
	copy.Header = request.Header.Clone()
	if transport.origin != nil && strings.EqualFold(copy.URL.Scheme, transport.origin.Scheme) && strings.EqualFold(copy.URL.Host, transport.origin.Host) {
		for name, value := range transport.headers {
			switch strings.ToLower(name) {
			case "host", "content-length", "transfer-encoding", "content-type", "accept", "mcp-session-id", "mcp-protocol-version", "last-event-id":
				continue
			}
			if copy.Header.Get(name) == "" {
				copy.Header.Set(name, value)
			}
		}
	}
	if transport.lastStatus != nil {
		transport.lastStatus.Store(0)
	}
	response, err := transport.base.RoundTrip(copy)
	if err != nil {
		return response, err
	}
	if response != nil && transport.lastStatus != nil {
		transport.lastStatus.Store(int32(response.StatusCode))
	}
	if response == nil || response.Body == nil {
		return response, nil
	}
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if response.StatusCode < 200 || response.StatusCode >= 300 || mediaType != "application/json" {
		return response, nil
	}
	// SDK v1.8.0 treats a JSON body read failure as a failure of the entire
	// MCP connection, even when only that request was cancelled. Finish its
	// bounded body read here so cancellation stays on the per-request error
	// path. SSE remains streamed, and HTTP errors remain available to OAuth.
	body, err := io.ReadAll(io.LimitReader(response.Body, maxMessage+1))
	response.Body.Close()
	if err != nil {
		return nil, &responseReadError{err: err}
	}
	if len(body) > maxMessage {
		return nil, &responseReadError{err: fmt.Errorf("MCP response exceeds %d bytes", maxMessage)}
	}
	response.Body = io.NopCloser(bytes.NewReader(body))
	return response, nil
}

func ServerOptions(server protocol.PluginMcpServer) protocol.PluginMcpOptions {
	switch value := server.Data.(type) {
	case protocol.PluginMcpServerStdioPayload:
		return protocol.PluginMcpOptions{Exclusive: value.Exclusive, KeepImages: value.KeepImages, Reuse: value.Reuse}
	case *protocol.PluginMcpServerStdioPayload:
		return protocol.PluginMcpOptions{Exclusive: value.Exclusive, KeepImages: value.KeepImages, Reuse: value.Reuse}
	case protocol.PluginMcpServerHttpPayload:
		return protocol.PluginMcpOptions{Exclusive: value.Exclusive, KeepImages: value.KeepImages, Reuse: value.Reuse}
	case *protocol.PluginMcpServerHttpPayload:
		return protocol.PluginMcpOptions{Exclusive: value.Exclusive, KeepImages: value.KeepImages, Reuse: value.Reuse}
	case protocol.PluginMcpServerSsePayload:
		return protocol.PluginMcpOptions{Exclusive: value.Exclusive, KeepImages: value.KeepImages, Reuse: value.Reuse}
	case *protocol.PluginMcpServerSsePayload:
		return protocol.PluginMcpOptions{Exclusive: value.Exclusive, KeepImages: value.KeepImages, Reuse: value.Reuse}
	default:
		return protocol.DefaultPluginMcpOptions()
	}
}
