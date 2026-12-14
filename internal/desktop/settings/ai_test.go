package settings

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAIEditorCatalog(t *testing.T) {
	p := protocol.ConversationProvider{ID: protocol.NewProviderID(), Name: "example", Enabled: true, Revision: 6, Endpoint: "https://example.invalid", Headers: map[string]string{"secret": "value"}, Models: []protocol.ConversationModel{{ID: "scan"}, {ID: "locked", Locked: true}}}
	var a AIEditor
	a.Update(protocol.DefaultAISettings(), []protocol.ConversationProvider{p, {ID: protocol.NewProviderID(), Enabled: false}})
	if len(a.Providers) != 1 {
		t.Fatal("disabled provider offered")
	}
	got := a.Providers[0]
	if len(got.Models) != 1 || got.Models[0].ID != "scan" || got.ID != p.ID || got.Revision != 6 || got.Endpoint != "" || got.Headers != nil {
		t.Fatal("unfiltered model catalog")
	}
}
