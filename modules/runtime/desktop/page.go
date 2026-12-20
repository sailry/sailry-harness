package desktop

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func Page() settings.NativePage {
	// Follow publishes ordinary model fields. Only mounted rows subscribe, and
	// each reads its own window's model, never another target's draft.
	updates := ui.NewSignal(struct{}{})
	return settings.NativePage{
		Section: settings.Runtime, Group: "settings_group_tools", Icon: icons.Cpu, Order: 600,
		BindWindow: settings.BindWindow(func(host runtimeSettingsHost) settings.WindowBinding {
			binding := host.BindRuntimeSettings()
			if blocked := binding.Blocked; blocked != nil {
				binding.Blocked = func(status string) { blocked(status); updates.Notify() }
			}
			if mount := binding.Mount; mount != nil {
				binding.Mount = func(target settings.PageTarget) settings.PageBinding {
					page := mount(target)
					follow := page.Follow
					page.Follow = func() {
						if follow != nil {
							follow()
						}
						updates.Notify()
					}
					return page
				}
			}
			return binding
		}),
		Render: func(c *ui.Context, state *settings.State) {
			m := state.Model
			kit.Group(c, "python", i18n.T(c, "runtime_python"), "", nil, func() {
				pythonStatus := ui.NewMemo(func() string { updates.Get(); return m.PythonStatus })
				ui.Dynamic(func() {
					status := pythonStatus.Get()
					if status != "" {
						kit.Result(c, kit.ResultProps{Title: i18n.T(c, status), Card: true})
						return
					}
					kit.Card(c, func() {
						kit.LeadTagRow(c, "version", nil, i18n.T(c, "runtime_python_version"), []string{i18n.T(c, "runtime_python_bundled")}, "", func() {
							ui.Text(func() string { updates.Get(); return m.PythonVersion }).Style(style.FontSize(kit.RowFont))
						})
						options := ui.NewMemoFunc(func() []string {
							updates.Get()
							return slices.Clone(m.Indexes)
						}, slices.Equal[[]string])
						preparing := ui.NewMemoFunc(func() []settings.PythonPreparation {
							updates.Get()
							return slices.Clone(m.PythonPreparing)
						}, slices.Equal[[]settings.PythonPreparation])
						ui.Dynamic(func() {
							labels := slices.Clone(options.Get())
							if len(labels) == 0 {
								return
							}
							labels[len(labels)-1] = i18n.T(c, "runtime_python_custom")
							pythonIndex(c, m, labels, updates)
							ui.Dynamic(func() {
								if items := preparing.Get(); len(items) > 0 {
									pythonPreparations(c, items)
								}
							})
						})
					})
				})
			})
		},
	}
}

func pythonIndex(c *ui.Context, m *settings.Model, options []string, updates *ui.Signal[struct{}]) {
	py := &m.Python
	save := func() {
		if m.PackageActions != nil && m.PackageActions.SavePython != nil {
			m.PackageActions.SavePython()
		} else {
			py.Commit()
		}
		updates.Notify()
	}
	type choice struct {
		index   int
		pending bool
	}
	selection := ui.NewMemo(func() choice { updates.Get(); return choice{py.Draft.Index, py.Pending} })
	ui.Dynamic(func() {
		current := selection.Get()
		title := i18n.T(c, "runtime_python_index")
		kit.WideRow(c, "index", title, "", func() {
			settings.Pick(c, "select", title, &py.Draft.Index, options, current.pending).Style(style.Width(style.Fill), style.MinWidth(0)).OnChange(func() {
				if py.Draft.Index == len(options)-1 {
					updates.Notify()
					return
				}
				save()
			})
		})
		if current.index != len(options)-1 {
			return
		}
		label := i18n.T(c, "runtime_python_custom_url")
		kit.WideRow(c, "custom", label, "", func() {
			url := ui.NewSignal(py.Draft.Custom)
			ui.Watch(func() string { updates.Get(); return py.Draft.Custom }, func(value, _ string) { url.Set(value) })
			ui.TextInput(url).OnChange(func() { py.Draft.Custom = url.Peek() }).OnSubmit(save).Key("input").Label(label).Placeholder("https://").Disabled(current.pending).Style(style.Width(style.Fill))
		})
	})
}

func pythonPreparations(c *ui.Context, items []settings.PythonPreparation) {
	kit.Row(c, "preparing", i18n.T(c, "runtime_python_preparing"), "", func() {
		ui.Column().Key("packages").Style(style.Gap(4), style.Align(style.End)).Children(func() {
			for _, item := range items {
				ui.Row().Key(item.Package).Style(style.Gap(8), style.MinWidth(0)).Children(func() {
					kit.Busy(c)
					for _, text := range []string{item.Package, i18n.T(c, "python_"+item.Stage)} {
						ui.Text(text).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
					}
				})
			}
		})
	})
}
