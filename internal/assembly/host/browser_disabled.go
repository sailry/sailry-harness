//go:build sailry_no_browser

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
)

func appendBrowser(modules []moduleapi.Module) []moduleapi.Module {
	return modules
}
