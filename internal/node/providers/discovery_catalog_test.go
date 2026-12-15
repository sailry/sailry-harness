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

func TestAutomaticContextCeiling(t *testing.T) {
	ref := &protocol.ConversationCatalogModel{ID: "model", Context: new(uint32(1_048_576)), Output: new(uint32(128_000))}
	for _, p := range []protocol.ConversationProvider{
		{Api: protocol.ConversationModelApiPlugin, Authentication: protocol.AuthenticationPlugin},
		{Api: protocol.ConversationModelApiResponses, Authentication: protocol.AuthenticationApiKey},
	} {
		found := protocol.ConversationDiscoveryModel{ID: ref.ID}
		fromCatalog := DiscoveredModel(p, found, ref)
		if fromCatalog.Context != 400_000 || fromCatalog.Output != 128_000 || *ref.Context != 1_048_576 {
			t.Fatalf("catalog window = %+v", fromCatalog)
		}
		found.Context = new(uint32(1_050_000))
		fresh := DiscoveredModel(p, found, nil)
		if fresh.Context != 400_000 || fresh.AutoContext != 400_000 || *found.Context != 1_050_000 {
			t.Fatalf("native window = %+v", fresh)
		}
		old := fresh
		old.Context, old.AutoContext = 1_050_000, 1_050_000
		if m := MergeDiscoveredModel(p, old, fresh); m.Context != 400_000 {
			t.Fatalf("refresh kept old automatic limit: %+v", m)
		}
		old.Context = 1_000_000
		for range 2 {
			old = MergeDiscoveredModel(p, old, fresh)
			if old.Context != 1_000_000 {
				t.Fatalf("refresh replaced manual window: %+v", old)
			}
		}
		found.Context = new(uint32(96_000))
		if small := DiscoveredModel(p, found, ref); small.Context != 96_000 || small.Output > small.Context {
			t.Fatalf("small native window = %+v", small)
		}
	}
}

func TestDiscoveryBadgeRefresh(t *testing.T) {
	rows, _, err := parseDiscovery(protocol.ConversationModelApiChatCompletions, object([]byte(`{"data":[{"id":"model","badge":"0.3×","badge_tooltip":"Quote","badge_tooltip_locales":{"zh-CN":"Local quote"}}]}`)))
	if err != nil || len(rows) != 1 {
		t.Fatalf("bad discovery: %v", err)
	}
	p := protocol.ConversationProvider{Api: protocol.ConversationModelApiPlugin, Authentication: protocol.AuthenticationPlugin}
	m := DiscoveredModel(p, rows[0], nil)
	m.CustomCapabilities, m.Tools = true, true
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var saved protocol.ConversationModel
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Badge != "0.3×" || saved.BadgeTooltip != "Quote" || saved.BadgeTooltipLocales["zh-CN"] != "Local quote" {
		t.Fatalf("lost badge: %+v", saved)
	}
	next := protocol.ConversationDiscoveryModel{ID: "model", Badge: "1×"}
	fresh := MergeDiscoveredModel(p, saved, DiscoveredModel(p, next, nil))
	if fresh.Badge != "1×" || fresh.BadgeTooltip != "" || len(fresh.BadgeTooltipLocales) != 0 || !fresh.Tools {
		t.Fatalf("stale quote: %+v", fresh)
	}
	for _, badge := range []string{"", "line\nbreak", "1234567890123456789012345678901234567890123456789"} {
		next.Badge = badge
		updated := MergeDiscoveredModel(p, fresh, DiscoveredModel(p, next, nil))
		if updated.Badge != "" {
			t.Fatalf("expired quote persisted: %q", updated.Badge)
		}
	}
}
