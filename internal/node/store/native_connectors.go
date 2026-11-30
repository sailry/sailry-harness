package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/sailry/sailry-harness/internal/protocol"
	"golang.org/x/net/idna"
)

const (
	// NativeGitHubConnectorName is the built-in Harness connector package name
	// for GitHub and GitHub Enterprise Server accounts.
	NativeGitHubConnectorName   = "github"
	nativeGitHubConnectorDigest = "0000000000000000000000000000000000000000000000000000000000000004"

	// NativeSentryConnectorName is the built-in Harness connector package name
	// for Sentry SaaS and self-hosted Sentry accounts.
	NativeSentryConnectorName   = "sentry"
	nativeSentryConnectorDigest = "0000000000000000000000000000000000000000000000000000000000000005"

	defaultGitHubAPIOrigin = "https://api.github.com"
	defaultSentryOrigin    = "https://sentry.io"
)

// NativeGitHubConnectorReference returns the synthetic package reference for
// the built-in GitHub connector.
func NativeGitHubConnectorReference() protocol.PluginReference {
	return protocol.PluginReference{
		Name:   NativeGitHubConnectorName,
		Digest: nativeGitHubConnectorDigest,
	}
}

// NativeSentryConnectorReference returns the synthetic package reference for
// the built-in Sentry connector.
func NativeSentryConnectorReference() protocol.PluginReference {
	return protocol.PluginReference{
		Name:   NativeSentryConnectorName,
		Digest: nativeSentryConnectorDigest,
	}
}

// IsNativeConnectorReference reports whether ref identifies a built-in Harness
// connector declaration.
func IsNativeConnectorReference(ref protocol.PluginReference) bool {
	if ref == NativeGitHubConnectorReference() || ref == NativeSentryConnectorReference() {
		return true
	}
	info, ok := trackerInfos()[ref.Name]
	return ok && info.Summary.Digest == ref.Digest
}

// NativeGitHubConnectorInfo returns the built-in GitHub connector declaration,
// supporting personal access tokens (with an optional enterprise API host) and
// local gh CLI binding.
var NativeGitHubConnectorInfo = sync.OnceValue(func() protocol.PluginInfo {
	version := "1.0.0"
	origin := defaultGitHubAPIOrigin
	header := "Authorization"
	info := protocol.DefaultPluginInfo()
	info.Summary = protocol.DefaultPluginSummary()
	info.Summary.Name = NativeGitHubConnectorName
	info.Summary.Version = &version
	info.Summary.Digest = nativeGitHubConnectorDigest
	info.Summary.Enabled = true
	info.Summary.Compatibility = protocol.PluginCompatibility{Kind: "compatible"}

	cli := protocol.DefaultPluginConnectorAuthLocalCliPayload()
	cli.Command = "gh"
	cli.Status = protocol.PluginConnectorCliStatus{
		Argv:    []string{"auth", "status", "--active", "--hostname", "github.com", "--json", "hosts"},
		Account: "/hosts/github.com/0/login",
		Condition: &protocol.PluginModelAuthCondition{
			Pointer: "/hosts/github.com/0/active",
			Values:  []json.RawMessage{json.RawMessage("true")},
		},
	}
	cli.Token = protocol.PluginConnectorCliToken{
		Argv:  []string{"auth", "token", "--hostname", "github.com", "--user", "{account}"},
		Parse: protocol.PluginConnectorParse{Kind: "line"},
	}
	cli.TimeoutMs = 15000
	cli.MaxOutput = 65536

	decl := protocol.DefaultPluginConnectorDeclaration()
	decl.ID = NativeGitHubConnectorName
	decl.Display = protocol.PluginDesktopNavigation{Label: "GitHub", Icon: nativeConnectorIcon("github")}
	decl.Accounts = protocol.PluginConnectorAccountsSingle
	decl.Origins = []string{origin}
	decl.Auth = []protocol.PluginConnectorAuth{
		{Kind: string(protocol.PluginConnectorKindSecret), Data: protocol.PluginConnectorAuthSecretPayload{Fields: []string{"token"}}},
		{Kind: string(protocol.PluginConnectorKindLocalCli), Data: cli},
	}
	decl.Fields = []protocol.PluginConnectorField{
		{Name: "token", Title: "Token", Secret: true},
		{Name: "host", Title: "Enterprise API host", Secret: false, Optional: true},
	}
	decl.Inject = []protocol.PluginConnectorInjection{
		{Origin: &origin, Header: &header, Prefix: "Bearer "},
	}

	ext := protocol.DefaultPluginExtension()
	ext.ApiVersion = "v1"
	ext.Connectors = []protocol.PluginConnectorDeclaration{decl}
	info.Extension = &ext
	return info
})

