//go:build sailry_no_computer

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
)

func appendComputer(modules []moduleapi.Module) []moduleapi.Module {
	return modules
}
