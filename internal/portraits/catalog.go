// Package portraits describes the OneWorks collection shared by Node and Desktop.
// The image files belong to Desktop and are not embedded in the Node.
package portraits

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"sync"
)

//go:embed presets.json
var manifest []byte

type Preset struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

var collection struct {
	Presets []Preset `json:"presets"`
}

var byID = map[string]Preset{}

func init() {
	if err := json.Unmarshal(manifest, &collection); err != nil {
		panic(err)
	}
	for _, p := range collection.Presets {
		byID[p.ID] = p
	}
}

// Preserve the previously assigned defaults as the gallery grows.
const initialCollection = 32

var aliases sync.Map
var portraitID = regexp.MustCompile(`^ow-[a-z0-9]+(-[a-z0-9]+)*$`)

func Choices() []Preset { return slices.Clone(collection.Presets) }

func Lookup(id string) (Preset, bool) {
	if p, ok := byID[id]; ok {
		return p, true
	}
	if replacement, ok := aliases.Load(id); ok {
		return byID[replacement.(string)], true
	}
	return Preset{}, false
}

// RegisterLegacyAlias allows a product to keep its old stored IDs readable
// without adding them to the gallery. Registration happens at product assembly.
func RegisterLegacyAlias(alias, canonical string) error {
	if _, ok := byID[canonical]; !ok || len(alias) > 64 || !portraitID.MatchString(alias) {
		return fmt.Errorf("invalid portrait alias %q for %q", alias, canonical)
	}
	if _, exists := byID[alias]; exists {
		return fmt.Errorf("portrait %q already belongs to the gallery", alias)
	}
	if previous, _ := aliases.LoadOrStore(alias, canonical); previous != canonical {
		return fmt.Errorf("portrait alias %q already names %q", alias, previous)
	}
	return nil
}

func Seeded(seed string) Preset {
	h := fnv.New32a()
	h.Write([]byte(seed))
	return collection.Presets[h.Sum32()%initialCollection]
}
