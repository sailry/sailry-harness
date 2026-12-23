package settings

import (
	"slices"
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
		modelRows(c, m, list.Tab, list.Selected, func() []libraryRow {
			q := strings.ToLower(strings.TrimSpace(*list.Query))
			var rows []libraryRow
			for i, x := range list.Models {
				installed := x.Status == preview.ModelInstalled
				if *list.Tab == 0 && installed || *list.Tab == 1 && !installed && matchesModel(x, q) {
					name := x.Name
					if x.ID == "" {
						name = list.FallbackName
					}
					rows = append(rows, libraryRow{modelInfo{name, list.Kind, x}, i, i == *list.Selected, false})
				}
			}
			return rows
		})
		hubModels(c, m, list.Tab, func() map[string]bool {
			repos := map[string]bool{}
			for _, x := range list.Models {
				if x.Status != preview.ModelInstalled {
					repos[x.Repo] = true
				}
			}
			return repos
		})
	})
	mountModelDetails(c, m, func() []preview.LocalModel { return list.Models })
}

func matchesModel(x preview.LocalModel, q string) bool {
	return q == "" || strings.Contains(strings.ToLower(x.Name+" "+x.Repo), q)
}

type libraryRow struct {
	modelInfo
	index            int
	selected, locked bool
}

// Only a row whose model or actions changed loses its interaction state.
// The index is the host's choice in the unfiltered list.
func modelRows(c *ui.Context, m *Model, tab, selected *int, read func() []libraryRow) {
	rows := ui.NewMemoFunc(func() []libraryRow {
		m.observe()
		return read()
	}, slices.Equal[[]libraryRow])
	ui.Show(func() bool { return len(rows.Get()) != 0 }, func() {
		kit.Card(c, func() {
			ui.For(rows.Get, func(r libraryRow) int { return r.index }, func(r libraryRow) {
				ui.Dynamic(func() {
					modelRow(c, m, r.kind, &r.model, r.name, r.selected, r.locked,
						func() {
							if r.index >= 0 {
								*selected = r.index
							}
						},
						func() { info := r.modelInfo; m.info = &info })
				})
			})
		})
	}, func() {
		ui.Show(func() bool { m.observe(); return *tab == 0 }, func() {
			ui.Dynamic(func() {
				kit.Result(c, kit.ResultProps{Icon: icons.Cpu, Title: i18n.T(c, "local_models_empty"), Card: true})
			})
		})
	})
}

func mountModelDetails(c *ui.Context, m *Model, models func() []preview.LocalModel) {
	type detail struct {
		info, removal    modelInfo
		open, confirming bool
	}
	current := ui.NewMemo(func() detail {
		m.observe()
		var d detail
		if m.info != nil {
			m.followModel(models())
			d.info, d.open = *m.info, true
		}
		if m.dropping != nil {
			d.removal, d.confirming = *m.dropping, true
		}
		return d
	})
	ui.Dynamic(func() {
		if d := current.Get(); d.open || d.confirming {
			modelDetails(c, m)
		}
	})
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
			ui.Dynamic(func() { settingsTargetStatus(c, status) })
			return
		}
		type controls struct {
			enabled, locked, decision, unavailable bool
		}
		state := ui.NewMemo(func() controls {
			m.observe()
			return controls{lm.Enabled.Draft, lm.Enabled.Pending, lm.Kind == ModelsDecision, lm.Unavailable}
		})
		installed := ui.NewMemoFunc(func() []preview.LocalModel {
			m.observe()
			return lm.Installed()
		}, slices.Equal[[]preview.LocalModel])
		ui.Dynamic(func() {
			v := state.Get()
			locked, decision := v.locked, v.decision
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
					options := ui.NewMemoFunc(func() []kit.ModelOption {
						models := make([]kit.ModelOption, len(installed.Get()))
						for i, x := range installed.Get() {
							models[i] = kit.ModelOption{ID: strconv.Itoa(i), Name: x.Name}
						}
						return models
					}, func(a, b []kit.ModelOption) bool {
						return slices.EqualFunc(a, b, func(x, y kit.ModelOption) bool { return x.ID == y.ID && x.Name == y.Name })
					})
					t := i18n.T(c, label)
					kit.WideRow(c, "model", t, "", func() {
						kit.ModelSelectBound(c, func() kit.ModelSelectProps {
							m.observe()
							chosen := ""
							if lm.Model >= 0 {
								chosen = strconv.Itoa(lm.Model)
							}
							return kit.ModelSelectProps{Placement: "local-model", Label: t, None: i18n.T(c, none), Models: options.Get(), Model: chosen,
								Stored: lm.Missing, Disabled: locked || !decision && !v.enabled,
								OnChange: func(id, _ string) {
									lm.Model = -1
									if id != "" {
										lm.Model, _ = strconv.Atoi(id)
									}
									save()
									m.Refresh()
								}}
						}).Key("select").Style(style.Width(style.Fill), style.MinWidth(0))
					})
					if v.unavailable && !decision {
						kit.Row(c, "status", i18n.T(c, "local_models_status"), "", func() {
							kit.Badge(c, i18n.T(c, "local_models_unavailable"), kit.Neutral)
						})
					}
				})
			})
		})
		ui.Column().Key("library").Style(style.Gap(16)).Children(func() {
			tab := ObserveValue(m, func() int { return lm.Tab })
			ui.Dynamic(func() {
				tab()
				libraryBar(c, m, lm.Kind, i18n.T(c, title), &lm.Tab, &lm.Query)
			})
			modelRows(c, m, &lm.Tab, &lm.Model, func() []libraryRow {
				var rows []libraryRow
				if lm.Tab == 1 {
					q := strings.ToLower(strings.TrimSpace(lm.Query))
					for i, x := range lm.Catalog {
						if matchesModel(x, q) {
							rows = append(rows, libraryRow{modelInfo{x.Name, lm.Kind, x}, -1 - i, false, lm.Enabled.Pending})
						}
					}
				} else {
					for i, x := range installed.Get() {
						rows = append(rows, libraryRow{modelInfo{x.Name, lm.Kind, x}, i, i == lm.Model, lm.Enabled.Pending})
					}
				}
				return rows
			})
			hubModels(c, m, &lm.Tab, func() map[string]bool {
				// Results can update before the toolbar on a tab change.
				m.showLibrary(lm.Kind, lm.Query)
				repos := map[string]bool{}
				for _, x := range lm.Catalog {
					repos[x.Repo] = true
				}
				return repos
			})
		})
		mountModelDetails(c, m, func() []preview.LocalModel { return lm.Models })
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
