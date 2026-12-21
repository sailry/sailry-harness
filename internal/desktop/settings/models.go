package settings

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ModelList binds the Installed and Available tabs to a module's model list.
type ModelList struct {
	Kind, Title, FallbackName string
	Models                    []preview.LocalModel
	Selected, Tab             *int
	Query                     *string
}

func ModelLibraryList(c *ui.Context, m *Model, list ModelList) {
	kit.Group(c, "models", "", "", nil, func() {
		ui.DynamicOn(func() int { m.observe(); return *list.Tab }, func(int) {
			libraryBar(c, m, list.Kind, list.Title, list.Tab, list.Query)
		})
		ui.Dynamic(func() {
			m.observe()
			q := strings.ToLower(strings.TrimSpace(*list.Query))
			var shown []int
			repos := map[string]bool{}
			for i, x := range list.Models {
				installed := x.Status == preview.ModelInstalled
				if !installed {
					repos[x.Repo] = true
				}
				if *list.Tab == 0 && installed || *list.Tab == 1 && !installed && (q == "" || strings.Contains(strings.ToLower(x.Name+" "+x.Repo), q)) {
					shown = append(shown, i)
				}
			}
			rows := func() {
				for _, i := range shown {
					x := &list.Models[i]
					name := x.Name
					if x.ID == "" {
						name = list.FallbackName
					}
					modelRow(c, m, list.Kind, x, name, i == *list.Selected, false, func() { *list.Selected = i }, func() { m.info = &modelInfo{name, list.Kind, *x} })
				}
			}
			if *list.Tab == 1 {
				if len(shown) > 0 {
					kit.Card(c, rows)
				}
				hubModels(c, m, repos)
				return
			}
			if len(shown) == 0 {
				kit.Result(c, kit.ResultProps{Icon: icons.Cpu, Title: i18n.T(c, "local_models_empty"), Card: true})
				return
			}
			kit.Card(c, rows)
		})
	})
	ui.Dynamic(func() { m.observe(); m.followModel(list.Models); modelDetails(c, m) })
}

