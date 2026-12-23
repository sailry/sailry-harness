package sidebar

import (
	"slices"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Only a new draft replaces the modal. Shell updates keep the inputs and
// their selection alive while the host choices and form layout are unchanged.
func (s *State) editorDialog(c *ui.Context) {
	ui.DynamicOn(func() uint64 { s.revision.Get(); return s.editorGeneration }, func(generation uint64) {
		e := &s.editor
		shown := ui.NewSignal(e.Open)
		ui.Watch(func() bool { s.revision.Get(); return e.Open }, func(open, _ bool) {
			if generation == s.editorGeneration {
				shown.Set(open)
			}
		})
		ui.Watch(shown.Get, func(open, _ bool) {
			if !open && generation == s.editorGeneration && e.Open {
				e.Open = false
				s.changed()
			}
		})
		kit.Dialog(c, shown, func(panel ui.Element) {
			titleKey := "project_add"
			if e.Project != nil {
				titleKey = "project_edit"
			}
			title := ui.NewMemo(func() string { return i18n.T(c, titleKey) })
			panel.Key("editor").Label(title.Get).Style(st.Width(560))
			ui.Dynamic(func() { kit.DialogHeader(c, title.Get()) })
			type layout struct {
				hosts                                           []kit.SelectOption
				offline, clone, local, pending, hidden, cloning bool
				host                                            string
			}
			fields := ui.NewMemoFunc(func() layout {
				s.revision.Get()
				hosts, offline, clone := s.editorOptions(c)
				local := e.Project == nil && !e.cloning() && slices.ContainsFunc(s.Data.Hosts, func(h viewmodel.Host) bool { return h.ID == e.host && h.Local })
				return layout{hosts, offline, clone, local, e.Pending, s.HideHosts, e.cloning(), e.host}
			}, func(a, b layout) bool {
				return a.offline == b.offline && a.clone == b.clone && a.local == b.local && a.pending == b.pending && a.hidden == b.hidden && a.cloning == b.cloning && a.host == b.host && slices.Equal(a.hosts, b.hosts)
			})
			name, path := ui.NewSignal(e.Name), ui.NewSignal(e.Path)
			// Typing does not publish a revision. A source switch can restore
			// the previous snapshot even though the input now differs from it.
			ui.WatchFunc(func() layout { s.revision.Get(); return fields.Get() }, func(_, _ layout) {
				name.Set(e.Name)
				path.Set(e.Path)
			}, nil)
			ui.Dynamic(func() {
				f := fields.Get()
				placeholder := func() st.Color { return theme.Of(c).HeadingInk() }
				frame := func(start, end float32) ui.Element {
					return ui.Row().Key("box").Style(st.Height(32), st.PaddingStart(start), st.PaddingEnd(end), st.Gap(4), st.BorderWidth(1), st.Align(st.Center), st.Dynamic(func() st.Attr {
						p := theme.Of(c)
						return st.Of(st.Radius(p.Radius), st.BorderColor(p.Input), st.FocusWithin(st.BorderColor(p.Ring)))
					}))
				}
				bind := func(target *string) *ui.Signal[string] {
					v := ui.NewSignal(*target)
					ui.Watch(v.Get, func(next, _ string) { *target = next })
					return v
				}
				kit.DialogBody(c).Key("body").Style(st.Grow(1), st.Shrink(1), st.Gap(12)).Children(func() {
					if f.clone {
						source := ui.NewSignal(e.Clone)
						ui.Watch(source.Get, func(next, _ int) {
							if next != e.Clone {
								e.Clone = next
								s.Refresh()
							}
						})
						kit.Segmented(c, "source", source, []string{i18n.T(c, "project_local"), i18n.T(c, "project_clone")}, kit.SegmentedProps{Block: true, Disabled: e.Pending})
					}
					kit.Field(c, "name", i18n.T(c, "project_name"), "", func() {
						frame(2, 8).Children(func() {
							kit.AppearancePicker(c, bind(&e.Icon), bind(&e.Color), e.Pending).Key("appearance")
							in := ui.TextInputBase(name).Placeholder(i18n.T(c, "project_name_placeholder")).OnChange(func() { e.Name = name.Peek() })
							in.Key("input").Label(i18n.T(c, "project_name")).Disabled(e.Pending).Style(st.Grow(1), st.FontSize(kit.RowFont), st.PlaceholderColor(placeholder))
						})
					})
					if !s.HideHosts {
						kit.Field(c, "host", i18n.T(c, "project_host"), "", func() {
							host := ui.NewSignal(e.host)
							ui.Watch(host.Get, func(next, _ string) {
								// Watch also runs when switching sources remounts the host field.
								if next == e.host {
									return
								}
								e.host = next
								e.Path, e.other = "", ""
								if e.Project == nil && !s.hostCanClone(next) {
									e.resetToLocal(false)
								}
								e.suggestName()
								s.Refresh()
							})
							kit.SelectField(c, "project-host", host, kit.SelectProps{Label: i18n.T(c, "project_host"), Options: f.hosts, Disabled: e.Project != nil || e.Pending}).Key("select").Style(st.Width(st.Fill))
						})
					}
					kit.Field(c, "visibility", i18n.T(c, "project_visibility"), "", func() {
						kit.Select(c, "project-visibility", i18n.T(c, "project_visibility"), bind(&e.Visibility), []string{i18n.T(c, "project_visibility_private"), i18n.T(c, "project_visibility_shared")}, e.Pending, []string{string(protocol.ProjectVisibilityPrivate), string(protocol.ProjectVisibilityShared)}).Key("select").Style(st.Width(st.Fill))
					})
					repo := ui.NewSignal(e.Repo)
					if e.cloning() {
						kit.Field(c, "repo", i18n.T(c, "project_repository"), "", func() {
							in := ui.TextInput(repo).Placeholder(i18n.T(c, "project_repository_placeholder")).OnChange(func() { e.Repo = repo.Peek(); e.suggestName(); name.Set(e.Name) })
							in.Key("input").Label(i18n.T(c, "project_repository")).Style(st.Width(st.Fill)).Disabled(e.Pending)
						})
						kit.Field(c, "branch", i18n.T(c, "project_branch"), "", func() {
							ui.TextInput(bind(&e.Branch)).Placeholder(i18n.T(c, "project_branch_placeholder")).Element.Key("input").Label(i18n.T(c, "project_branch")).Style(st.Width(st.Fill)).Disabled(e.Pending)
						})
					}
					label := i18n.T(c, "project_path")
					if e.cloning() {
						label = i18n.T(c, "project_destination")
					}
					kit.Field(c, "path", label, "", func() {
						if f.local {
							s.projectDirectoryCard(c, path, e.Pending || f.offline)
							return
						}
						frame(10, 2).Children(func() {
							in := ui.TextInputBase(path).Placeholder(i18n.T(c, "project_path_placeholder")).OnChange(func() { e.Path = path.Peek(); e.suggestName(); name.Set(e.Name) })
							in.Key("input").Label(label).Disabled(e.Pending).Style(st.Grow(1), st.FontSize(kit.RowFont), st.PlaceholderColor(placeholder))
							kit.IconButton(c, icons.FolderOpen, i18n.T(c, "directory_title"), 28, false).Key("browse").Disabled(e.Pending || f.offline).OnClick(func() { s.browse(c, false) })
						})
						if e.cloning() {
							ui.Show(func() bool { return CheckClone(name.Get(), repo.Get(), path.Get()) == "" }, func() {
								ui.Text(func() string { return Destination(path.Get(), name.Get()) }).Style(st.TextColor(func() st.Color { return theme.Of(c).Description() }), st.FontSize(kit.RowFont), st.LineHeight(1.4))
							})
						}
					})
				})
				kit.DialogFooter(c, func() {
					kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").OnClick(func() { shown.Set(false) })
					saveKey := "settings_save_preview"
					if e.cloning() {
						saveKey = "project_clone"
					} else if s.Actions != nil || kit.Demo(c) {
						saveKey = "settings_save"
					}
					kit.PrimaryBusy(c, i18n.T(c, saveKey), f.offline, e.Pending).Key("save").OnClick(func() { s.submit(c); s.changed() })
				})
			})
		})
	})
}

func (s *State) projectDirectoryCard(c *ui.Context, path *ui.Signal[string], disabled bool) {
	muted := func() st.Color { return theme.Of(c).MutedForeground }
	over := ui.NewSignal(false)
	card := ui.ButtonBase().Key("browse").Disabled(disabled).Style(st.Width(st.Fill), st.Height(76), st.Padding(12), st.Gap(8), st.Align(st.Center), st.Justify(st.Center), st.BorderWidth(1), st.BorderStyle(st.Dashed), st.Dynamic(func() st.Attr {
		p := theme.Of(c)
		return st.Of(st.Radius(p.RadiusLg), st.BorderColor(kit.DashedBorder(p)))
	}))
	if !disabled {
		card.Style(st.Cursor(st.CursorPointer), st.Dynamic(func() st.Attr {
			p := theme.Of(c)
			return st.Of(st.Hover(st.Background(p.Hover)), st.FocusWithin(st.BorderColor(p.Ring)), st.When(over.Get(), st.Background(p.Hover), st.BorderColor(p.Ring)))
		})).OnClick(func() { s.browse(c, false) }).OnFileDragOver(over.Set).OnFileDrop(func(paths []string) {
			over.Set(false)
			if !singleLocalDirectory(paths) {
				kit.Toast(c, kit.Failed, i18n.T(c, "project_path_invalid_drop"))
				return
			}
			s.editor.selectDirectory(paths[0])
			s.Refresh()
		})
	}
	label := func() string {
		if path.Get() != "" {
			return i18n.T(c, "project_path_change")
		}
		return i18n.T(c, "directory_title")
	}
	card.Label(label).Description(path.Get).Children(func() {
		ui.Icon(icons.FolderOpen).Style(st.FontSize(20), st.TextColor(muted), st.Shrink(0))
		ui.Show(func() bool { return path.Get() != "" && !over.Get() }, func() {
			ui.Text(path.Get).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Ellipsis("…"), st.Grow(1), st.Shrink(1), st.MinWidth(0))
		})
		ui.Text(func() string {
			if over.Get() {
				return i18n.T(c, "project_path_release")
			}
			if path.Get() != "" {
				return label()
			}
			return i18n.T(c, "project_path_drop")
		}).Style(st.FontSize(kit.RowFont), st.TextColor(muted))
	})
	ui.DynamicOn(path.Get, func(value string) {
		if value != "" {
			kit.Tooltip(c, card, value)
		}
	})
}
