//go:build sailry_no_web_search

package host

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

func appendWebSearch(modules []moduleapi.Module) []moduleapi.Module {
	return modules
}
