//go:build !mygo1

package sidebar

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// editorDialog is the project editor: on a new project a Local | Clone
// switch, then the name behind its appearance, the host, the repository and
// branch of a clone, and the folder with the host's directory picker. The
// preview saves in memory only.
func (s *State) editorDialog(c *ui.Context) {
	e := &s.editor
	if !e.Open {
		return
	}
	p := theme.Of(c)
	hosts, offline, canClone := s.editorOptions(c)
	title := i18n.T(c, "project_add")
	if e.Project != nil {
		title = i18n.T(c, "project_edit")
	}
	kit.Dialog(c.Key("editor"), &e.Open, func() {
		kit.DialogHeader(c, title)
		kit.DialogBody(c.Key("body")).Grow(1).Shrink(1).Gap(12).Children(func() {
			if canClone {
				kit.Segmented(c, "source", &e.Clone, []string{i18n.T(c, "project_local"), i18n.T(c, "project_clone")},
					kit.SegmentedProps{Block: true, Disabled: e.Pending})
			}
			kit.Field(c, "name", i18n.T(c, "project_name"), "", func() {
				// The appearance is the field's leading control, inside its frame.
				box := ui.Row(c.Key("box")).Height(32).PaddingStart(2).PaddingEnd(8).Gap(4).Radius(p.Radius).Border(1, p.Input).AlignItems(ui.Center)
				if box.FocusWithin() {
					box.Border(1, p.Ring)
				}
				box.Children(func() {
					kit.AppearancePicker(c.Key("appearance"), &e.Icon, &e.Color, e.Pending)
					ui.TextInputBase(c.Key("input"), &e.Name).Grow(1).FontSize(14).Placeholder(i18n.T(c, "project_name_placeholder")).
						PlaceholderColor(p.HeadingInk()).Label(i18n.T(c, "project_name")).Disabled(e.Pending)
				})
			})
			if !s.HideHosts {
				kit.Field(c, "host", i18n.T(c, "project_host"), "", func() {
					before := e.host
					b, _ := kit.SelectField(c.Key("select"), "project-host", &e.host, kit.SelectProps{Label: i18n.T(c, "project_host"), Options: hosts, Disabled: e.Project != nil || e.Pending})
					b.FillWidth()
					if e.host != before {
						// A path belongs to the host it was chosen on.
						e.Path, e.other = "", ""
						if e.Project == nil && !s.hostCanClone(e.host) {
							e.resetToLocal(false)
						}
						e.suggestName()
					}
				})
			}
			kit.Field(c, "visibility", i18n.T(c, "project_visibility"), "", func() {
				b, _ := kit.Select(c.Key("select"), "project-visibility", i18n.T(c, "project_visibility"), &e.Visibility,
					[]string{i18n.T(c, "project_visibility_private"), i18n.T(c, "project_visibility_shared")}, e.Pending,
					[]string{string(protocol.ProjectVisibilityPrivate), string(protocol.ProjectVisibilityShared)})
				b.FillWidth()
			})
			if e.cloning() {
				kit.Field(c, "repo", i18n.T(c, "project_repository"), "", func() {
					ui.TextInput(c.Key("input"), &e.Repo).Placeholder(i18n.T(c, "project_repository_placeholder")).Label(i18n.T(c, "project_repository")).FillWidth().Disabled(e.Pending)
				})
				kit.Field(c, "branch", i18n.T(c, "project_branch"), "", func() {
					ui.TextInput(c.Key("input"), &e.Branch).Placeholder(i18n.T(c, "project_branch_placeholder")).Label(i18n.T(c, "project_branch")).FillWidth().Disabled(e.Pending)
				})
			}
			label := i18n.T(c, "project_path")
			hint := ""
			if e.cloning() {
				label = i18n.T(c, "project_destination")
				if CheckClone(e.Name, e.Repo, e.Path) == "" {
					hint = Destination(e.Path, e.Name)
				}
			}
			kit.Field(c, "path", label, hint, func() {
				// Only a new project on this device can use a path from the OS.
				if e.Project == nil && !e.cloning() {
					for _, h := range s.Data.Hosts {
						if h.ID == e.host && h.Local {
							s.projectDirectoryCard(c, e.Pending || offline)
							return
						}
					}
				}
				// Browse is the field's trailing control, inside its frame, as
				// the appearance is the name's leading one.
				box := ui.Row(c.Key("box")).Height(32).PaddingStart(10).PaddingEnd(2).Gap(4).Radius(p.Radius).Border(1, p.Input).AlignItems(ui.Center)
				if box.FocusWithin() {
					box.Border(1, p.Ring)
				}
				box.Children(func() {
					ui.TextInputBase(c.Key("input"), &e.Path).Grow(1).FontSize(14).Placeholder(i18n.T(c, "project_path_placeholder")).
						PlaceholderColor(p.HeadingInk()).Label(label).Disabled(e.Pending)
					// The demo browses the sample catalog, as the preview does.
					kit.IconButton(c.Key("browse"), icons.FolderOpen, i18n.T(c, "directory_title"), 28, false).
						Disabled(e.Pending || offline).OnClick(func() { s.browse(c, false) })
				})
			})
		})
		kit.DialogFooter(c, func() {
			kit.Secondary(c.Key("cancel"), i18n.T(c, "settings_cancel")).OnClick(func() { e.Open = false })
			saveKey := "settings_save_preview"
			switch {
			case e.cloning():
				saveKey = "project_clone"
			case s.Actions != nil || kit.Demo(c):
				saveKey = "settings_save"
			}
			save := i18n.T(c, saveKey)
			kit.PrimaryBusy(c.Key("save"), save, offline, e.Pending).OnClick(func() { s.submit(c) })
		})
	}).Width(560).Label(title)
}

func (s *State) projectDirectoryCard(c *ui.Context, disabled bool) {
	e, p := &s.editor, theme.Of(c)
	card := ui.ButtonBase(c.Key("browse")).FillWidth().Height(76).Padding(12).Gap(8).Center().
		Radius(p.RadiusLg).Border(1, kit.DashedBorder(p)).BorderStyle(ui.BorderDashed).Disabled(disabled)
	over := !disabled && card.FileDragOver()
	if !disabled {
		card.Cursor(ui.CursorPointer).OnClick(func() { s.browse(c, false) })
		if card.Hovered() || over {
			card.Background(p.Hover)
		}
		if card.FocusWithin() || over {
			card.Border(1, p.Ring)
		}
		if paths := card.DroppedFiles(); len(paths) > 0 {
			if !singleLocalDirectory(paths) {
				kit.Toast(c, kit.Failed, i18n.T(c, "project_path_invalid_drop"))
			} else {
				e.selectDirectory(paths[0])
			}
		}
	}
	label, prompt := i18n.T(c, "directory_title"), i18n.T(c, "project_path_drop")
	if e.Path != "" {
		label = i18n.T(c, "project_path_change")
		prompt = label
		card.Description(e.Path)
		kit.Tooltip(c, card, e.Path)
	}
	if over {
		prompt = i18n.T(c, "project_path_release")
	}
	card.Label(label).Children(func() {
		ui.Icon(c, icons.FolderOpen).FontSize(20).TextColor(p.MutedForeground).Shrink(0)
		if e.Path != "" && !over {
			ui.Text(c, e.Path).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
		}
		ui.Text(c, prompt).FontSize(kit.RowFont).TextColor(p.MutedForeground)
	})
}

// The immediate-mode view reads current state on every frame.
func (*State) Refresh()     {}
func (*State) trackEditor() {}
