//go:build sailry_no_skills

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

func appendSkills(modules []shell.Module) []shell.Module {
	return modules
}
