package providers

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAccountPersistentCapability(t *testing.T) {
	t.Parallel()
	const catalog = `{"models":[
		{"slug":"gpt-6.3-astra","display_name":"Astra","visibility":"list",
		 "supported_reasoning_levels":[{"effort":"low"},{"effort":"ultra"},{"effort":"persistent"}],
		 "default_reasoning_level":"low","service_tiers":[{"id":"priority"}],
		 "model_messages":{"persistent_turn_budget":{"budget_seconds":86400,"refresh_interval_seconds":43200}}},
		{"slug":"other","display_name":"Another","visibility":"list",
		 "supported_reasoning_levels":[{"effort":"persistent"}],"default_reasoning_level":"persistent"},
		{"slug":"normal","display_name":"Normal","visibility":"list",
		 "supported_reasoning_levels":[{"effort":"high"}],"model_messages":{"persistent_turn_budget":{"budget_seconds":86400}}}
	]}`
	api := protocol.ConversationModelApiResponses
	found, err := parseAccountDiscovery(protocol.AuthenticationChatGptOAuth, api, object([]byte(catalog)))
	if err != nil || len(found) != 3 {
		t.Fatalf("account models = %#v, %v", found, err)
	}
	first := found[0].Capabilities
	if first.Persistent == nil || first.Persistent.BudgetSeconds != 86400 || len(first.Features) != 1 ||
		first.Features[0].ID != "speed" || !reflect.DeepEqual(*first.Efforts, []protocol.Effort{{Kind: "low"}}) || first.DefaultEffort.Kind != "low" {
		t.Fatalf("persistent was not separated from effort and speed: %#v", first)
	}
	if next := found[1].Capabilities; next.Persistent == nil || next.Persistent.BudgetSeconds != 0 || next.DefaultEffort != nil || len(*next.Efforts) != 0 {
		t.Fatalf("optional budget or unsupported default was misread: %#v", next)
	}
	if found[2].Capabilities.Persistent != nil {
		t.Fatal("a time budget alone enabled persistent reasoning")
	}
	for _, mode := range []struct {
		auth protocol.Authentication
		api  protocol.ConversationModelApi
	}{{protocol.AuthenticationChatGpt, api}, {protocol.AuthenticationChatGptOAuth, protocol.ConversationModelApiChatCompletions}} {
		other, err := parseAccountDiscovery(mode.auth, mode.api, object([]byte(catalog)))
		if err != nil || other[0].Capabilities.Persistent != nil {
			t.Fatalf("borrowed another route's capability on %s %s: %v", mode.auth, mode.api, err)
		}
	}
	provider := protocol.ConversationProvider{Authentication: protocol.AuthenticationChatGptOAuth, Api: api}
	saved := protocol.DefaultConversationModel()
	saved.ID = found[0].ID
	saved.CustomEfforts = true
	saved.Efforts = []protocol.Effort{{Kind: "high"}}
	added := RefreshDiscoveredCapabilities(provider, saved, found[1].Capabilities)
	if added.Capabilities == nil || added.Capabilities.Persistent == nil || saved.Capabilities != nil {
		t.Fatal("adding a capability without speed changed the original model")
	}
	refreshed := RefreshDiscoveredCapabilities(provider, added, first)
	first.Persistent.BudgetSeconds = 1
	raw, err := json.Marshal(refreshed)
	var reloaded protocol.ConversationModel
	if err != nil || json.Unmarshal(raw, &reloaded) != nil || reloaded.Capabilities.Persistent.BudgetSeconds != 86400 ||
		!reloaded.CustomEfforts || !reflect.DeepEqual(reloaded.Efforts, saved.Efforts) || len(reloaded.Capabilities.Features) != 1 {
		t.Fatalf("refresh did not survive a stored model round trip: %s (%v)", raw, err)
	}
	removed := RefreshDiscoveredCapabilities(provider, reloaded, found[2].Capabilities)
	if removed.Capabilities.Persistent != nil || len(removed.Capabilities.Features) != 0 || reloaded.Capabilities.Persistent == nil {
		t.Fatal("withdrawn capability survived refresh or mutated an earlier capture")
	}
	if ValidateFeatures(api, refreshed, map[string]string{"persistent": "true"}) == nil {
		t.Fatal("accepted a model option as a long-task request")
	}
}

func TestAccountPersistentBudget(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`null`, `{}`, `{"persistent_turn_budget":null}`} {
		if mode := accountPersistent([]byte(raw)); mode == nil || mode.BudgetSeconds != 0 {
			t.Errorf("missing budget rejected: %s", raw)
		}
	}
	for _, raw := range []string{`[]`, `{"persistent_turn_budget":[]}`, `{"persistent_turn_budget":{"budget_seconds":0}}`, `{"persistent_turn_budget":{"budget_seconds":-1}}`, `{"persistent_turn_budget":{"budget_seconds":"3600"}}`} {
		if mode := accountPersistent([]byte(raw)); mode != nil {
			t.Errorf("malformed budget accepted: %s", raw)
		}
	}
}
