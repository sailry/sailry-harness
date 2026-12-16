//go:build !sailry_no_connectors

package node

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/egoist/mygo/netproxy"
	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	"golang.org/x/net/http/httpguts"
)

const (
	connectorHTTPMaxRedirects     = 5
	connectorHTTPMaxURLBytes      = 8192
	connectorHTTPMaxHeaderCount   = 128
	connectorHTTPMaxHeaderBytes   = 64 * 1024
	connectorHTTPDefaultUserAgent = "Sailry/" + identity.FrameworkVersion
)

type connectorTargetHostKey struct{}

var defaultConnectorHTTPTransport = sync.OnceValue(func() http.RoundTripper {
	base := netproxy.Transport().Clone()
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	baseDial := base.DialContext
	if baseDial == nil {
		baseDial = dialer.DialContext
	}
	base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid connector HTTP destination"}
		}
		if targetHost, ok := ctx.Value(connectorTargetHostKey{}).(string); ok &&
			!strings.EqualFold(strings.Trim(host, "[]"), strings.Trim(targetHost, "[]")) {
			return baseDial(ctx, network, addr)
		}
		addrs, err := validateConnectorTargetHost(ctx, host)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range addrs {
			conn, dialErr := baseDial(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "connector HTTP dial failed"}
	}
	return base
})

func (node *Node) connectorHTTPTransport() (http.RoundTripper, bool) {
	if node == nil || node.auth == nil {
		return defaultConnectorHTTPTransport(), false
	}
	node.auth.mu.Lock()
	rt := node.auth.connectorTransport
	node.auth.mu.Unlock()
	if rt == nil {
		return defaultConnectorHTTPTransport(), false
	}
	return rt, true
}

func (node *Node) listConnectorAccounts(ctx context.Context) ([]moduleapi.ConnectorAccountSummary, error) {
	if node == nil || node.profile == nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node is unavailable"}
	}
	ctx = node.pluginContext(ctx)
	var summaries []moduleapi.ConnectorAccountSummary
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		summaries, err = store.ListConnectorAccounts(ctx, db)
		return err
	})
	return summaries, err
}

func (node *Node) connectorHTTP(ctx context.Context, account protocol.ConnectorAccountID, req moduleapi.HTTPRequest) (moduleapi.HTTPResponse, error) {
	if node == nil || node.profile == nil {
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node is unavailable"}
	}
	ctx = node.pluginContext(ctx)
	if account == (protocol.ConnectorAccountID{}) {
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "connector account ID is required"}
	}
	var record store.ConnectorRecord
	var declaration protocol.PluginConnectorDeclaration
	var projection protocol.PluginConnectorConnection
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		record, declaration, projection, err = store.ResolveConnectorAccount(ctx, db, account)
		return err
	})
	if err != nil {
		return moduleapi.HTTPResponse{}, err
	}

	return node.connectorAccountHTTP(ctx, projection.Package, record, declaration, req)
}

