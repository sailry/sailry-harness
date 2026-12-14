package projectsnode

import "testing"

func TestModuleID(t *testing.T) {
	mod := Module()
	if mod.ID() != "projects" {
		t.Fatalf("ID() = %q, want %q", mod.ID(), "projects")
	}
}
