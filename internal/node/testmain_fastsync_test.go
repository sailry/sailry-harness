package node

import "github.com/sailry/sailry-harness/internal/turso"

func init() {
	turso.EnableTestFastSync()
}
