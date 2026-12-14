//go:build !sailry_no_memory

package projectsdesktop

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/shell"
	memorydesktop "github.com/sailry/sailry-harness/modules/memory/desktop"
)

func TestProjectMemoryRegistration(t *testing.T) {
	shell.Assemble(Register)
	if !memorydesktop.IsKindRegistered("project") {
		t.Fatal("Register did not register \"project\" memory kind")
	}
	if !memorydesktop.IsScopeRegistered("project") {
		t.Fatal("Register did not register \"project\" memory scope")
	}
}
