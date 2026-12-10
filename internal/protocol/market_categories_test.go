package protocol

import (
	"encoding/json"
	"testing"
)

func TestPluginCategoryAcceptsCustomAndRejectsInvalid(t *testing.T) {
	t.Parallel()
	for _, valid := range []string{"development", "writing", "office", "marketing", "design", "professional", "life", "写作"} {
		raw, err := json.Marshal(valid)
		if err != nil {
			t.Fatalf("marshal %q: %v", valid, err)
		}
		var got PluginCategory
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("unmarshal valid PluginCategory %q failed: %v", valid, err)
		}
		if string(got) != valid {
			t.Fatalf("got %q, want %q", got, valid)
		}
	}
	for _, invalid := range []string{"", "   ", "bad\ncat", "bad\x00cat"} {
		raw, _ := json.Marshal(invalid)
		var got PluginCategory
		if err := json.Unmarshal(raw, &got); err == nil {
			t.Fatalf("expected error for invalid PluginCategory %q, got %q", invalid, got)
		}
	}
}

func TestCatalogCategoryLocalizationRoundTrip(t *testing.T) {
	t.Parallel()
	listing := BotCatalogListing{
		SchemaVersion: 1,
		Categories: map[string]map[string]string{
			"writing": {"zh-CN": "写作", "en": "Writing"},
		},
		Bots: []BotCatalogEntry{{
			ID:       "copy-writer",
			Version:  "1.0.0",
			Category: "writing",
			Avatar:   "ow-fox-orange",
			Digest:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			Locales: map[string]BotCatalogLocale{
				"en": {Name: "Copywriter", Description: "Draft copy", Instructions: "Write clearly"},
			},
		}},
	}
	raw, err := json.Marshal(listing)
	if err != nil {
		t.Fatal(err)
	}
	var decoded BotCatalogListing
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal BotCatalogListing with categories failed: %v", err)
	}
	if decoded.Categories["writing"]["zh-CN"] != "写作" {
		t.Fatalf("unexpected categories map: %+v", decoded.Categories)
	}

	cat := PluginCategory("marketing")
	entry := DefaultPluginCatalogEntry()
	entry.ID, entry.Name = "campaign-kit", "Campaign Kit"
	entry.Category = &cat
	entry.CategoryLocales = map[string]string{"zh-CN": "营销", "en": "Marketing"}
	pRaw, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	var pDecoded PluginCatalogEntry
	if err := json.Unmarshal(pRaw, &pDecoded); err != nil {
		t.Fatalf("unmarshal PluginCatalogEntry with custom category failed: %v", err)
	}
	if pDecoded.Category == nil || *pDecoded.Category != "marketing" || pDecoded.CategoryLocales["zh-CN"] != "营销" {
		t.Fatalf("unexpected decoded PluginCatalogEntry: %+v", pDecoded)
	}
}
