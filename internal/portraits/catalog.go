// Package portraits describes the OneWorks collection shared by Node and Desktop.
// The image files belong to Desktop and are not embedded in the Node.
package portraits

import (
	_ "embed"
	"encoding/json"
	"hash/fnv"
	"slices"
)

//go:embed presets.json
var manifest []byte

type Preset struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

var collection struct {
	Presets    []Preset `json:"presets"`
	Frames     int      `json:"frames"`
	FrameSize  int      `json:"frame_size"`
	DurationMS int64    `json:"duration_ms"`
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

// The first 32 entries form the stable seed mapping. The fixed product portrait
// follows them and is intentionally excluded from random selection.
const initialCollection = 32

func Choices() []Preset               { return slices.Clone(collection.Presets[:initialCollection]) }
func Lookup(id string) (Preset, bool) { p, ok := byID[id]; return p, ok }
func Seeded(seed string) Preset {
	h := fnv.New32a()
	h.Write([]byte(seed))
	return collection.Presets[h.Sum32()%initialCollection]
}
func Animation() (frames, size int, durationMS int64) {
	return collection.Frames, collection.FrameSize, collection.DurationMS
}