func (node *Node) connectorAccountHTTP(ctx context.Context, pkg protocol.PluginReference, record store.ConnectorRecord, declaration protocol.PluginConnectorDeclaration, req moduleapi.HTTPRequest) (moduleapi.HTTPResponse, error) {
	if !allowedConnectorHTTPMethod(req.Method) {
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "HTTP method is not allowed for connector requests"}
	}
	if len(req.Body) > moduleapi.ConnectorHTTPMaxRequestBytes {
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "connector HTTP request body exceeds 1 MiB limit"}
	}
	if req.Timeout < 0 {
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "connector HTTP timeout must not be negative"}
	}
	timeout := req.Timeout
	if timeout == 0 {
		timeout = moduleapi.ConnectorHTTPDefaultTimeout
	}
	if timeout > moduleapi.ConnectorHTTPMaxTimeout {
		timeout = moduleapi.ConnectorHTTPMaxTimeout
	}

	targetURL, targetOrigin, err := parseConnectorRequestURL(req.URL)
	if err != nil {
		return moduleapi.HTTPResponse{}, err
	}
	callerHeaders, err := prepareConnectorCallerHeaders(req.Headers)
	if err != nil {
		return moduleapi.HTTPResponse{}, err
	}

	// Enforce the per-connector host allowlist, HTTP injection authorization,
	// and caller header-collision checks BEFORE acquiring or refreshing
	// credentials so disallowed calls never trigger OAuth renewals or CLI runs.
	allowedOrigins, err := store.ConnectorAllowedOrigins(pkg, record, declaration)
	if err != nil {
		return moduleapi.HTTPResponse{}, err
	}
	if !slices.Contains(allowedOrigins, targetOrigin) {
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector request host is not in the account allowlist"}
	}
	plan, err := planConnectorHTTPInjections(callerHeaders, pkg, record, declaration, targetOrigin)
	if err != nil {
		return moduleapi.HTTPResponse{}, err
	}

	grant, err := node.connectorAccess(ctx, record, declaration)
	if err != nil {
		return moduleapi.HTTPResponse{}, sanitizeConnectorError(err, collectConnectorSecrets(record, nil, nil))
	}

	transport, customTransport := node.connectorHTTPTransport()
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if !customTransport {
		reqCtx = context.WithValue(reqCtx, connectorTargetHostKey{}, targetURL.Hostname())
	}

	bitable := store.IsNativeConnectorReference(pkg) && pkg.Name == "bitable" && record.Connector == "bitable"
	table := store.IsNativeConnectorReference(pkg) && pkg.Name == record.Connector && (pkg.Name == "tencentdocs" || pkg.Name == "dingtable" || pkg.Name == "wecomtable")
	if table {
		if err := node.prepareTableRequest(reqCtx, transport, &record, targetURL, req.Method, callerHeaders); err != nil {
			return moduleapi.HTTPResponse{}, err
		}
	}
	if bitable {
		if targetOrigin != "https://open.feishu.cn" || !strings.HasPrefix(targetURL.Path, "/open-apis/bitable/v1/") {
			return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "Bitable API required"}
		}
		tenant, err := feishuTenantToken(reqCtx, transport, record.Fields["app_id"], record.Secrets["token"])
		if err != nil {
			return moduleapi.HTTPResponse{}, err
		}
		// Only inject the tenant token. Keep both values in the redaction set.
		record.Secrets = map[string]protocol.Secret{"token": tenant, "app_secret": record.Secrets["token"]}
	}
	headers, protected, err := applyConnectorHTTPInjections(callerHeaders, record, declaration, plan, grant)
	if err != nil {
		return moduleapi.HTTPResponse{}, sanitizeConnectorError(err, protected)
	}
	if table && pkg.Name == "wecomtable" {
		// WeCom requires a query token. Never send it as a header too.
		targetURL.RawQuery = url.Values{"access_token": {headers.Get("Access-Token")}}.Encode()
		headers.Del("Access-Token")
	}
	if headers.Get("User-Agent") == "" {
		headers.Set("User-Agent", connectorHTTPDefaultUserAgent)
	}

	var bodyReader io.Reader
	if len(req.Body) > 0 {
		bodyReader = bytes.NewReader(req.Body)
	}
	httpReq, err := http.NewRequestWithContext(reqCtx, req.Method, targetURL.String(), bodyReader)
	if err != nil {
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid connector HTTP request"}
	}
	httpReq.Header = headers
	if !customTransport {
		if httpTransport, ok := transport.(*http.Transport); ok && httpTransport.Proxy != nil {
			if proxyURL, proxyErr := httpTransport.Proxy(httpReq); proxyErr == nil && proxyURL != nil {
				if _, err := validateConnectorTargetHost(reqCtx, targetURL.Hostname()); err != nil {
					return moduleapi.HTTPResponse{}, err
				}
			}
		}
	}

	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if bitable || table {
				return http.ErrUseLastResponse
			}
			if len(via) > connectorHTTPMaxRedirects {
				return &protocol.Fault{Code: protocol.ErrorCodeLimitExceeded, Message: "connector HTTP request exceeded redirect limit"}
			}
			if next.URL == nil || !strings.EqualFold(next.URL.Scheme, "https") {
				return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector HTTP redirect target requires HTTPS"}
			}
			nextOrigin, originErr := store.CanonicalHTTPSOrigin(next.URL)
			if originErr != nil {
				return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector HTTP redirect target is invalid"}
			}
			if nextOrigin != targetOrigin || !slices.Contains(allowedOrigins, nextOrigin) {
				return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector HTTP redirect target is outside the account allowlist"}
			}
			next.Header.Del("Cookie")
			next.Header.Del("Proxy-Authorization")
			return nil
		},
	}

	resp, err := client.Do(httpReq)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		var fault *protocol.Fault
		if errors.As(err, &fault) {
			return moduleapi.HTTPResponse{}, sanitizeConnectorError(fault, protected)
		}
		if ctx.Err() != nil {
			return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "connector HTTP request was cancelled"}
		}
		if reqCtx.Err() != nil {
			return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "connector HTTP request timed out"}
		}
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "connector HTTP request failed"}
	}

	if resp.ContentLength > moduleapi.ConnectorHTTPMaxResponseBytes {
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeLimitExceeded, Message: "connector HTTP response exceeds 2 MiB limit"}
	}
	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, moduleapi.ConnectorHTTPMaxResponseBytes+1))
	if readErr != nil {
		if ctx.Err() != nil {
			return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "connector HTTP request was cancelled"}
		}
		if reqCtx.Err() != nil {
			return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "connector HTTP request timed out"}
		}
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "connector HTTP response read failed"}
	}
	if len(respBody) > moduleapi.ConnectorHTTPMaxResponseBytes {
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeLimitExceeded, Message: "connector HTTP response exceeds 2 MiB limit"}
	}

	cleanHeaders, err := sanitizeConnectorResponseHeaders(resp.Header)
	if err != nil {
		return moduleapi.HTTPResponse{}, err
	}
	if responseExposesSecret(respBody, cleanHeaders, protected) {
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector response exposed a protected credential"}
	}

	return moduleapi.HTTPResponse{
		StatusCode: resp.StatusCode,
		Headers:    cleanHeaders,
		Body:       respBody,
	}, nil
}

func allowedConnectorHTTPMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead:
		return true
	default:
		return false
	}
}

func parseConnectorRequestURL(raw string) (*url.URL, string, error) {
	if raw == "" || len(raw) > connectorHTTPMaxURLBytes || strings.Contains(raw, "#") ||
		strings.ContainsFunc(raw, func(ch rune) bool { return unicode.IsControl(ch) || unicode.IsSpace(ch) }) {
		return nil, "", &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid connector HTTP URL"}
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Opaque != "" || parsed.User != nil || parsed.Fragment != "" {
		return nil, "", &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid connector HTTP URL"}
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return nil, "", &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector HTTP requests require HTTPS"}
	}
	origin, err := store.CanonicalHTTPSOrigin(parsed)
	if err != nil {
		return nil, "", &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid connector HTTP URL"}
	}
	normalized := *parsed
	normalized.Scheme = "https"
	normalized.Host = strings.TrimPrefix(origin, "https://")
	return &normalized, origin, nil
}

func prepareConnectorCallerHeaders(input map[string]string) (http.Header, error) {
	if len(input) > connectorHTTPMaxHeaderCount {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "connector HTTP headers exceed limit"}
	}
	headers := make(http.Header, len(input))
	totalBytes := 0
	for name, value := range input {
		if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid connector HTTP header"}
		}
		if isForbiddenCallerConnectorHeader(name) {
			return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "caller-supplied header is not permitted on connector HTTP requests"}
		}
		canonical := http.CanonicalHeaderKey(name)
		if _, exists := headers[canonical]; exists {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "duplicate connector HTTP header"}
		}
		totalBytes += len(canonical) + len(value)
		if totalBytes > connectorHTTPMaxHeaderBytes {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "connector HTTP headers exceed size limit"}
		}
		headers[canonical] = []string{value}
	}
	return headers, nil
}

func isForbiddenCallerConnectorHeader(name string) bool {
	switch strings.ToLower(name) {
	case "authorization", "proxy-authorization", "cookie", "cookie2",
		"set-cookie", "set-cookie2", "host", "connection", "keep-alive",
		"proxy-connection", "content-length", "transfer-encoding", "te",
		"trailer", "upgrade", "accept-encoding":
		return true
	default:
		return false
	}
}

