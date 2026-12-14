//go:build !sailry_no_skills

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	skills "github.com/sailry/sailry-harness/modules/skills/desktop"
)

func appendSkills(modules []shell.Module) []shell.Module {
	return append(modules, skills.Register)
}
