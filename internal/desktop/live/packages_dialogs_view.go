package live

import (
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (r *Runtime) packageDialogs(c *ui.Context) {
	r.skillSelectionDialog(c)
	r.pluginArchiveDialog(c)
	// Settings owns the configuration while its page is visible.
	ui.DynamicOn(func() *settings.Model {
		r.App.Observe()
		if r.App.Page == shell.SettingsPage {
			return nil
		}
		return r.App.Settings.Model
	}, func(m *settings.Model) {
		if m != nil {
			settings.PackageConfigurationDialog(c, m)
		}
	})
}

func (r *Runtime) skillSelectionDialog(c *ui.Context) {
	current := func() *settings.SkillSelection {
		r.App.Observe()
		a := r.App.Settings.PackageActions
		if a == nil || a.Selection == nil || !a.Selection.Open {
			return nil
		}
		return a.Selection
	}
	ui.DynamicOn(current, func(s *settings.SkillSelection) {
		if s == nil {
			return
		}
		open := ui.NewSignal(true)
		ui.Watch(open.Get, func(shown, was bool) {
			if shown || !was || current() != s {
				return
			}
			if s.Pending {
				open.Set(true)
				return
			}
			s.Open = false
			if cancel := s.Cancel; cancel != nil {
				s.Cancel = nil
				cancel()
			}
			r.App.Notify()
		})
		kit.Dialog(c, open, func(panel ui.Element) {
			title := i18n.T(c, "skills_install")
			panel.Key("skill-selection").Label(title).Style(style.Width(640))
			kit.DialogHeader(c, title)
			query := ui.NewSignal(s.Query)
			all := ui.NewSignal(ui.CheckOff)
			empty := ui.NewSignal(false)
			pending := ui.NewSignal(s.Pending)
			count := ui.NewSignal(0)
			ui.WatchFunc(current, func(active, _ *settings.SkillSelection) {
				if active != s {
					return
				}
				query.Set(s.Query)
				pending.Set(s.Pending)
				visible, state := matchingSkills(s)
				all.Set(state)
				empty.Set(len(visible) == 0)
				n := 0
				for _, candidate := range s.Candidates {
					if candidate.Selected {
						n++
					}
				}
				count.Set(n)
			}, nil)
			ui.Row().Key("filter").Style(style.Width(style.Fill), style.Gap(16), style.Align(style.Center)).Children(func() {
				label := i18n.T(c, "search")
				ui.TextInput(query).Key("search").Label(label).Placeholder(label).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).OnChange(func() {
					s.Query = query.Peek()
					r.App.Notify()
				})
				ui.CheckboxState(all, i18n.T(c, "menu_select_all")).Key("all").Disabled(func() bool { return pending.Get() || empty.Get() }).OnChange(func() {
					if s.Pending {
						return
					}
					visible, _ := matchingSkills(s)
					for _, i := range visible {
						s.Candidates[i].Selected = all.Peek() == ui.CheckOn
					}
					r.App.Notify()
				})
			})
			kit.DialogBody(c).Key("candidates").Style(style.MaxHeight(func() float32 { return min(460, max(88, c.Size().Get().Height*.85-210)) }), style.Shrink(1), style.Gap(2)).Children(func() {
				ui.DynamicOn(query.Get, func(string) {
					visible, _ := matchingSkills(s)
					if len(visible) == 0 {
						ui.Text(i18n.T(c, "skills_no_matches")).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
					}
					for _, i := range visible {
						r.skillChoice(c, i, &s.Candidates[i], pending)
					}
				})
			})
			kit.DialogFooter(c, func() {
				ui.Text(i18n.T(c, "model_library_selected")).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
				ui.DynamicOn(count.Get, func(n int) { kit.Tag(c, strconv.Itoa(n)) })
				ui.Spacer()
				kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").Disabled(pending.Get).OnClick(func() { open.Set(false) })
				ui.DynamicOn(pending.Get, func(busy bool) {
					kit.PrimaryBusy(c, i18n.T(c, "plugins_install"), false, busy).Key("install").Disabled(func() bool { return busy || count.Get() == 0 }).OnClick(func() {
						indices := selectedSkills(s)
						if !open.Peek() || current() != s || s.Pending || len(indices) == 0 || s.Install == nil {
							return
						}
						s.Pending = true
						r.App.Notify()
						s.Install(indices, func(ok bool) {
							s.Pending = false
							if ok {
								s.Open, s.Cancel = false, nil
							}
							r.App.Notify()
						})
					})
				})
			})
		})
	})
}

func (r *Runtime) skillChoice(c *ui.Context, i int, candidate *settings.SkillCandidate, pending *ui.Signal[bool]) {
	selected := ui.NewSignal(candidate.Selected)
	expanded := ui.NewSignal(candidate.Expanded)
	ui.Watch(func() bool { r.App.Observe(); return candidate.Selected }, func(v, _ bool) { selected.Set(v) })
	ui.Watch(func() bool { r.App.Observe(); return candidate.Expanded }, func(v, _ bool) { expanded.Set(v) })
	ui.Column().Key(i).Style(style.Width(style.Fill), style.Padding(4, 0)).Children(func() {
		ui.Row().Key("row").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Checkbox(selected, "").Key("selected").Label(candidate.Name).Disabled(pending.Get).Style(style.Shrink(0)).OnChange(func() {
				candidate.Selected = selected.Peek()
				r.App.Notify()
			})
			name := ui.Text(candidate.Name).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).PopoverForeground }), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0)).OnClick(func() {
				if !pending.Peek() {
					candidate.Selected = !candidate.Selected
					r.App.Notify()
				}
			})
			kit.Tooltip(c, name, candidate.Name)
			if candidate.Description != "" {
				ui.DynamicOn(expanded.Get, func(show bool) {
					icon, label := icons.ChevronRight, "message_expand"
					if show {
						icon, label = icons.ChevronDown, "message_collapse"
					}
					kit.IconButton(c, icon, i18n.T(c, label)+" "+candidate.Name, 32, false).Key("details").OnClick(func() {
						candidate.Expanded = !candidate.Expanded
						r.App.Notify()
					})
				})
			}
		})
		ui.Show(expanded.Get, func() {
			ui.Text(candidate.Description).Style(style.FontSize(kit.RowFont), style.LineHeight(1.45), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }), style.Width(style.Fill), style.Padding(2, 32, 8, 24))
		})
	})
}