type connectorHTTPInjectionPlan struct {
	basicUser string
	auth      protocol.PluginConnectorAuth
	entries   []plannedConnectorInjection
}

type plannedConnectorInjection struct {
	headerName string
	injection  protocol.PluginConnectorInjection
}

// planConnectorHTTPInjections validates the connector's auth method, HTTP
// origin authorization, and caller header-collision rules before any token
// refresh or CLI execution occurs.
func planConnectorHTTPInjections(
	callerHeaders http.Header,
	pkg protocol.PluginReference,
	record store.ConnectorRecord,
	declaration protocol.PluginConnectorDeclaration,
	targetOrigin string,
) (connectorHTTPInjectionPlan, error) {
	var authentication *protocol.PluginConnectorAuth
	for i := range declaration.Auth {
		if declaration.Auth[i].Kind == string(record.Method) {
			authentication = &declaration.Auth[i]
			break
		}
	}
	if authentication == nil {
		return connectorHTTPInjectionPlan{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "connector authentication method is unavailable"}
	}

	var allHTTPInject []protocol.PluginConnectorInjection
	var exactInject []protocol.PluginConnectorInjection
	for _, injection := range declaration.Inject {
		if injection.Origin == nil || injection.Server != nil || injection.Env != nil {
			continue
		}
		allHTTPInject = append(allHTTPInject, injection)
		if norm, err := store.NormalizeConnectorHostOrigin(*injection.Origin); err == nil && norm == targetOrigin {
			exactInject = append(exactInject, injection)
		}
	}

	selected := exactInject
	if len(selected) == 0 && store.ConnectorHasCustomHost(pkg, record, declaration) && len(allHTTPInject) > 0 {
		// When the user explicitly configured a custom host on a built-in token
		// connector, apply its HTTP injection template(s) to that host.
		seenHeaders := map[string]bool{}
		for _, injection := range allHTTPInject {
			if injection.Header == nil {
				continue
			}
			key := http.CanonicalHeaderKey(*injection.Header)
			if seenHeaders[key] {
				continue
			}
			seenHeaders[key] = true
			selected = append(selected, injection)
		}
	}
	if len(selected) == 0 && len(allHTTPInject) == 0 && len(declaration.Inject) == 0 && store.IsNativeConnectorReference(pkg) {
		// Backward compatibility for built-in GitHub/Sentry declarations that
		// omitted HTTP inject entries.
		kind := store.ConnectorKindFor(record, declaration)
		if kind == protocol.ConnectorKindGitHub || kind == protocol.ConnectorKindSentry {
			header := "Authorization"
			origin := targetOrigin
			selected = []protocol.PluginConnectorInjection{{Origin: &origin, Header: &header, Prefix: "Bearer "}}
		}
	}
	if len(selected) == 0 && len(allHTTPInject) == 0 &&
		record.Plugin == store.NativeGitHubConnectorName && declaration.ID == store.NativeGitHubConnectorName &&
		targetOrigin == "https://api.github.com" &&
		(record.Method == protocol.PluginConnectorKindSecret || record.Method == protocol.PluginConnectorKindLocalCli) {
		// An installed GitHub MCP plugin overrides the built-in github connector
		// with MCP-only injection on api.githubcopilot.com; its GitHub token also
		// authorizes GitHub REST API calls to api.github.com.
		header := "Authorization"
		origin := targetOrigin
		selected = []protocol.PluginConnectorInjection{{Origin: &origin, Header: &header, Prefix: "Bearer "}}
	}
	if len(selected) == 0 {
		return connectorHTTPInjectionPlan{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector does not authorize HTTP requests for this host"}
	}

	entries := make([]plannedConnectorInjection, 0, len(selected))
	for _, injection := range selected {
		if injection.Header == nil || injection.Server != nil || injection.Env != nil || !httpguts.ValidHeaderFieldName(*injection.Header) {
			return connectorHTTPInjectionPlan{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "connector HTTP credential header is invalid"}
		}
		headerName := http.CanonicalHeaderKey(*injection.Header)
		if _, exists := callerHeaders[headerName]; exists {
			return connectorHTTPInjectionPlan{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector credential header cannot be overridden"}
		}
		entries = append(entries, plannedConnectorInjection{headerName: headerName, injection: injection})
	}
	plan := connectorHTTPInjectionPlan{auth: *authentication, entries: entries}
	if store.IsNativeConnectorReference(pkg) && (pkg.Name == "bitbucket" || pkg.Name == "jira") {
		plan.basicUser = record.Fields["username"]
	}
	return plan, nil
}

func applyConnectorHTTPInjections(
	callerHeaders http.Header,
	record store.ConnectorRecord,
	declaration protocol.PluginConnectorDeclaration,
	plan connectorHTTPInjectionPlan,
	grant *protocol.Secret,
) (http.Header, []string, error) {
	headers := callerHeaders.Clone()
	if headers == nil {
		headers = make(http.Header)
	}
	var injectedValues []string
	protected := collectConnectorSecrets(record, grant, nil)

	injectedCount := 0
	for _, entry := range plan.entries {
		token, err := resolveConnectorInjectionToken(record, declaration, plan.auth, entry.injection, grant)
		if err != nil {
			return nil, protected, err
		}
		if token == nil || token.Expose() == "" {
			continue
		}
		headerValue := entry.injection.Prefix + token.Expose()
		if plan.basicUser != "" {
			encoded := base64.StdEncoding.EncodeToString([]byte(plan.basicUser + ":" + token.Expose()))
			injectedValues = append(injectedValues, encoded)
			headerValue = "Basic " + encoded
		}
		if !httpguts.ValidHeaderFieldValue(headerValue) {
			return nil, protected, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "connector credential is not a valid header value"}
		}
		headers.Set(entry.headerName, headerValue)
		injectedValues = append(injectedValues, token.Expose(), headerValue)
		injectedCount++
	}
	if injectedCount == 0 {
		return nil, protected, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "connector credential is not configured"}
	}
	return headers, collectConnectorSecrets(record, grant, injectedValues), nil
}

