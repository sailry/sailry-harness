//go:build !sailry_no_files

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	filesnode "github.com/sailry/sailry-harness/modules/files/node"
)

func appendFiles(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, filesnode.Module())
}
