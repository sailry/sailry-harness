//go:build sailry_no_brief

package host

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

func appendBrief(modules []moduleapi.Module) []moduleapi.Module {
	return modules
}
