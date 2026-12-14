//go:build !sailry_no_memory

package projectsnode

import "github.com/sailry/sailry-harness/internal/memoryschema"

func registerProjectMemory() {
	memoryschema.Node.RegisterKind("project")
	memoryschema.Node.RegisterScope("project")
}
