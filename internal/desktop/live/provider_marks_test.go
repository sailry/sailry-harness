package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A package's brand that the collection has no mark for shows the mark the
// package declares, on the brand and on each of its sign-ins.
func TestPackageBrandMark(t *testing.T) {
	brand := "markless"
	entry := protocol.ConversationPresetsEntry{
		Source:  protocol.ConversationPresetsSource{Kind: "package"},
		Package: &protocol.PluginReference{Name: "markless"},
	}
	entry.Preset.ID, entry.Preset.Name, entry.Preset.Brand, entry.Preset.Offered = "markless-global", "Markless International", &brand, true
	entry.Preset.Auth.Kind = "plugin"
	entry.Preset.Locales = map[string]string{"fr": "Accès international"}
	entry.Preset.BrandDisplay = &protocol.PluginDesktopNavigation{Label: "Markless", Locales: map[string]string{"fr": "Marque"}, Icon: &protocol.PluginDesktopIcon{
		Kind: "Svg", Data: protocol.PluginDesktopIconSvgPayload{Svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><circle cx="4" cy="4" r="4" fill="currentColor"/></svg>`},
	}}
	key := presetBrand(entry)
	if icons.Brand(key) != nil || icons.Brand(entry.Preset.ID) != nil {
		t.Fatal("the collection has a mark for the test brand")
	}
	node := protocol.NodeID{1}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = node
	controller := client.New(&conversationTestTransport{snapshot: snapshot})
	r := &Runtime{App: &shell.App{Settings: settings.New()}, controller: controller}
	r.applyPresets(protocol.ConversationPresetsListing{Entries: []protocol.ConversationPresetsEntry{entry}})
	qualified := node.String() + "/" + key
	if icons.Brand(qualified) == nil || icons.BrandColor(qualified) == nil {
		t.Fatal("the brand does not show the mark its package declares")
	}
	if icons.Brand(entry.Preset.ID) != nil {
		t.Fatal("the declared mark was given to another identifier")
	}
	brands := r.providerCatalogBrands
	if len(brands) != 1 || brands[0].Node != node.String() || brands[0].ID != qualified || brands[0].Name != "Markless" || len(brands[0].Methods) != 1 {
		t.Fatalf("brands = %+v", brands)
	}
	if brands[0].Locales["fr"] != "Marque" || brands[0].Methods[0].Locales["fr"] != "Accès international" {
		t.Fatal("preset and brand translations must remain distinct")
	}
	mark := icons.Brand(qualified)
	if icons.Brand(key) != nil || icons.Brand((protocol.NodeID{2}).String()+"/"+key) != nil {
		t.Fatal("a package mark escaped its Node")
	}
	r.applyPresets(protocol.ConversationPresetsListing{Entries: []protocol.ConversationPresetsEntry{entry}})
	if icons.Brand(qualified) != mark {
		t.Fatal("unchanged package mark was parsed again")
	}
	// A second window on this Node must retain its own registration.
	other := &Runtime{App: &shell.App{Settings: settings.New()}, controller: controller}
	other.applyPresets(protocol.ConversationPresetsListing{Entries: []protocol.ConversationPresetsEntry{entry}})
	other.applyPresets(protocol.ConversationPresetsListing{})
	if icons.Brand(qualified) != mark {
		t.Fatal("another window discarded the original catalog's mark")
	}
	r.applyPresets(protocol.ConversationPresetsListing{})
	if icons.Brand(qualified) != nil {
		t.Fatal("removed package retained its registered mark")
	}
	// The collection's own mark is not replaced by a declared one.
	before := icons.Brand("openai")
	t.Cleanup(icons.Declare("openai", mark))
	if icons.Brand("openai") != before {
		t.Fatal("a declared mark replaced the collection's")
	}
}
