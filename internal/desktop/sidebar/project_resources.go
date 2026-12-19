package sidebar

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

type ProjectOpen func(project *viewmodel.Project, worktreePath string)

// ProjectResourceAction contributes a single action to both the sidebar
// context menu and the overview toolbar, without owning their layout.
type ProjectResourceAction struct {
	Label string
	Icon  *ui.SVG
	Order int
	Open  ProjectOpen
}
