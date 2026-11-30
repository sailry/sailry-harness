package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	ConnectorAccountID      = protocol.ConnectorAccountID
	ConnectorKind           = protocol.ConnectorKind
	ConnectorAccountSummary = protocol.ConnectorAccountSummary
	PluginConnectorID       = protocol.PluginConnectorID
	PluginConnectorKind     = protocol.PluginConnectorKind
	PluginConnectorState    = protocol.PluginConnectorState
)

const (
	ConnectorKindGitHub    = protocol.ConnectorKindGitHub
	ConnectorKindGitLab    = protocol.ConnectorKindGitLab
	ConnectorKindGitee     = protocol.ConnectorKindGitee
	ConnectorKindGitea     = protocol.ConnectorKindGitea
	ConnectorKindBitbucket = protocol.ConnectorKindBitbucket
	ConnectorKindLinear    = protocol.ConnectorKindLinear
	ConnectorKindJira      = protocol.ConnectorKindJira
	ConnectorKindSentry    = protocol.ConnectorKindSentry

	PluginConnectorKindOauth2      = protocol.PluginConnectorKindOauth2
	PluginConnectorKindApplication = protocol.PluginConnectorKindApplication
	PluginConnectorKindSecret      = protocol.PluginConnectorKindSecret
	PluginConnectorKindMcpOauth    = protocol.PluginConnectorKindMcpOauth
	PluginConnectorKindLocalCli    = protocol.PluginConnectorKindLocalCli

	PluginConnectorStateConnected         = protocol.PluginConnectorStateConnected
	PluginConnectorStateNotConnected      = protocol.PluginConnectorStateNotConnected
	PluginConnectorStateConnecting        = protocol.PluginConnectorStateConnecting
	PluginConnectorStateExpired           = protocol.PluginConnectorStateExpired
	PluginConnectorStateNeedsConfirmation = protocol.PluginConnectorStateNeedsConfirmation
	PluginConnectorStateFailed            = protocol.PluginConnectorStateFailed
)

func DefaultConnectorAccountSummary() ConnectorAccountSummary {
	return protocol.DefaultConnectorAccountSummary()
}

func NewConnectorAccountID() ConnectorAccountID { return protocol.NewConnectorAccountID() }

func ParseConnectorAccountID(value string) (ConnectorAccountID, error) {
	return protocol.ParseConnectorAccountID(value)
}