// NativeSentryConnectorInfo returns the built-in Sentry connector declaration,
// supporting auth tokens with an optional regional or self-hosted instance host.
var NativeSentryConnectorInfo = sync.OnceValue(func() protocol.PluginInfo {
	version := "1.0.0"
	origin := defaultSentryOrigin
	header := "Authorization"
	info := protocol.DefaultPluginInfo()
	info.Summary = protocol.DefaultPluginSummary()
	info.Summary.Name = NativeSentryConnectorName
	info.Summary.Version = &version
	info.Summary.Digest = nativeSentryConnectorDigest
	info.Summary.Enabled = true
	info.Summary.Compatibility = protocol.PluginCompatibility{Kind: "compatible"}

	decl := protocol.DefaultPluginConnectorDeclaration()
	decl.ID = NativeSentryConnectorName
	decl.Display = protocol.PluginDesktopNavigation{Label: "Sentry", Icon: nativeConnectorIcon("sentry")}
	decl.Accounts = protocol.PluginConnectorAccountsSingle
	decl.Origins = []string{origin}
	decl.Auth = []protocol.PluginConnectorAuth{
		{Kind: string(protocol.PluginConnectorKindSecret), Data: protocol.PluginConnectorAuthSecretPayload{Fields: []string{"token"}}},
	}
	decl.Fields = []protocol.PluginConnectorField{
		{Name: "token", Title: "Auth token", Secret: true},
		{Name: "host", Title: "Sentry host", Secret: false, Optional: true},
	}
	decl.Inject = []protocol.PluginConnectorInjection{
		{Origin: &origin, Header: &header, Prefix: "Bearer "},
	}

	ext := protocol.DefaultPluginExtension()
	ext.ApiVersion = "v1"
	ext.Connectors = []protocol.PluginConnectorDeclaration{decl}
	info.Extension = &ext
	return info
})

// NativeConnectorInfos returns all built-in Harness connector definitions in
// deterministic order.
func NativeConnectorInfos() []protocol.PluginInfo {
	infos := []protocol.PluginInfo{NativeGitHubConnectorInfo(), NativeSentryConnectorInfo()}
	for _, spec := range trackerConnectors {
		infos = append(infos, trackerInfos()[spec.id])
	}
	return infos
}

// NativeConnectorInfo returns the built-in connector definition for name, if
// one is defined.
func NativeConnectorInfo(name string) (protocol.PluginInfo, bool) {
	switch name {
	case NativeGitHubConnectorName:
		return NativeGitHubConnectorInfo(), true
	case NativeSentryConnectorName:
		return NativeSentryConnectorInfo(), true
	default:
		info, ok := trackerInfos()[name]
		return info, ok
	}
}

// ReadConnectorPlugin resolves a connector's owning plugin info, preferring any
// installed package and falling back to built-in Harness connectors.
func ReadConnectorPlugin(ctx context.Context, db *sql.Conn, name string) (*protocol.PluginInfo, error) {
	info, err := ReadPlugin(ctx, db, name)
	if err != nil {
		return nil, err
	}
	if info != nil {
		return info, nil
	}
	if builtin, ok := NativeConnectorInfo(name); ok {
		return &builtin, nil
	}
	return nil, nil
}

func isBuiltInConnectorHostField(pluginName, connectorID string) bool {
	if pluginName != connectorID {
		return false
	}
	switch connectorID {
	case "github", "sentry", "gitlab", "gitea", "jira":
		return true
	}
	return false
}

