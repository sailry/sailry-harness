package live

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) packageDialogs(c *ui.Context) {
	r.skillSelectionDialog(c)
	r.pluginArchiveDialog(c)
	// Settings pages draw a package's configuration themselves.
	if r.App.Page != shell.SettingsPage {
		settings.PackageConfigurationDialog(c, r.App.Settings.Model)
	}
}

func (r *Runtime) skillSelectionDialog(c *ui.Context) {
	actions := r.App.Settings.PackageActions
	if actions == nil || actions.Selection == nil || !actions.Selection.Open {
		return
	}
	selection := actions.Selection
	title := i18n.T(c, "skills_install")
	width, height := c.Size()
	kit.Dialog(c.Key("skill-selection"), &selection.Open, func() {
		kit.DialogHeader(c, title)
		var visible []int
		ui.Row(c.Key("filter")).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
			label := i18n.T(c, "search")
			ui.TextInput(c.Key("search"), &selection.Query).Label(label).Placeholder(label).Grow(1).Shrink(1).MinWidth(0)
			rows, state := matchingSkills(selection)
			visible = rows
			if ui.CheckboxState(c.Key("all"), &state, i18n.T(c, "menu_select_all")).Disabled(selection.Pending || len(visible) == 0).Changed() {
				for _, i := range visible {
					selection.Candidates[i].Selected = state == ui.CheckOn
				}
			}
		})

		kit.DialogBody(c.Key("candidates")).MaxHeight(min(460, max(88, height*0.85-210))).Gap(2).Children(func() {
			if len(visible) == 0 {
				ui.Text(c, i18n.T(c, "skills_no_matches")).FontSize(kit.RowFont).TextColor(theme.Of(c).MutedForeground)
			}
			for _, i := range visible {
				skillChoice(c.Key(i), &selection.Candidates[i], selection.Pending)
			}
		})
		kit.DialogFooter(c, func() {
			var indices []int
			for index, candidate := range selection.Candidates {
				if candidate.Selected {
					indices = append(indices, index)
				}
			}
			ui.Text(c, i18n.T(c, "model_library_selected")).FontSize(kit.RowFont).TextColor(theme.Of(c).MutedForeground)
			kit.Tag(c, strconv.Itoa(len(indices)))
			ui.Spacer(c)
			kit.Secondary(c.Key("cancel"), i18n.T(c, "settings_cancel")).Disabled(selection.Pending).OnClick(func() { selection.Open = false })
			kit.PrimaryBusy(c.Key("install"), i18n.T(c, "plugins_install"), len(indices) == 0, selection.Pending).OnClick(func() {
				selection.Pending = true
				selection.Install(indices, func(ok bool) {
					selection.Pending = false
					if ok {
						selection.Open = false
					}
				})
			})
		})
	}).Width(min(640, width-48)).Label(title)
	if !selection.Open && !selection.Pending && selection.Cancel != nil {
		selection.Cancel()
		selection.Cancel = nil
	}
}

// Keep source indices stable when filtering, including hidden selections.
func matchingSkills(selection *settings.SkillSelection) ([]int, ui.CheckState) {
	query := strings.ToLower(strings.TrimSpace(selection.Query))
	var visible []int
	selected := 0
	for i, candidate := range selection.Candidates {
		if query != "" && !strings.Contains(strings.ToLower(candidate.Name), query) && !strings.Contains(strings.ToLower(candidate.Slug), query) && !strings.Contains(strings.ToLower(candidate.Description), query) {
			continue
		}
		visible = append(visible, i)
		if candidate.Selected {
			selected++
		}
	}
	state := ui.CheckOff
	if selected > 0 {
		state = ui.CheckMixed
		if selected == len(visible) {
			state = ui.CheckOn
		}
	}
	return visible, state
}

func skillChoice(c *ui.Context, candidate *settings.SkillCandidate, pending bool) {
	p := theme.Of(c)
	ui.Column(c).FillWidth().Padding(4, 0).Children(func() {
		ui.Row(c.Key("row")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Checkbox(c.Key("selected"), &candidate.Selected, "").Label(candidate.Name).Disabled(pending).Shrink(0)
			ui.Text(c, candidate.Name).FontSize(kit.RowFont).TextColor(p.PopoverForeground).SingleLine().Ellipsis("…").Tooltip(candidate.Name).Grow(1).Shrink(1).MinWidth(0).OnClick(func() {
				if !pending {
					candidate.Selected = !candidate.Selected
				}
			})
			if candidate.Description != "" {
				icon, label := icons.ChevronRight, "message_expand"
				if candidate.Expanded {
					icon, label = icons.ChevronDown, "message_collapse"
				}
				kit.IconButton(c.Key("details"), icon, i18n.T(c, label)+" "+candidate.Name, 32, false).OnClick(func() { candidate.Expanded = !candidate.Expanded })
			}
		})
		if candidate.Expanded {
			ui.Text(c, candidate.Description).FontSize(kit.RowFont).LineHeight(1.45).TextColor(p.MutedForeground).FillWidth().Padding(2, 32, 8, 24)
		}
	})
}

func (r *Runtime) pluginReferences() []composer.Reference {
	if r.packages == nil {
		r.packages = newPackageState()
	}
	var rows []composer.Reference
	for _, summary := range r.snapshot().Plugins {
		if !summary.Enabled || summary.Compatibility.Kind != "compatible" {
			continue
		}
		if info, exists := r.packages.infos[summary.Name]; exists {
			if info.Extension == nil || info.Extension.Scope == protocol.PluginScopeDesktop {
				continue
			}
			view := packageView(info, r.packageLocale())
			rows = append(rows, composer.Reference{ID: summary.Name, Kind: composer.Plugin, Label: view.Name, Description: view.Description, Group: "reference_group_plugins", Icon: icons.Puzzle})
		} else if !r.packages.reads[summary.Name] && r.packages.failures[summary.Name] != packageVersion(summary) {
			r.readPackage(summary.Name, packageVersion(summary), nil)
		}
	}
	return rows
}