// LocalModelLibrary renders the current model settings and their Installed and
// Available tabs. Knowledge (Embedding) has no switch: enable is "" and its
// first choice, none, turns it to keywords only.
//
// Its switch, picker and rows save through ModelActions. A model the host no
// longer has stays the picker's choice until the user changes it.
func LocalModelLibrary(c *ui.Context, m *Model, lm *LocalModels, title, label, enable, none string) {
	ui.DynamicOn(func() string { m.observe(); return m.LocalModelsStatus }, func(status string) {
		if status != "" {
			settingsTargetStatus(c, m.LocalModelsStatus)
			return
		}
		ui.Dynamic(func() {
			m.observe()
			installed := lm.Installed()
			locked := lm.Enabled.Pending
			decision := lm.Kind == ModelsDecision
			save := func() {
				if m.Live && m.ModelActions != nil {
					m.ModelActions.Save(lm.Kind)
				}
			}
			kit.Group(c, "controls", i18n.T(c, title), "", nil, func() {
				kit.Card(c, func() {
					if enable != "" {
						Switch(c, "enabled", i18n.T(c, enable), "", &lm.Enabled.Draft, locked).OnChange(func() { save(); m.Refresh() })
					}
					// The model select names a model by its place among the
					// installed ones, which is what lm.Model holds: -1 for none,
					// and the place after the last for the one that is Missing.
					models := make([]kit.ModelOption, len(installed))
					for i, x := range installed {
						models[i] = kit.ModelOption{ID: strconv.Itoa(i), Name: x.Name}
					}
					chosen := ""
					if lm.Model >= 0 {
						chosen = strconv.Itoa(lm.Model)
					}
					t := i18n.T(c, label)
					kit.WideRow(c, "model", t, "", func() {
						kit.ModelSelect(c, kit.ModelSelectProps{Placement: "local-model", Label: t, None: i18n.T(c, none), Models: models, Model: chosen,
							Stored: lm.Missing, Disabled: locked || !decision && !lm.Enabled.Draft,
							OnChange: func(id, _ string) {
								if lm.Model = -1; id != "" {
									lm.Model, _ = strconv.Atoi(id)
								}
								save()
								m.Refresh()
							}}).Key("select").Style(style.Width(style.Fill), style.MinWidth(0))
					})
					if lm.Unavailable && !decision {
						kit.Row(c, "status", i18n.T(c, "local_models_status"), "", func() {
							kit.Badge(c, i18n.T(c, "local_models_unavailable"), kit.Neutral)
						})
					}
				})
			})
		})
		ui.Column().Key("library").Style(style.Gap(16)).Children(func() {
			ui.DynamicOn(func() int { m.observe(); return lm.Tab }, func(int) {
				libraryBar(c, m, lm.Kind, i18n.T(c, title), &lm.Tab, &lm.Query)
			})
			ui.Dynamic(func() {
				m.observe()
				locked := lm.Enabled.Pending
				installed := lm.Installed()
				if lm.Tab == 1 {
					// The result list may update before the toolbar on a tab change.
					// Establish the kind before starting the first page's load.
					m.showLibrary(lm.Kind, lm.Query)
					// Available: the recommended models the query matches, then
					// the hub's others.
					var list []preview.LocalModel
					repos := map[string]bool{}
					q := strings.ToLower(strings.TrimSpace(lm.Query))
					for _, x := range lm.Catalog {
						repos[x.Repo] = true
						if q == "" || strings.Contains(strings.ToLower(x.Name+" "+x.Repo), q) {
							list = append(list, x)
						}
					}
					if len(list) > 0 {
						kit.Card(c, func() {
							for i := range list {
								x := list[i]
								modelRow(c, m, lm.Kind, &x, x.Name, false, locked, func() {}, func() { m.info = &modelInfo{x.Name, lm.Kind, x} })
							}
						})
					}
					hubModels(c, m, repos)
					return
				}
				if len(installed) == 0 {
					kit.Result(c, kit.ResultProps{Icon: icons.Cpu, Title: i18n.T(c, "local_models_empty"), Card: true})
					return
				}
				kit.Card(c, func() {
					for i := range installed {
						x := installed[i]
						modelRow(c, m, lm.Kind, &x, x.Name, i == lm.Model, locked, func() { lm.Model = i }, func() { m.info = &modelInfo{x.Name, lm.Kind, x} })
					}
				})
			})
		})
		ui.Dynamic(func() { m.observe(); m.followModel(lm.Models); modelDetails(c, m) })
	})
}

