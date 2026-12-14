package kernel

import (
	"cmp"
	"reflect"
	"slices"
)

// ModuleInfo describes a registered module without exposing contributed values,
// user input, credentials or event payloads.
type ModuleInfo struct {
	ID        string
	Requires  []string
	Listeners []string
	Provides  []Contribution
}

type Contribution struct{ Contract, Name string }

// Inspect returns an independent snapshot in startup order. It is intended
// for diagnostics after registration, including inside Validate.
func (k *Kit) Inspect() []ModuleInfo {
	out := make([]ModuleInfo, len(k.scopes))
	byID := make(map[string]*ModuleInfo, len(out))
	for i, s := range k.scopes {
		out[i] = ModuleInfo{ID: s.id, Requires: slices.Clone(s.requires), Listeners: slices.Clone(s.listeners)}
		slices.Sort(out[i].Listeners)
		byID[s.id] = &out[i]
	}
	for typ, entries := range k.services {
		for name, e := range entries {
			info := byID[e.owner]
			info.Provides = append(info.Provides, Contribution{typ.String(), name})
		}
	}
	for i := range out {
		slices.SortFunc(out[i].Provides, func(a, b Contribution) int {
			return cmp.Or(cmp.Compare(a.Contract, b.Contract), cmp.Compare(a.Name, b.Name))
		})
	}
	return out
}

// Owner identifies the provider of a typed contribution in a frozen registry.
func Owner[T any](k *Kit, name string) string {
	return k.services[reflect.TypeFor[T]()][name].owner
}
