package live

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func selectedSkills(selection *settings.SkillSelection) []int {
	var indices []int
	for i, candidate := range selection.Candidates {
		if candidate.Selected {
			indices = append(indices, i)
		}
	}
	return indices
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
