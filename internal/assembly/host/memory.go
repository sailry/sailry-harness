//go:build !sailry_no_memory

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	memorynode "github.com/sailry/sailry-harness/modules/memory/node"
)

func appendMemory(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, memorynode.Module())
}
