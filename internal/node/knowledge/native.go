package knowledge

import (
	"github.com/sailry/sailry-harness/internal/node/knowledge/contract"
)

func Native(path string) (string, error) { return contract.Native(path) }
func Excluded(name string) bool          { return contract.Excluded(name) }
func Protected(path string) bool         { return contract.Protected(path) }
