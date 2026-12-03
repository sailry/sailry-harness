package moduleapi

import (
	"context"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// ProcessCredentialLookup resolves explicitly provisioned basic authentication
// for a native module's child process. An empty result means no matching account.
type ProcessCredentialLookup func(context.Context, string, []protocol.ConnectorKind) (*ProcessCredential, error)

type ProcessCredential struct {
	Username string
	Password protocol.Secret
}