// ConnectorKindFor classifies a connector record into a canonical ConnectorKind.
func ConnectorKindFor(record ConnectorRecord, declaration protocol.PluginConnectorDeclaration) protocol.ConnectorKind {
	switch {
	case strings.EqualFold(record.Connector, string(protocol.ConnectorKindGitHub)) || strings.EqualFold(record.Plugin, string(protocol.ConnectorKindGitHub)):
		return protocol.ConnectorKindGitHub
	case strings.EqualFold(record.Connector, string(protocol.ConnectorKindSentry)) || strings.EqualFold(record.Plugin, string(protocol.ConnectorKindSentry)):
		return protocol.ConnectorKindSentry
	case record.Connector != "":
		return protocol.ConnectorKind(record.Connector)
	case declaration.ID != "":
		return protocol.ConnectorKind(declaration.ID)
	default:
		return protocol.ConnectorKind(record.Plugin)
	}
}

// NormalizeConnectorHostOrigin parses a host or HTTPS URL (such as
// "github.corp.example", "github.corp.example:8443", or
// "https://github.corp.example/api/v3") into a canonical "https://host[:port]"
// origin. Non-HTTPS schemes, userinfo, queries, fragments, wildcards, and
// invalid hostnames are rejected.
func NormalizeConnectorHostOrigin(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" || len(value) > 2048 {
		return "", invalid("connector host must be a valid HTTPS hostname or URL")
	}
	if strings.ContainsFunc(value, func(ch rune) bool { return unicode.IsControl(ch) || unicode.IsSpace(ch) }) ||
		strings.ContainsAny(value, "*?#@\\") {
		return "", invalid("connector host must be a valid HTTPS hostname or URL")
	}
	var parsed *url.URL
	var err error
	if strings.Contains(value, "://") {
		parsed, err = url.Parse(value)
		if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Opaque != "" || parsed.User != nil ||
			parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || strings.Contains(parsed.Path, "..") {
			return "", invalid("connector host must use HTTPS without credentials, query, or fragment")
		}
	} else {
		if strings.Contains(value, "/") {
			return "", invalid("connector host with a path must specify an https:// URL")
		}
		parsed, err = url.Parse("https://" + value)
		if err != nil || parsed.Opaque != "" || parsed.User != nil || parsed.Path != "" ||
			parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
			return "", invalid("connector host must be a valid HTTPS hostname or URL")
		}
	}
	return CanonicalHTTPSOrigin(parsed)
}

// CanonicalHTTPSOrigin canonicalizes an already-parsed HTTPS URL to its
// "https://host[:port]" origin (lowercased IDNA ASCII, stripping default :443).
func CanonicalHTTPSOrigin(u *url.URL) (string, error) {
	if u == nil || !strings.EqualFold(u.Scheme, "https") || u.Opaque != "" || u.User != nil || u.Fragment != "" {
		return "", invalid("connector URL must use HTTPS without credentials or fragment")
	}
	host := u.Hostname()
	if host == "" || strings.ContainsAny(host, "*\\/@ ") || strings.ContainsFunc(host, func(ch rune) bool { return unicode.IsControl(ch) || unicode.IsSpace(ch) }) {
		return "", invalid("connector URL has an invalid host")
	}
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	} else {
		if strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
			return "", invalid("connector URL has an invalid hostname")
		}
		ascii, err := idna.Lookup.ToASCII(host)
		if err != nil || ascii == "" {
			return "", invalid("connector URL has an invalid hostname")
		}
		ascii = strings.ToLower(ascii)
		for label := range strings.SplitSeq(ascii, ".") {
			if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
				return "", invalid("connector URL has an invalid hostname")
			}
			for _, ch := range label {
				if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
					return "", invalid("connector URL has an invalid hostname")
				}
			}
		}
		host = ascii
	}
	port := u.Port()
	if port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return "", invalid("connector URL has an invalid port")
		}
		if number == 443 {
			port = ""
		} else {
			port = strconv.Itoa(number)
		}
	}
	if port != "" {
		return "https://" + net.JoinHostPort(host, port), nil
	}
	if strings.Contains(host, ":") {
		return "https://[" + host + "]", nil
	}
	return "https://" + host, nil
}