// modelRow is a managed model: its name and repository, its details, the
// install or the download's progress and cancel, and choosing it. Installing
// and canceling download models, which the preview does not: a live row
// asks its host through ModelActions, and chooses through them too, where
// the preview's choose changes the page in memory.
func modelRow(c *ui.Context, m *Model, kind string, x *preview.LocalModel, name string, selected, locked bool, choose, show func()) {
	key := x.ID
	if key == "" {
		key = "default"
	}
	kit.Entry(c, key, func() {
		ui.Text(name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"))
	}, nil, func() {
		kit.Action(c, icons.Info, i18n.T(c, "knowledge_model_details"), false).Key("details").OnClick(func() { show(); m.Refresh() })
		switch x.Status {
		case preview.ModelMissing:
			kit.Action(c, icons.Download, i18n.T(c, "knowledge_install"), false).Key("install").OnClick(func() {
				m.RunModelAction(c, func(a *ModelActions) { a.Install(kind, x.ID) })
			})
		case preview.ModelDownloading:
			ui.Textf("%.0f%%", x.Percent).Style(style.FontSize(kit.RowFont), style.Width(40), style.TextAlign(style.End), style.TextColor(theme.Of(c).MutedForeground))
			kit.Action(c, icons.CircleX, i18n.T(c, "settings_cancel"), false).Key("cancel").OnClick(func() {
				m.RunModelAction(c, func(a *ModelActions) { a.Cancel(kind, x.ID) })
			})
		}
		if x.Status == preview.ModelInstalled {
			label := "model_library_select"
			if selected {
				label = "model_library_selected"
			}
			kit.Action(c, icons.Check, i18n.T(c, label), selected || locked).Key("select").OnClick(func() {
				if !m.Live {
					choose()
					m.Refresh()
				} else if m.ModelActions != nil {
					m.ModelActions.Select(kind, x.ID)
				}
			})
		}
	})
}

// formatModelVersion shortens 40-char hexadecimal commit SHAs to 8 chars so
// version rows stay readable and never overflow the details dialog.
func formatModelVersion(v string) string {
	v = strings.TrimSpace(v)
	if len(v) == 40 && isHexLowerOrUpper(v) {
		return v[:8]
	}
	return v
}

func isHexLowerOrUpper(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// modelInfo is the model whose details show, of a page's kind.
type modelInfo struct {
	name, kind string
	model      preview.LocalModel
}

// modelDetails is the details dialog of a managed model: its state, source,
// version, license and size, with its download's progress, over Close and
// what its state allows: Cancel for a download, Update for an installed
// model that can be removed, and Delete, which asks first.
func modelDetails(c *ui.Context, m *Model) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	if d := m.info; d != nil {
		x := &d.model
		open := true
		status := map[preview.ModelStatus]string{preview.ModelMissing: "knowledge_missing",
			preview.ModelDownloading: "knowledge_downloading", preview.ModelInstalled: "knowledge_installed"}[x.Status]
		kit.Dialog(c, bind(&open, func() { m.info = nil; m.Refresh() }), func(panel ui.Element) {
			panel.Key("model-details").Style(style.Width(func() float32 { return DialogWidth(c, 480) })).Label(t("knowledge_model_details"))
			kit.DialogHeader(c, d.name)
			var rows [][2]string
			for _, row := range [][2]string{{t("local_models_status"), t(status)}, {t("model_library_source"), x.Repo},
				{t("model_library_version"), formatModelVersion(x.Version)}, {t("settings_license"), x.License}, {t("knowledge_model_size"), x.Size}} {
				if row[1] != "" {
					rows = append(rows, row)
				}
			}
			facts(c, rows)
			if x.Status == preview.ModelDownloading {
				ui.Row().Key("progress").Style(style.Gap(12), style.Align(style.Center)).Children(func() {
					ui.ProgressBar(x.Percent/100).Style(style.Grow(1), style.Height(4))
					ui.Textf("%.0f%%", x.Percent).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
				})
			}
			kit.DialogFooter(c, func() {
				kit.Secondary(c, t("close")).Key("close").OnClick(func() { m.info = nil; m.Refresh() })
				switch {
				case x.Status == preview.ModelDownloading:
					kit.Secondary(c, t("settings_cancel")).Key("cancel").OnClick(func() {
						m.RunModelAction(c, func(a *ModelActions) { a.Cancel(d.kind, x.ID) })
					})
				case x.Removable && x.Status == preview.ModelInstalled:
					kit.Secondary(c, t("settings_update")).Key("update").OnClick(func() {
						m.RunModelAction(c, func(a *ModelActions) { a.Update(d.kind, x.ID) })
					})
				}
				if x.Removable && x.Status != preview.ModelDownloading {
					kit.Danger(c, t("knowledge_delete")).Key("delete").OnClick(func() { m.dropping, m.info = d, nil; m.Refresh() })
				}
			})
		})
	}
	if d := m.dropping; d != nil {
		open := true
		// Only an embedding model's removal changes collections; the others
		// name the model, as the reference's prompt does.
		title, consequence := t("knowledge_delete"), d.name
		if d.kind == ModelsEmbedding {
			title, consequence = t("knowledge_delete"), t("knowledge_delete_model_effect", "name", d.name)
		}
		Confirm(c, "model-delete", &open, title, consequence, t("knowledge_delete"), func(yes bool) {
			defer m.Refresh()
			m.dropping = nil
			if !yes {
				return
			}
			m.RunModelAction(c, func(a *ModelActions) { a.Delete(d.kind, d.model.ID) })
		})
	}
}
