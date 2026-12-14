//go:build sailry_no_memory

package host

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

func appendMemory(modules []moduleapi.Module) []moduleapi.Module {
	return modules
}