// ConnectorAllowedOrigins returns the sorted, deduplicated canonical HTTPS
// origins permitted for outbound HTTP calls on this connector account.
//
// Precedence:
//  1. For configurable built-in Harness declarations (identified by
//     IsNativeConnectorReference(pkg)) with an explicit non-empty "host"
//     field: only token-authenticated ("secret") connections may use a custom
//     host (local_cli is bound to github.com and fails closed if a custom host
//     is set). When set, public cloud defaults are NOT added so private
//     instance tokens can never be sent to public endpoints, and a malformed
//     host fails closed.
//  2. Valid canonical HTTPS origins declared on declaration.Origins (third-party
//     plugin connectors remain strictly bound to their declared origins).
//  3. Default cloud origin for legacy GitHub/Sentry declarations that omitted
//     origins.
//  4. Otherwise fail closed with ErrorCodePermissionDenied.
func ConnectorAllowedOrigins(pkg protocol.PluginReference, record ConnectorRecord, declaration protocol.PluginConnectorDeclaration) ([]string, error) {
	if IsNativeConnectorReference(pkg) && isBuiltInConnectorHostField(record.Plugin, declaration.ID) {
		if raw := strings.TrimSpace(record.Fields["host"]); raw != "" {
			if record.Method != protocol.PluginConnectorKindSecret {
				return nil, fault(protocol.ErrorCodePermissionDenied, "custom host is only supported for token-authenticated built-in connectors")
			}
			origin, err := NormalizeConnectorHostOrigin(raw)
			if err != nil {
				return nil, fault(protocol.ErrorCodeNotConfigured, "connector host configuration is invalid")
			}
			return []string{origin}, nil
		}
	}

	declared := make([]string, 0, len(declaration.Origins))
	for _, raw := range declaration.Origins {
		origin, err := NormalizeConnectorHostOrigin(raw)
		if err != nil {
			continue
		}
		declared = append(declared, origin)
	}
	if len(declared) > 0 {
		if record.Plugin == NativeGitHubConnectorName && declaration.ID == NativeGitHubConnectorName &&
			slices.Contains(declared, "https://api.githubcopilot.com") && !slices.Contains(declared, defaultGitHubAPIOrigin) {
			declared = append(declared, defaultGitHubAPIOrigin)
		}
		slices.Sort(declared)
		return slices.Compact(declared), nil
	}

	if IsNativeConnectorReference(pkg) {
		switch ConnectorKindFor(record, declaration) {
		case protocol.ConnectorKindGitHub:
			return []string{defaultGitHubAPIOrigin}, nil
		case protocol.ConnectorKindSentry:
			return []string{defaultSentryOrigin}, nil
		}
	}
	return nil, fault(protocol.ErrorCodePermissionDenied, "connector account has no allowed HTTPS hosts")
}

// ConnectorHasCustomHost reports whether a built-in token connector explicitly
// overrides its target host via its "host" field.
func ConnectorHasCustomHost(pkg protocol.PluginReference, record ConnectorRecord, declaration protocol.PluginConnectorDeclaration) bool {
	return IsNativeConnectorReference(pkg) &&
		isBuiltInConnectorHostField(record.Plugin, declaration.ID) &&
		record.Method == protocol.PluginConnectorKindSecret &&
		strings.TrimSpace(record.Fields["host"]) != ""
}

// ConnectorAllowedHosts returns the normalized host[:port] list derived from
// ConnectorAllowedOrigins (or an empty slice when none are valid).
func ConnectorAllowedHosts(pkg protocol.PluginReference, record ConnectorRecord, declaration protocol.PluginConnectorDeclaration) []string {
	origins, err := ConnectorAllowedOrigins(pkg, record, declaration)
	if err != nil || len(origins) == 0 {
		return []string{}
	}
	hosts := make([]string, 0, len(origins))
	for _, origin := range origins {
		if host, ok := strings.CutPrefix(origin, "https://"); ok && host != "" {
			hosts = append(hosts, host)
		}
	}
	slices.Sort(hosts)
	return slices.Compact(hosts)
}

