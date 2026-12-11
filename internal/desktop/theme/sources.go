package theme

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// SourceSpec describes one configurable Theme Market catalog source.
type SourceSpec struct {
	Descriptor protocol.MarketSourceDescriptor
	CatalogURL string
	RawURL     string
	Headers    func(ctx context.Context) (http.Header, error)
}

// SourceRegistry holds configured Theme Market sources for Desktop.
type SourceRegistry struct {
	mu       sync.RWMutex
	sources  []SourceSpec
	revision uint64
}

// DefaultSourceRegistry returns a registry seeded with the official Sailry
// Themes catalog.
func DefaultSourceRegistry() *SourceRegistry {
	reg := &SourceRegistry{}
	reg.Register(SourceSpec{
		Descriptor: protocol.MarketSourceDescriptor{
			ID:    "official",
			Kind:  protocol.MarketKindThemes,
			Label: "Official",
			LabelLocales: map[string]string{
				"zh-CN": "官方",
				"zh-TW": "官方",
			},
			DefaultLocales: []string{"*"},
			Priority:       10,
			BuiltIn:        true,
			Origin:         "official",
		},
		CatalogURL: ThemeCatalogURL,
		RawURL:     ThemeRawURL,
	})
	return reg
}

// Register adds or updates a theme market source by ID.
func (r *SourceRegistry) Register(spec SourceSpec) {
	id := strings.TrimSpace(spec.Descriptor.ID)
	if id == "" {
		return
	}
	spec.Descriptor.ID = id
	spec.Descriptor.Kind = protocol.MarketKindThemes
	if strings.TrimSpace(spec.Descriptor.Label) == "" {
		spec.Descriptor.Label = id
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.revision++
	for i := range r.sources {
		if r.sources[i].Descriptor.ID == id {
			r.sources[i] = spec
			r.sortLocked()
			return
		}
	}
	r.sources = append(r.sources, spec)
	r.sortLocked()
}

// Replace replaces all registered theme sources with specs.
func (r *SourceRegistry) Replace(specs ...SourceSpec) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.revision++
	next := make([]SourceSpec, 0, len(specs))
	seen := make(map[string]bool, len(specs))
	for _, spec := range specs {
		id := strings.TrimSpace(spec.Descriptor.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		spec.Descriptor.ID = id
		spec.Descriptor.Kind = protocol.MarketKindThemes
		if strings.TrimSpace(spec.Descriptor.Label) == "" {
			spec.Descriptor.Label = id
		}
		next = append(next, spec)
	}
	r.sources = next
	r.sortLocked()
}

// Remove deletes a theme source by ID.
func (r *SourceRegistry) Remove(id string) {
	id = strings.TrimSpace(id)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.revision++
	r.sources = slices.DeleteFunc(r.sources, func(s SourceSpec) bool {
		return s.Descriptor.ID == id
	})
}

// Revision returns a monotonically increasing counter bumped on every mutation.
func (r *SourceRegistry) Revision() uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.revision
}

// Get looks up a theme source by ID.
func (r *SourceRegistry) Get(id string) (SourceSpec, bool) {
	id = strings.TrimSpace(id)
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, spec := range r.sources {
		if spec.Descriptor.ID == id {
			return spec, true
		}
	}
	return SourceSpec{}, false
}

// List returns all registered theme sources in priority order.
func (r *SourceRegistry) List() []SourceSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.sources)
}

// Descriptors returns the public descriptors of all registered theme sources.
func (r *SourceRegistry) Descriptors() []protocol.MarketSourceDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]protocol.MarketSourceDescriptor, 0, len(r.sources))
	for _, s := range r.sources {
		out = append(out, s.Descriptor)
	}
	return out
}

func (r *SourceRegistry) sortLocked() {
	slices.SortStableFunc(r.sources, func(a, b SourceSpec) int {
		if c := cmp.Compare(a.Descriptor.Priority, b.Descriptor.Priority); c != 0 {
			return c
		}
		return cmp.Compare(a.Descriptor.ID, b.Descriptor.ID)
	})
}
