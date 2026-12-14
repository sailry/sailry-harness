//go:build !sailry_no_knowledge

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/modules/knowledge/desktop/citations"
)

func appendKnowledge(modules []shell.Module) []shell.Module {
	return append(modules, citations.Register)
}
