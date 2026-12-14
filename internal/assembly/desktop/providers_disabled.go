//go:build sailry_no_providers

package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

func appendProviders(modules []shell.Module) []shell.Module {
	return modules
}
