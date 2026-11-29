package moduleapi

import (
	"context"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// PackageSourceProvider is the product's external work source service.
// The Node authenticates the package and derives its project from the captured
// callback. The provider checks the user's source binding for every exchange.
type PackageSourceProvider interface {
	CallPackageSource(ctx context.Context, host Host, packageID string, project protocol.ProjectID, operation string, input json.RawMessage) (json.RawMessage, error)
}
