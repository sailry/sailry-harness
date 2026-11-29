package node

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

// Connector HTTP contract aliases for native Node modules.
//
// Modules discover user-configured accounts via Host.ListConnectorAccounts
// (which returns secret-free ConnectorAccountSummary entries) and make
// authenticated outbound HTTPS calls via Host.ConnectorHTTP without ever
// receiving credentials or tokens.
type (
	ConnectorAccountSummary = moduleapi.ConnectorAccountSummary
	HTTPRequest             = moduleapi.HTTPRequest
	HTTPResponse            = moduleapi.HTTPResponse
)

const (
	ConnectorHTTPDefaultTimeout   = moduleapi.ConnectorHTTPDefaultTimeout
	ConnectorHTTPMaxTimeout       = moduleapi.ConnectorHTTPMaxTimeout
	ConnectorHTTPMaxRequestBytes  = moduleapi.ConnectorHTTPMaxRequestBytes
	ConnectorHTTPMaxResponseBytes = moduleapi.ConnectorHTTPMaxResponseBytes
)
