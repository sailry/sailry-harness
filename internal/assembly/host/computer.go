//go:build !sailry_no_computer

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	computernode "github.com/sailry/sailry-harness/modules/computer/node"
)

func appendComputer(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, computernode.Module())
}