// ListConnectorAccounts returns secret-free summaries of all connector accounts
// visible to the authenticated user in ctx.
func ListConnectorAccounts(ctx context.Context, db *sql.Conn) ([]protocol.ConnectorAccountSummary, error) {
	records, err := connectorRecords(ctx, db)
	if err != nil {
		return nil, err
	}
	summaries := make([]protocol.ConnectorAccountSummary, 0, len(records))
	for _, record := range records {
		projection, err := ConnectionProjection(ctx, db, record)
		if err != nil {
			return nil, err
		}
		var declaration protocol.PluginConnectorDeclaration
		label := record.Connector
		info, err := ReadConnectorPlugin(ctx, db, record.Plugin)
		if err != nil {
			return nil, err
		}
		if info != nil {
			for _, candidate := range ConnectorDeclarations(*info) {
				if candidate.ID == record.Connector {
					declaration = candidate
					if candidate.Display.Label != "" {
						label = candidate.Display.Label
					}
					break
				}
			}
		}
		if label == "" {
			label = record.Plugin
		}
		summary := protocol.ConnectorAccountSummary{
			ID:           record.ID,
			Kind:         ConnectorKindFor(record, declaration),
			Package:      record.Plugin,
			Connector:    record.Connector,
			Label:        label,
			Method:       record.Method,
			Enabled:      record.Enabled,
			State:        projection.State,
			AllowedHosts: ConnectorAllowedHosts(projection.Package, record, declaration),
			BaseURL:      NativeConnectorBaseURL(projection.Package, record),
			Revision:     record.Revision,
		}
		if projection.Identity != nil {
			summary.AccountName = projection.Identity.Name
			summary.AccountID = projection.Identity.ID
		}
		summaries = append(summaries, summary)
	}
	return summaries, nil
}

// ResolveConnectorAccount loads and validates a user-scoped connector account
// for outbound credentialed HTTP execution.
func ResolveConnectorAccount(ctx context.Context, db *sql.Conn, id protocol.ConnectorAccountID) (ConnectorRecord, protocol.PluginConnectorDeclaration, protocol.PluginConnectorConnection, error) {
	record, err := ReadConnectorRecord(ctx, db, id)
	if err != nil {
		return ConnectorRecord{}, protocol.PluginConnectorDeclaration{}, protocol.PluginConnectorConnection{}, err
	}
	info, err := ReadConnectorPlugin(ctx, db, record.Plugin)
	if err != nil {
		return ConnectorRecord{}, protocol.PluginConnectorDeclaration{}, protocol.PluginConnectorConnection{}, err
	}
	if info == nil || !info.Summary.Enabled || info.Summary.Compatibility.Kind != "compatible" {
		return ConnectorRecord{}, protocol.PluginConnectorDeclaration{}, protocol.PluginConnectorConnection{}, fault(protocol.ErrorCodeNotConfigured, "connector package is unavailable")
	}
	var declaration protocol.PluginConnectorDeclaration
	found := false
	for _, candidate := range ConnectorDeclarations(*info) {
		if candidate.ID == record.Connector {
			declaration, found = candidate, true
			break
		}
	}
	if !found {
		return ConnectorRecord{}, protocol.PluginConnectorDeclaration{}, protocol.PluginConnectorConnection{}, fault(protocol.ErrorCodeNotConfigured, "connector declaration is unavailable")
	}
	projection, err := ConnectionProjection(ctx, db, record)
	if err != nil {
		return ConnectorRecord{}, protocol.PluginConnectorDeclaration{}, protocol.PluginConnectorConnection{}, err
	}
	if !record.Enabled {
		return ConnectorRecord{}, protocol.PluginConnectorDeclaration{}, protocol.PluginConnectorConnection{}, fault(protocol.ErrorCodeNotConfigured, "connector account is disabled")
	}
	if projection.State == protocol.PluginConnectorStateNeedsConfirmation {
		return ConnectorRecord{}, protocol.PluginConnectorDeclaration{}, protocol.PluginConnectorConnection{}, fault(protocol.ErrorCodePermissionDenied, "connector permissions changed; confirm the connection")
	}
	if projection.State == protocol.PluginConnectorStateExpired && record.Method == protocol.PluginConnectorKindSecret {
		return ConnectorRecord{}, protocol.PluginConnectorDeclaration{}, protocol.PluginConnectorConnection{}, fault(protocol.ErrorCodeExpired, "connector account authorization has expired")
	}
	if projection.State != protocol.PluginConnectorStateConnected && projection.State != protocol.PluginConnectorStateExpired {
		return ConnectorRecord{}, protocol.PluginConnectorDeclaration{}, protocol.PluginConnectorConnection{}, fault(protocol.ErrorCodeNotConfigured, "connector account is not connected")
	}
	return record, declaration, projection, nil
}

// nativeConnectorIcon is a built-in connector's brand mark from the AI Logo
// collection, which the Desktop draws on a neutral tile.
func nativeConnectorIcon(slug string) *protocol.PluginDesktopIcon {
	return &protocol.PluginDesktopIcon{Kind: "Name", Data: "ailogo:" + slug}
}
