//go:build !mygo1

package sidebar

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func (a ProjectResourceAction) Menu(c *ui.Context, m *ui.Menu, project *viewmodel.Project) {
	if m.Item(i18n.T(c, a.Label)).Disabled(project.Offline || a.Open == nil).Chosen() && a.Open != nil {
		a.Open(project, "")
	}
}
