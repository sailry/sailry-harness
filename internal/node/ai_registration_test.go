package node

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAIRegistrationRoutes(t *testing.T) {
	feature := moduleapi.AIExtension("extra", protocol.AICapabilitySpec{ID: aiFixtureKind, Label: "Extract"})
	adapter := &aiAdapterFixture{serviceTestModule: "acme"}
	a, err := moduleapi.Compile(moduleapi.Assembly{Modules: []moduleapi.Module{feature, adapter}})
	if err != nil {
		t.Fatal(err)
	}
	n := &Node{modules: a}
	routes := map[string]string{}
	for _, r := range n.moduleRoutes() {
		if r.Kind == "capability" || r.Kind == "driver" {
			if r.Name != string(aiFixtureKind) {
				t.Fatalf("unregistered capability: %+v", r)
			}
			routes[r.Kind] = r.Owner
		}
	}
	if routes["capability"] != "extra" || routes["driver"] != "acme" || n.hasAICapability(protocol.AIOCR) {
		t.Fatal(routes)
	}
	for _, bad := range []moduleapi.Module{
		moduleapi.AIProviderModule("clash", aiFixtureKind),
		moduleapi.AIProviderModule("malformed", "a b"),
		moduleapi.AIExtension("invalid", protocol.AICapabilitySpec{ID: "bad", Label: "Bad", Input: []byte("{")}),
	} {
		if _, err := moduleapi.Compile(moduleapi.Assembly{Modules: []moduleapi.Module{feature, bad}}); err == nil {
			t.Error(bad.ID())
		}
	}
}
