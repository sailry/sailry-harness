//go:build mygo1

package scheduledtasksdesktop

import (
	"sync/atomic"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

// PageID is the stable navigation ID for the native Scheduled Tasks page.
const PageID shell.Page = "page:scheduled_tasks"

// Register installs the native Scheduled Tasks page and its embedded locales.
func Register(assembly *shell.Assembly) {
	assembly.WorkspacePages = append(assembly.WorkspacePages, Page())
	assembly.Locales = append(assembly.Locales, Locales)
}

// Page constructs the shell.NativePage definition for Scheduled Tasks.
func Page() shell.NativePage {
	return shell.NativePage{
		Page: PageID,
		Feature: shell.Feature{
			ID:            string(PageID),
			Icon:          icons.CalendarNav,
			Label:         "scheduled_tasks_title",
			DefaultPinned: true,
			LegacyPackage: "scheduled-tasks",
		},
		ReplacesLegacyViews: true,
		BindWindow: func(window shell.WindowContext) shell.WindowBinding {
			services, ok := viewapi.WindowServices(window.Context)
			if !ok {
				return shell.WindowBinding{}
			}
			// Worker completions may arrive after navigation or window close.
			var mounted atomic.Pointer[ui.Context]
			changes := ui.NewSignal(uint64(0))
			wake := services.Wake
			services.Wake = func() {
				if c := mounted.Load(); c != nil {
					c.Post(func() {
						if mounted.Load() == c {
							changes.Set(changes.Peek() + 1)
							if window.App != nil {
								window.App.Notify()
							}
						}
					})
				}
				if wake != nil {
					wake()
				}
			}
			ctrl := newController(window.Context, services, window.Visible)
			ctrl.projectsEnabled = window.ProjectsEnabled
			return shell.WindowBinding{
				Render: func(c *ui.Context) {
					mounted.Store(c)
					ui.OnCleanup(func() { mounted.CompareAndSwap(c, nil) })
					ctrl.render(c, changes)
				},
				Slots: func() shell.WorkspaceSlots {
					slots := ctrl.slots()
					observe := func(render func(*ui.Context)) func(*ui.Context) {
						if render == nil {
							return nil
						}
						return func(c *ui.Context) { ui.Dynamic(func() { changes.Get(); render(c) }) }
					}
					slots.DetailsHeader = observe(slots.DetailsHeader)
					slots.Details = observe(slots.Details)
					return slots
				},
				Sync:  ctrl.sync,
				Close: func() { mounted.Store(nil); ctrl.close() },
			}
		},
		Render: func(c *ui.Context, _ *shell.App) {
			kit.Result(c, kit.ResultProps{
				Icon:     icons.CalendarNav,
				Title:    i18n.T(c, "scheduled_tasks_title"),
				SubTitle: i18n.T(c, "scheduled_tasks_description"),
			}).Style(style.Grow(1), style.Justify(style.Center))
		},
	}
}
