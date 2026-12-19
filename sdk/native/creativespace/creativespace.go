// Package creativespace exposes the opt-in project canvas service and tools.
package creativespace

import (
	creativenode "github.com/sailry/sailry-harness/modules/creative-space/node"
	node "github.com/sailry/sailry-harness/sdk/native/node/api"
)

func Module() node.Module { return creativenode.Module() }