func resolveConnectorInjectionToken(
	record store.ConnectorRecord,
	declaration protocol.PluginConnectorDeclaration,
	authentication protocol.PluginConnectorAuth,
	injection protocol.PluginConnectorInjection,
	grant *protocol.Secret,
) (*protocol.Secret, error) {
	field := injection.Field
	if field == nil && authentication.Kind == string(protocol.PluginConnectorKindSecret) {
		encoded, err := json.Marshal(authentication.Data)
		if err != nil {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "connector credential is not configured"}
		}
		var selection protocol.PluginConnectorAuthSecretPayload
		if json.Unmarshal(encoded, &selection) != nil || len(selection.Fields) == 0 {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "connector credential is not configured"}
		}
		field = &selection.Fields[0]
	}
	if field != nil {
		var definition *protocol.PluginConnectorField
		for i := range declaration.Fields {
			if declaration.Fields[i].Name == *field && declaration.Fields[i].Secret {
				definition = &declaration.Fields[i]
				break
			}
		}
		if definition == nil {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "connector credential is not configured"}
		}
		if secret, ok := record.Secrets[*field]; ok && secret.Expose() != "" {
			return &secret, nil
		}
		if !definition.Optional {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "connector credential is not configured"}
		}
		return nil, nil
	}
	if grant == nil || grant.Expose() == "" {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "connector credential is not configured"}
	}
	return grant, nil
}

func collectConnectorSecrets(record store.ConnectorRecord, grant *protocol.Secret, extra []string) []string {
	var secrets []string
	add := func(value string) {
		if value != "" {
			secrets = append(secrets, value)
		}
	}
	for _, secret := range record.Secrets {
		add(secret.Expose())
	}
	if grant != nil {
		add(grant.Expose())
	}
	if record.Grant != nil {
		add(record.Grant.Access)
		if record.Grant.Refresh != nil {
			add(*record.Grant.Refresh)
		}
	}
	for _, value := range extra {
		add(value)
	}
	slices.Sort(secrets)
	return slices.Compact(secrets)
}

