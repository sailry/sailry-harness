//go:build !sailry_no_memory

package projectsdesktop

import "github.com/sailry/sailry-harness/internal/memoryschema"

func registerProjectMemory() {
	memoryschema.Desktop.RegisterKind("project")
	memoryschema.Desktop.RegisterScope("project")
}
