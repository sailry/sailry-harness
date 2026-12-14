package moduleapi

import (
	"context"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// AIAdapter is a trusted native module selected with adapter "module:<id>".
// It formats one request and decodes the bounded response. Only the Node
// resolves credentials and posts to the configured provider. No request
// headers, endpoint, account data or response headers are passed to modules.
// Implementations must not retain user data or perform independent I/O.
type AIAdapter interface {
	// AIManifest is static and credential-free. The Node owns the public ID.
	AIManifest() protocol.AIDriver
	PrepareAI(context.Context, protocol.AIBinding, protocol.AIRequest) (AIHTTPInput, error)
	DecodeAI(context.Context, protocol.AIBinding, protocol.AIRequest, AIHTTPOutput) (protocol.AIResult, error)
}

type AIHTTPInput struct {
	// Path is relative to the channel API root and starts with a single slash.
	Path        string
	ContentType string
	Body        []byte
}
type AIHTTPOutput struct {
	ContentType string
	Body        []byte
}
