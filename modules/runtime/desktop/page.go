//go:build !mygo1

package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func Page() settings.NativePage {
	return settings.NativePage{
		Section:    settings.Runtime,
		Group:      "settings_group_tools",
		Icon:       icons.Cpu,
		Order:      600,
		Render:     render,
		BindWindow: settings.BindWindow(runtimeSettingsHost.BindRuntimeSettings),
	}
}

// render shows the bundled Python and its package index, a custom URL when
// chosen.
func render(c *ui.Context, m *settings.State) {
	py := &m.Python
	kit.Group(c, "python", i18n.T(c, "runtime_python"), "", nil, func() {
		if m.PythonStatus != "" {
			kit.Result(c, kit.ResultProps{Title: i18n.T(c, m.PythonStatus), Card: true})
			return
		}
		kit.Card(c, func() {
			// "Bundled" is a fact of the setting: a tag after its title.
			kit.LeadTagRow(c, "version", nil, i18n.T(c, "runtime_python_version"), []string{i18n.T(c, "runtime_python_bundled")}, "", func() {
				ui.Text(c, m.PythonVersion).FontSize(kit.RowFont)
			})
			options := append([]string(nil), m.Indexes...)
			if len(options) == 0 {
				return
			}
			options[len(options)-1] = i18n.T(c, "runtime_python_custom")
			title := i18n.T(c, "runtime_python_index")
			kit.WideRow(c, "index", title, "", func() {
				if settings.Pick(c, "select", title, &py.Draft.Index, options, py.Pending).Fill().Changed() && py.Draft.Index != len(options)-1 {
					if m.PackageActions != nil && m.PackageActions.SavePython != nil {
						m.PackageActions.SavePython()
					} else {
						py.Commit()
					}
				}
			})
			if py.Draft.Index == len(options)-1 {
				title := i18n.T(c, "runtime_python_custom_url")
				kit.WideRow(c, "custom", title, "", func() {
					if ui.TextInput(c.Key("input"), &py.Draft.Custom).Label(title).Placeholder("https://").FillWidth().Disabled(py.Pending).Submitted() {
						if m.PackageActions != nil && m.PackageActions.SavePython != nil {
							m.PackageActions.SavePython()
						} else {
							py.Commit()
						}
					}
				})
			}
			if len(m.PythonPreparing) > 0 {
				p := theme.Of(c)
				kit.Row(c, "preparing", i18n.T(c, "runtime_python_preparing"), "", func() {
					ui.Column(c.Key("packages")).Gap(4).AlignItems(ui.End).Children(func() {
						for _, preparation := range m.PythonPreparing {
							ui.Row(c.Key(preparation.Package)).Gap(8).MinWidth(0).Children(func() {
								kit.Busy(c)
								ui.Text(c, preparation.Package).FontSize(kit.RowFont).SingleLine().TextColor(p.MutedForeground)
								ui.Text(c, i18n.T(c, "python_"+preparation.Stage)).FontSize(kit.RowFont).SingleLine().TextColor(p.MutedForeground)
							})
						}
					})
				})
			}
		})
	})
}
