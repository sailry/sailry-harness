package host

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSuccessorHostUpdateDoesNotDowngradeLegacyHost(t *testing.T) {
	id := protocol.NodeID{1}
	legacy := installedIdentity{Node: id, Version: officialVersionPrefix + "0.2.13"}
	if err := validateUpdate(legacy, id, "0.1.0"); err == nil {
		t.Fatal("successor initial version reset was accepted as a managed downgrade")
	}
	successor := installedIdentity{Node: id, Version: officialVersionPrefix + "0.1.0"}
	if err := validateUpdate(successor, id, "0.1.1"); err != nil {
		t.Fatalf("subsequent successor Host upgrade was refused: %v", err)
	}
}
