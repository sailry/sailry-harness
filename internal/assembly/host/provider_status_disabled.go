//go:build sailry_no_provider_status

package host

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

func appendProviderStatus(modules []moduleapi.Module) []moduleapi.Module {
	return modules
}
