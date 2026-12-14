// Package projects exposes the opt-in Harness Node Projects module for
// downstream products.
package projects

import (
	projectsnode "github.com/sailry/sailry-harness/modules/projects/node"
	node "github.com/sailry/sailry-harness/sdk/native/node/api"
)

// Module returns the compile-time native Node module for Projects and
// registers the "project" memory kind and scope.
func Module() node.Module {
	return projectsnode.Module()
}
