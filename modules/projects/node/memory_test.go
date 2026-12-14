//go:build !sailry_no_memory

package projectsnode

import (
	"testing"

	memorynode "github.com/sailry/sailry-harness/modules/memory/node"
)

func TestProjectMemoryRegistration(t *testing.T) {
	Module()
	if !memorynode.IsKindRegistered("project") {
		t.Fatal("Module() did not register \"project\" memory kind")
	}
	if !memorynode.IsScopeRegistered("project") {
		t.Fatal("Module() did not register \"project\" memory scope")
	}
}
