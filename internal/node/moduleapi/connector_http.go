package moduleapi

import (
	"net/http"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	// ConnectorHTTPDefaultTimeout is applied when HTTPRequest.Timeout is zero.
	ConnectorHTTPDefaultTimeout = 15 * time.Second
	// ConnectorHTTPMaxTimeout caps HTTPRequest.Timeout regardless of caller input.
	ConnectorHTTPMaxTimeout = 30 * time.Second
	// ConnectorHTTPMaxRequestBytes caps outbound connector HTTP request bodies.
	ConnectorHTTPMaxRequestBytes = 1 << 20 // 1 MiB
	// ConnectorHTTPMaxResponseBytes caps inbound connector HTTP response bodies.
	ConnectorHTTPMaxResponseBytes = 2 << 20 // 2 MiB
)

// ConnectorAccountSummary is a secret-free description of a user-configured
// connector account owned by the Node.
type ConnectorAccountSummary = protocol.ConnectorAccountSummary

// HTTPRequest describes an outbound HTTPS request executed by the Node using
// credentials owned by a user-configured connector account.
type HTTPRequest struct {
	// Method must be one of GET, POST, PUT, PATCH, DELETE, or HEAD.
	Method string
	// URL must be an absolute HTTPS URL whose origin is in the connector
	// account's allowlist.
	URL string
	// Headers holds optional non-credential request headers. Authentication and
	// hop-by-hop headers (Authorization, Cookie, Proxy-Authorization, Host,
	// Connection, Transfer-Encoding, Content-Length, Upgrade, etc.) are rejected.
	Headers map[string]string
	// Body is the optional request body, capped at ConnectorHTTPMaxRequestBytes.
	Body []byte
	// Timeout optionally bounds the request duration (default 15s, max 30s,
	// always bounded by ctx).
	Timeout time.Duration
}

// HTTPResponse is the sanitized HTTP response returned by Host.ConnectorHTTP.
// Sensitive headers (Authorization, Cookie, Set-Cookie, Proxy-Authorization,
// WWW-Authenticate, Proxy-Authenticate, etc.) are always removed, and any
// response echoing protected credential material is rejected.
type HTTPResponse struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}
