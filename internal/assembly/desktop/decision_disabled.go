//go:build !sailry_with_decision || sailry_no_decision

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

func appendDecision(modules []shell.Module) []shell.Module {
	return modules
}
