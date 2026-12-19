package sidebar

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// ProjectMenuAction registers entries in the project's native context menu and
// in the two slots around Copy path in the overview's More menu.
type ProjectMenuAction struct {
	Order      int
	Context    func(*ui.Context, *ui.Menu, *viewmodel.Project)
	BeforeCopy func(*ui.Context, *kit.Menu, *viewmodel.Project)
	AfterCopy  func(*ui.Context, *kit.Menu, *viewmodel.Project)
}

func (a *Actions) RegisterProjectMenu(action ProjectMenuAction) {
	a.ProjectMenus = append(a.ProjectMenus, action)
	slices.SortStableFunc(a.ProjectMenus, func(first, second ProjectMenuAction) int { return cmp.Compare(first.Order, second.Order) })
}
