//go:build !sailry_no_browser

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	browsernode "github.com/sailry/sailry-harness/modules/browser/node"
)

func appendBrowser(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, browsernode.Builtin(), browsernode.External())
}
