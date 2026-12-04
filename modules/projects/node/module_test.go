package projectsnode

import (
	"testing"

	memorynode "github.com/sailry/sailry-harness/modules/memory/node"
)

func TestModuleRegistersProjectMemoryKindAndScope(t *testing.T) {
	mod := Module()
	if mod.ID() != "projects" {
		t.Fatalf("ID() = %q, want %q", mod.ID(), "projects")
	}
	if !memorynode.IsKindRegistered("project") {
		t.Fatal("Module() did not register \"project\" memory kind")
	}
	if !memorynode.IsScopeRegistered("project") {
		t.Fatal("Module() did not register \"project\" memory scope")
	}
}
