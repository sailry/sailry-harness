package providers

import (
	"encoding/json"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDiscoveryAccountInventory(t *testing.T) {
	var catalog protocol.ConversationDiscoveryCatalog
	if err := json.Unmarshal([]byte(`{"endpoint":"https://example.org","authoritative":true,"models":[{"id":"current","context":8192,"output":512,"capabilities":null},{"id":"added","context":2048,"output":256,"capabilities":null}]}`), &catalog); err != nil {
		t.Fatal(err)
	}
	original := protocol.ConversationProvider{
		Api: protocol.ConversationModelApiPlugin, Authentication: protocol.AuthenticationPlugin,
		Models:       []protocol.ConversationModel{{ID: "expired"}, {ID: "current", Context: 4096, CustomCapabilities: true, Vision: true}},
		DefaultModel: "current",
	}
	complete := func(m protocol.ConversationDiscoveryModel) protocol.ConversationModel {
		return protocol.ConversationModel{ID: m.ID, Context: *m.Context, Output: *m.Output}
	}
	p := original
	ApplyDiscovery(&p, catalog, complete)
	if len(p.Models) != 2 || p.Models[0].ID != "current" || !p.Models[0].Vision || p.Models[0].Context != 8192 || p.Models[1].ID != "added" || p.DefaultModel != "current" {
		t.Fatalf("wrong refreshed catalog: %+v", p.Models)
	}
	if original.Models[0].ID != "expired" || original.Models[1].Context != 4096 {
		t.Fatal("discovery mutated the captured provider")
	}
	p.DefaultModel = "added"
	catalog.Models = catalog.Models[:1]
	ApplyDiscovery(&p, catalog, complete)
	if p.DefaultModel != "current" {
		t.Fatal("removed default was retained")
	}
	catalog.Models = nil
	ApplyDiscovery(&p, catalog, complete)
	if len(p.Models) != 0 || p.DefaultModel != "" {
		t.Fatal("empty inventory left stale models")
	}
	for _, auth := range []protocol.Authentication{protocol.AuthenticationApiKey, protocol.AuthenticationPlugin} {
		p = original
		p.Authentication = auth
		catalog.Authoritative = auth != protocol.AuthenticationPlugin
		ApplyDiscovery(&p, catalog, complete)
		if len(p.Models) != 2 || p.DefaultModel != "current" {
			t.Fatal("ordinary discovery removed configured models")
		}
	}
}
