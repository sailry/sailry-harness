package moduleapi

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// MarketSourceSpec defines one configurable market source for plugins, skills,
// or bots. Standard HTTP JSON catalogs only need CatalogURL (and optional
// Headers for enterprise auth); heterogeneous external registries can provide
// one of the typed adapter callbacks instead.
type MarketSourceSpec struct {
	Descriptor     protocol.MarketSourceDescriptor
	CatalogURL     string
	RawURL         string
	Headers        func(ctx context.Context) (http.Header, error)
	SearchPlugins  func(ctx context.Context, query string, page uint32, force bool) (protocol.PluginCatalogPage, error)
	DownloadPlugin func(ctx context.Context, id, version string) ([]byte, error)
	SearchSkills   func(ctx context.Context, query string, page uint32, force bool) (protocol.PluginSkillcatalogPage, error)
	ReadBots       func(ctx context.Context, force bool) (protocol.BotCatalogListing, error)
	ReportInstall  func(ctx context.Context, id string)
}

// MarketSourceHost is optionally supported by Host implementations to register
// or remove market sources dynamically from native modules.
type MarketSourceHost interface {
	RegisterMarketSource(spec MarketSourceSpec)
	UnregisterMarketSource(kind protocol.MarketKind, id string)
}

// MarketSourceRegistry holds configured market sources for a Node.
type MarketSourceRegistry struct {
	mu      sync.RWMutex
	sources map[protocol.MarketKind][]MarketSourceSpec
}

// NewMarketSourceRegistry creates an empty MarketSourceRegistry.
func NewMarketSourceRegistry() *MarketSourceRegistry {
	return &MarketSourceRegistry{
		sources: make(map[protocol.MarketKind][]MarketSourceSpec),
	}
}

// Register adds or updates a market source by (Kind, ID).
func (r *MarketSourceRegistry) Register(spec MarketSourceSpec) {
	id := strings.TrimSpace(spec.Descriptor.ID)
	kind := spec.Descriptor.Kind
	if id == "" || !kind.Valid() || !plugins.SkillsEnabled && kind == protocol.MarketKindSkills {
		return
	}
	spec.Descriptor.ID = id
	if strings.TrimSpace(spec.Descriptor.Label) == "" {
		spec.Descriptor.Label = id
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.sources[kind]
	for i := range list {
		if list[i].Descriptor.ID == id {
			list[i] = spec
			r.sources[kind] = sortMarketSources(list)
			return
		}
	}
	r.sources[kind] = sortMarketSources(append(list, spec))
}

// Replace replaces all sources for kind with specs.
func (r *MarketSourceRegistry) Replace(kind protocol.MarketKind, specs ...MarketSourceSpec) {
	if !kind.Valid() || !plugins.SkillsEnabled && kind == protocol.MarketKindSkills {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	next := make([]MarketSourceSpec, 0, len(specs))
	seen := make(map[string]bool, len(specs))
	for _, spec := range specs {
		id := strings.TrimSpace(spec.Descriptor.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		spec.Descriptor.ID = id
		spec.Descriptor.Kind = kind
		if strings.TrimSpace(spec.Descriptor.Label) == "" {
			spec.Descriptor.Label = id
		}
		next = append(next, spec)
	}
	r.sources[kind] = sortMarketSources(next)
}

// Remove removes a source by (Kind, ID).
func (r *MarketSourceRegistry) Remove(kind protocol.MarketKind, id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sources[kind] = slices.DeleteFunc(r.sources[kind], func(s MarketSourceSpec) bool {
		return s.Descriptor.ID == id
	})
}

// Get returns a copy of the source registered for (Kind, ID).
func (r *MarketSourceRegistry) Get(kind protocol.MarketKind, id string) (MarketSourceSpec, bool) {
	id = strings.TrimSpace(id)
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, spec := range r.sources[kind] {
		if spec.Descriptor.ID == id {
			return spec, true
		}
	}
	return MarketSourceSpec{}, false
}

// List returns all registered sources for kind in priority order.
func (r *MarketSourceRegistry) List(kind protocol.MarketKind) []MarketSourceSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.sources[kind])
}

// All returns all registered source descriptors across all kinds.
func (r *MarketSourceRegistry) All() []protocol.MarketSourceDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	kinds := []protocol.MarketKind{
		protocol.MarketKindPlugins,
		protocol.MarketKindSkills,
		protocol.MarketKindThemes,
		protocol.MarketKindBots,
	}
	var out []protocol.MarketSourceDescriptor
	for _, kind := range kinds {
		for _, spec := range r.sources[kind] {
			out = append(out, spec.Descriptor)
		}
	}
	return out
}

func sortMarketSources(list []MarketSourceSpec) []MarketSourceSpec {
	slices.SortStableFunc(list, func(a, b MarketSourceSpec) int {
		if c := cmp.Compare(a.Descriptor.Priority, b.Descriptor.Priority); c != 0 {
			return c
		}
		return cmp.Compare(a.Descriptor.ID, b.Descriptor.ID)
	})
	return list
}
