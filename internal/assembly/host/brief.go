//go:build !sailry_no_brief

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	briefnode "github.com/sailry/sailry-harness/modules/brief/node"
)

func appendBrief(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, briefnode.Module())
}