func sanitizeConnectorResponseHeaders(raw http.Header) (http.Header, error) {
	cleaned := make(http.Header, len(raw))
	totalBytes := 0
	for name, values := range raw {
		if isSensitiveConnectorResponseHeader(name) {
			continue
		}
		canonical := http.CanonicalHeaderKey(name)
		var kept []string
		for _, value := range values {
			if !validConnectorResponseHeaderValue(value) {
				continue
			}
			totalBytes += len(canonical) + len(value)
			if totalBytes > connectorHTTPMaxHeaderBytes {
				return nil, &protocol.Fault{Code: protocol.ErrorCodeLimitExceeded, Message: "connector HTTP response headers exceed size limit"}
			}
			kept = append(kept, value)
		}
		if len(kept) > 0 {
			cleaned[canonical] = kept
		}
	}
	return cleaned, nil
}

func isSensitiveConnectorResponseHeader(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "authorization", "proxy-authorization",
		"cookie", "cookie2", "set-cookie", "set-cookie2",
		"www-authenticate", "proxy-authenticate",
		"authentication-info", "proxy-authentication-info",
		"x-api-key", "api-key", "x-auth-token", "x-access-token",
		"x-csrf-token", "x-xsrf-token", "x-session-token":
		return true
	}
	for _, marker := range []string{
		"authorization", "cookie", "secret", "credential", "password",
		"private-key", "api-key", "apikey", "auth-token", "access-token",
		"refresh-token", "session-token", "bearer",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func validConnectorResponseHeaderValue(value string) bool {
	for _, ch := range value {
		if ch < 0x20 && ch != '\t' || ch == 0x7f {
			return false
		}
	}
	return true
}

func responseExposesSecret(body []byte, headers http.Header, secrets []string) bool {
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		variants := []string{secret}
		if escaped := url.QueryEscape(secret); escaped != "" && escaped != secret {
			variants = append(variants, escaped)
		}
		for _, variant := range variants {
			if len(body) > 0 && bytes.Contains(body, []byte(variant)) {
				return true
			}
			for _, values := range headers {
				for _, value := range values {
					if strings.Contains(value, variant) {
						return true
					}
				}
			}
		}
	}
	return false
}

func sanitizeConnectorError(err error, secrets []string) error {
	if err == nil {
		return nil
	}
	containsSecret := func(msg string) bool {
		for _, secret := range secrets {
			if secret == "" {
				continue
			}
			if strings.Contains(msg, secret) {
				return true
			}
			if escaped := url.QueryEscape(secret); escaped != "" && escaped != secret && strings.Contains(msg, escaped) {
				return true
			}
		}
		return false
	}
	var fault *protocol.Fault
	if errors.As(err, &fault) {
		if containsSecret(fault.Message) {
			return &protocol.Fault{Code: fault.Code, Message: "connector HTTP operation failed"}
		}
		return fault
	}
	if errors.Is(err, context.Canceled) {
		return &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "connector HTTP request was cancelled"}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "connector HTTP request timed out"}
	}
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "connector HTTP operation failed"}
}

// The app secret is only sent to Feishu's fixed token endpoint. The caller
// and any subsequently injected requests receive no app credentials.
func feishuTenantToken(ctx context.Context, transport http.RoundTripper, app string, secret protocol.Secret) (protocol.Secret, error) {
	failure := &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "Feishu app authentication failed"}
	if app == "" || secret.Expose() == "" {
		return protocol.Secret{}, failure
	}
	body, _ := json.Marshal(map[string]string{"app_id": app, "app_secret": secret.Expose()})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal", bytes.NewReader(body))
	if err != nil {
		return protocol.Secret{}, failure
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return protocol.Secret{}, failure
	}
	defer resp.Body.Close()
	var result struct {
		Code  *int   `json:"code"`
		Token string `json:"tenant_access_token"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&result) != nil || result.Code == nil || *result.Code != 0 || result.Token == "" {
		return protocol.Secret{}, failure
	}
	return protocol.NewSecret(result.Token), nil
}
