//go:build !sailry_no_web_search

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	websearchnode "github.com/sailry/sailry-harness/modules/web-search/node"
)

func appendWebSearch(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, websearchnode.Module())
}
