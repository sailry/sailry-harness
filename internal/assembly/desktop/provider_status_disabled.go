//go:build sailry_no_provider_status

package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

func appendProviderStatus(modules []shell.Module) []shell.Module {
	return modules
}
