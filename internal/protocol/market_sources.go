package protocol

import (
	"encoding/json"
	"slices"
	"strings"
)

// MarketKind identifies one of the four Market catalog tabs.
type MarketKind string

const (
	MarketKindPlugins MarketKind = "plugins"
	MarketKindSkills  MarketKind = "skills"
	MarketKindThemes  MarketKind = "themes"
	MarketKindBots    MarketKind = "bots"
)

// Valid reports whether kind is a supported market catalog tab.
func (kind MarketKind) Valid() bool {
	switch kind {
	case MarketKindPlugins, MarketKindSkills, MarketKindThemes, MarketKindBots:
		return true
	default:
		return false
	}
}

// MarketSourceDescriptor describes one configured catalog source for a market tab.
type MarketSourceDescriptor struct {
	ID             string            `json:"id"`
	Kind           MarketKind        `json:"kind"`
	Label          string            `json:"label"`
	LabelLocales   map[string]string `json:"label_locales,omitempty"`
	DefaultLocales []string          `json:"default_locales,omitempty"`
	Priority       int               `json:"priority,omitempty"`
	BuiltIn        bool              `json:"built_in,omitempty"`
	Origin         string            `json:"origin,omitempty"`
}

func (value *MarketSourceDescriptor) UnmarshalJSON(data []byte) error {
	type plain MarketSourceDescriptor
	return DecodeObject(data, (*plain)(value), []string{"id", "kind", "label"}, false)
}

func (value MarketSourceDescriptor) MarshalJSON() ([]byte, error) {
	type plain MarketSourceDescriptor
	encoded := plain(value)
	if len(encoded.LabelLocales) == 0 {
		encoded.LabelLocales = nil
	}
	if len(encoded.DefaultLocales) == 0 {
		encoded.DefaultLocales = nil
	}
	return json.Marshal(encoded)
}

// MarketSources is the list_market_sources command output.
type MarketSources struct {
	Sources []MarketSourceDescriptor `json:"sources"`
}

func (value *MarketSources) UnmarshalJSON(data []byte) error {
	type plain MarketSources
	return DecodeObject(data, (*plain)(value), []string{"sources"}, false)
}

func (value MarketSources) MarshalJSON() ([]byte, error) {
	type plain MarketSources
	encoded := plain(value)
	encoded.Sources = normalizeCollections(encoded.Sources)
	return json.Marshal(encoded)
}

// PluginMarketSourceDeclaration declares an external HTTP catalog source
// contributed by a plugin manifest.
type PluginMarketSourceDeclaration struct {
	ID             string            `json:"id"`
	Kind           MarketKind        `json:"kind"`
	Label          string            `json:"label"`
	LabelLocales   map[string]string `json:"label_locales,omitempty"`
	CatalogURL     string            `json:"catalog_url"`
	RawURL         string            `json:"raw_url,omitempty"`
	DefaultLocales []string          `json:"default_locales,omitempty"`
	Priority       int               `json:"priority,omitempty"`
}

func (value *PluginMarketSourceDeclaration) UnmarshalJSON(data []byte) error {
	type plain PluginMarketSourceDeclaration
	return DecodeObject(data, (*plain)(value), []string{"id", "kind", "label", "catalog_url"}, false)
}

// LocalizedMarketSourceLabel returns the localized display label for desc.
func LocalizedMarketSourceLabel(desc MarketSourceDescriptor, locale string) string {
	loc := strings.TrimSpace(locale)
	if loc != "" && len(desc.LabelLocales) > 0 {
		if label := strings.TrimSpace(desc.LabelLocales[loc]); label != "" {
			return label
		}
		keys := make([]string, 0, len(desc.LabelLocales))
		for k := range desc.LabelLocales {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		lower := strings.ToLower(strings.ReplaceAll(loc, "_", "-"))
		for _, k := range keys {
			if strings.ToLower(strings.ReplaceAll(strings.TrimSpace(k), "_", "-")) == lower {
				if v := strings.TrimSpace(desc.LabelLocales[k]); v != "" {
					return v
				}
			}
		}
		base, _, _ := strings.Cut(lower, "-")
		if base != "" {
			for _, k := range keys {
				if strings.ToLower(strings.ReplaceAll(strings.TrimSpace(k), "_", "-")) == base {
					if v := strings.TrimSpace(desc.LabelLocales[k]); v != "" {
						return v
					}
				}
			}
			for _, k := range keys {
				kb := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(k), "_", "-"))
				if strings.HasPrefix(kb, base+"-") {
					if v := strings.TrimSpace(desc.LabelLocales[k]); v != "" {
						return v
					}
				}
			}
		}
	}
	if strings.TrimSpace(desc.Label) != "" {
		return desc.Label
	}
	return desc.ID
}

// DefaultMarketSourceID picks the default source ID for the given locale.
// Exact locale match wins, followed by language-prefix match (e.g. "zh" for
// "zh-CN"), then wildcard "*", and finally the first available source.
func DefaultMarketSourceID(sources []MarketSourceDescriptor, locale string) string {
	if len(sources) == 0 {
		return ""
	}
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(locale), "_", "-"))
	base, _, _ := strings.Cut(norm, "-")
	wildcard := ""
	prefixMatch := ""
	for _, src := range sources {
		for _, tag := range src.DefaultLocales {
			t := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"))
			if t == "" {
				continue
			}
			if norm != "" && t == norm {
				return src.ID
			}
			if prefixMatch == "" && base != "" && (t == base || strings.HasPrefix(t, base+"-")) {
				prefixMatch = src.ID
			}
			if wildcard == "" && t == "*" {
				wildcard = src.ID
			}
		}
	}
	if prefixMatch != "" {
		return prefixMatch
	}
	if wildcard != "" {
		return wildcard
	}
	return sources[0].ID
}

func init() {
	commandVariants["list_market_sources"] = nil
	outputVariants["market_sources"] = func() any { return new(MarketSources) }
}
