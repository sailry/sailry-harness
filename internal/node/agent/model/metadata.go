package model

import (
	"fmt"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
)

const indexMetadataKey = "sailry.index"

type indexMetadata struct{ Index uint64 }

func (*indexMetadata) Options() {}
func PartIndex(part fantasy.StreamPart) (uint64, bool) {
	value, ok := part.ProviderMetadata[indexMetadataKey].(*indexMetadata)
	if !ok || value == nil {
		return 0, false
	}
	return value.Index, true
}

// ApplyStreamMetadata is the provider-to-canonical carrier boundary. The engine
// owns text accumulation and slot identity; transport owns provider signatures.
func ApplyStreamMetadata(block *canonical.Block, part fantasy.StreamPart) error {
	if block == nil {
		return fmt.Errorf("canonical output block is missing")
	}
	if err := ApplyPluginMetadata(block, part); err != nil {
		return err
	}
	return applyProviderMetadata(block, part)
}
