// Package creativespace exposes the opt-in project canvas workspace.
package creativespace

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	creative "github.com/sailry/sailry-harness/modules/creative-space/desktop"
)

func Register(assembly *shell.Assembly) { creative.Register(assembly) }
