package desktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func Page() settings.NativePage {
	return settings.NativePage{
		Section: settings.Search,
		Group:   "settings_group_tools",
		Icon:    icons.Search,
		Order:   400,
		Render:  render,
	}
}

type pageState struct {
	generation     uint64
	editorOpen     bool
	driver         string
	openedRevision uint64
	endpoint       string
	apiKey         string
	apiKeyShown    bool
	clearKey       bool
	username       string
	usernameShown  bool
	password       string
	passwordShown  bool
	clearBasic     bool
	modelKey       string
	saving         bool
	retry          bool
}

func (st *pageState) CloseDialogs() {
	st.generation++
	st.editorOpen = false
	st.saving = false
	st.retry = false
	st.apiKey = ""
	st.username = ""
	st.password = ""
	st.apiKeyShown = false
	st.usernameShown = false
	st.passwordShown = false
}

func render(c *ui.Context, s *settings.State) {
	st := s.NativePageState(settings.Search, func() any { return &pageState{} }).(*pageState)
	s.SearchPageState = st
	// Keep the sortable rows and open menus mounted across unrelated window
	// updates. Drivers are edited in place, so retain a copy for comparison.
	type driverView struct {
		status, selected                                                  string
		loaded, loading, connected, pending, retryable, fallback, editing bool
		drivers                                                           []settings.SearchDriver
		modelDetail                                                       string
	}
	rows := ui.NewMemoFunc(func() driverView {
		settings.Title(c, s)
		m := &s.Search
		v := driverView{status: m.Status, selected: m.DefaultDriver, loaded: m.Loaded, loading: m.Loading,
			connected: m.Connected, pending: m.Pending, retryable: m.Retryable, fallback: m.Fallback,
			editing: st.editorOpen && m.Retryable, drivers: slices.Clone(m.Drivers)}
		for _, d := range m.Drivers {
			if d.ID == "model" {
				v.modelDetail, _ = driverDetail(c, m, d)
				break
			}
		}
		return v
	}, func(a, b driverView) bool {
		return a.status == b.status && a.selected == b.selected && a.loaded == b.loaded && a.loading == b.loading &&
			a.connected == b.connected && a.pending == b.pending && a.retryable == b.retryable && a.fallback == b.fallback &&
			a.editing == b.editing && slices.Equal(a.drivers, b.drivers) && a.modelDetail == b.modelDetail
	})
	ui.Dynamic(func() {
		rows.Get()
		renderDrivers(c, s, st)
	})
	// A dialog owns a separate portal. Even a zero-node replacement
	// here tears down its focus scope and replays the entry animation.
	editor := settings.ObserveValue(s.Model, func() string {
		if st.editorOpen {
			return st.driver
		}
		return ""
	})
	ui.Dynamic(func() {
		if editor() != "" {
			renderEditor(c, s, st)
		}
	})
}

func renderDrivers(c *ui.Context, s *settings.State, st *pageState) {
	m := &s.Search
	t := func(key string) string { return i18n.T(c, key) }

	if m.Status != "" {
		kit.Result(c, kit.ResultProps{Title: t(m.Status), Card: true})
		return
	}

	if !m.Loaded && m.Loading {
		kit.Card(c, func() {
			ui.Row().Style(style.Height(96), style.Align(style.Center), style.Justify(style.Center)).Children(func() { kit.Busy(c) })
		})
		return
	}

	locked := !m.Loaded || !m.Connected || m.Loading || m.Pending || m.Retryable

	if (!m.Loaded && !m.Loading) || (m.Retryable && !st.editorOpen) {
		ui.Row().Key("recovery").Style(style.Gap(8)).Children(func() {
			if !m.Loaded && !m.Loading {
				kit.Secondary(c, t("search_reload")).Key("reload").OnClick(func() {
					if act := s.SearchActions; act != nil && act.Reload != nil {
						act.Reload()
					}
				})
			}
			if m.Retryable && !st.editorOpen {
				kit.SecondaryBusy(c, t("search_retry"), m.Pending).Key("retry").OnClick(func() {
					if act := s.SearchActions; act != nil && act.Retry != nil {
						act.Retry()
					}
				})
				kit.Secondary(c, t("search_reload")).Key("reload-abandon").Disabled(m.Pending).OnClick(func() {
					if act := s.SearchActions; act != nil {
						if act.ForgetPending != nil {
							act.ForgetPending()
						}
						if act.Reload != nil {
							act.Reload()
						}
					}
				})
			}
		})
	}

	kit.Group(c, "search_settings", t("search_settings"), "", nil, func() {
		kit.Card(c, func() {
			options := make([]kit.SelectOption, 0, len(m.Drivers)+2)
			options = append(options, kit.SelectOption{Value: "auto", Label: t("search_driver_auto")})
			for _, driver := range m.Drivers {
				options = append(options, kit.SelectOption{Value: driver.ID, Label: t("search_driver_" + driver.ID)})
			}
			options = append(options, kit.SelectOption{Value: "none", Label: t("search_driver_none")})
			chosen := m.DefaultDriver
			if chosen == "" {
				chosen = "none"
			}
			kit.WideRow(c, "default-driver", t("search_default_driver"), "", func() {
				selected := ui.NewSignal(chosen)
				el := kit.SelectField(c, "search-default-driver", selected, kit.SelectProps{
					Label:    t("search_default_driver"),
					Options:  options,
					Disabled: locked,
				})
				el.Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
				ui.Watch(selected.Get, func(next, _ string) {
					if chosen == next {
						return
					}
					chosen = next
					defer s.Refresh()
					m.DefaultDriver = chosen
					if act := s.SearchActions; s.Live && act != nil && act.SetDefault != nil {
						act.SetDefault(chosen)
					} else if chosen != "auto" && chosen != "none" {
						for i := range m.Drivers {
							if m.Drivers[i].ID == chosen {
								m.Drivers[i].Enabled = true
							}
						}
					}
				})
			})
			fallback := m.Fallback
			kit.Row(c, "fallback", t("search_fallback"), "", func() {
				value := ui.NewSignal(fallback)
				ui.Switch(value, "").Key("switch").Label(t("search_fallback")).Disabled(locked || chosen == "model")
				ui.Watch(value.Get, func(next, _ bool) {
					if fallback == next {
						return
					}
					fallback = next
					m.Fallback = fallback
					if act := s.SearchActions; s.Live && act != nil && act.SetFallback != nil {
						act.SetFallback(fallback)
					}
				})
			})
		})
	})

	kit.Group(c, "search_providers", t("search_providers"), "", nil, func() {
		kit.Card(c, func() {
			kit.SortableList(c, &m.Drivers, func(d settings.SearchDriver) string { return d.ID }, kit.SortableListProps{
				Divided:  true,
				Disabled: locked,
				Handle:   t("search_reorder"),
				OnMove: func(_, _ int) {
					order := make([]string, 0, len(m.Drivers))
					for _, d := range m.Drivers {
						order = append(order, d.ID)
					}
					if act := s.SearchActions; s.Live && act != nil && act.Reorder != nil {
						act.Reorder(order)
					}
				},
			}, func(driver settings.SearchDriver, handle func()) {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
					handle()
					ui.Dynamic(func() {
						detail, tags := driverDetail(c, m, driver)
						kit.LeadTagRow(c, driver.ID, func() { driverLeadIcon(c, driver.ID) },
							t("search_driver_"+driver.ID), tags, detail,
							func() {
								enabled := driver.Enabled
								value := ui.NewSignal(enabled)
								ui.Switch(value, "").Key("enabled").Label(t("search_driver_" + driver.ID)).Disabled(locked)
								ui.Watch(value.Get, func(next, _ bool) {
									if enabled == next {
										return
									}
									enabled = next
									for i := range m.Drivers {
										if m.Drivers[i].ID == driver.ID {
											m.Drivers[i].Enabled = enabled
											break
										}
									}
									if act := s.SearchActions; s.Live && act != nil && act.SetEnabled != nil {
										act.SetEnabled(driver.ID, enabled)
									}
								})
								editLabel, testLabel := t("settings_edit"), t("search_test")
								kit.MenuButton(c, "search-more-"+driver.ID, func(b ui.Element) {
									kit.IconLook(c, b.Disabled(locked), icons.EllipsisVertical, t("search_more"), "", 28, false)
									kit.MenuGhostLook(c, b, "search-more-"+driver.ID)
								}, func(menu *kit.Menu) {
									if menu.Item(editLabel).Icon(icons.Settings2).Chosen() {
										openEditor(st, m, driver)
										s.Refresh()
									}
									if menu.Item(testLabel).Icon(icons.Play).Chosen() {
										if act := s.SearchActions; s.Live && act != nil && act.Test != nil {
											act.Test(driver.ID)
										} else {
											kit.Message(c, t("preview_notice"))
										}
									}
								}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
							}).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
					})
				})
			})
		})
	})
}

func openEditor(st *pageState, m *settings.SearchSettingsState, driver settings.SearchDriver) {
	st.CloseDialogs()
	st.editorOpen = true
	st.driver = driver.ID
	st.openedRevision = m.Revision
	st.endpoint = driver.Endpoint
	st.clearKey = false
	st.clearBasic = false
	if driver.ModelProvider != "" && driver.ModelID != "" {
		st.modelKey = driver.ModelProvider + "/" + driver.ModelID
	} else {
		st.modelKey = ""
	}
}

func renderEditor(c *ui.Context, s *settings.State, st *pageState) {
	m := &s.Search
	t := func(key string) string { return i18n.T(c, key) }
	current := func() settings.SearchDriver {
		for _, d := range m.Drivers {
			if d.ID == st.driver {
				return d
			}
		}
		return settings.SearchDriver{}
	}
	type fields struct {
		generation                                         uint64
		locked, required, key, basic, clearKey, clearBasic bool
	}
	form := settings.ObserveValue(s.Model, func() fields {
		d := current()
		return fields{st.generation, m.Loading || m.Pending || st.saving || st.retry,
			d.KeyRequired, d.KeyConfigured, d.BasicConfigured, st.clearKey, st.clearBasic}
	})
	type actions struct {
		reload, disabled, saving, retry, locked bool
	}
	buttons := settings.ObserveValue(s.Model, func() actions {
		return actions{m.Revision != st.openedRevision, m.Loading || !m.Connected, st.saving, st.retry, form().locked}
	})
	renderFields := func() {
		f := form()
		locked := f.locked
		p := theme.Of(c)
		kit.DialogHeader(c, t("search_driver_"+st.driver))
		if st.driver == "model" {
			kit.Field(c, "model", t("search_model_name"), "", func() {
				selected := draft(&st.modelKey)
				kit.ModelSelectBound(c, func() kit.ModelSelectProps {
					settings.Title(c, s)
					return kit.ModelSelectProps{Placement: "web-search",
						Label:       t("search_model_name"),
						None:        t("search_model_follow"),
						Models:      m.ModelOptions,
						Model:       selected.Get(),
						Unavailable: t("search_model_unavailable"),
						Disabled:    locked,
						OnChange: func(id, _ string) {
							selected.Set(id)
						},
					}
				}).Style(style.Width(style.Fill))
			})
		} else {
			if st.driver == "searxng" {
				kit.Field(c, "endpoint", t("search_endpoint"), "", func() {
					ui.TextInput(draft(&st.endpoint)).Key("input").Label(t("search_endpoint")).Disabled(locked).Style(style.Width(style.Fill))
				})
			}
			keyLabel := t("search_api_key")
			if !f.required {
				keyLabel = t("search_optional_key")
			}
			keyPlaceholder := keyLabel
			if f.key && !st.clearKey {
				keyPlaceholder = t("search_configured")
			}
			keyValue := draft(&st.apiKey)
			kit.Field(c, "api-key", keyLabel, "", func() {
				kit.SecretInput(c, keyValue, draft(&st.apiKeyShown), kit.SecretInputProps{
					Label:       keyLabel,
					Placeholder: keyPlaceholder,
					Disabled:    locked || st.clearKey,
				})
				ui.Show(func() bool { return f.key && keyValue.Get() == "" }, func() {
					ui.Row().Key("clear-key").Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						ui.Switch(draft(&st.clearKey, s.Refresh), "").Key("switch").Label(t("search_remove_key")).Disabled(locked)
						ui.Text(t("search_remove_key")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
					})
				})
			})
			if st.driver == "searxng" {
				userPlaceholder := t("search_username")
				passPlaceholder := t("search_password")
				if f.basic && !st.clearBasic {
					userPlaceholder = t("search_configured")
					passPlaceholder = t("search_configured")
				}
				userValue, passValue := draft(&st.username), draft(&st.password)
				kit.Field(c, "username", t("search_username"), "", func() {
					kit.SecretInput(c, userValue, draft(&st.usernameShown), kit.SecretInputProps{
						Label:       t("search_username"),
						Placeholder: userPlaceholder,
						Disabled:    locked || st.clearBasic,
					})
				})
				kit.Field(c, "password", t("search_password"), "", func() {
					kit.SecretInput(c, passValue, draft(&st.passwordShown), kit.SecretInputProps{
						Label:       t("search_password"),
						Placeholder: passPlaceholder,
						Disabled:    locked || st.clearBasic,
					})
					ui.Show(func() bool { return f.basic && userValue.Get() == "" && passValue.Get() == "" }, func() {
						ui.Row().Key("clear-basic").Style(style.Align(style.Center), style.Gap(8)).Children(func() {
							ui.Switch(draft(&st.clearBasic, s.Refresh), "").Key("switch").Label(t("search_remove_basic")).Disabled(locked)
							ui.Text(t("search_remove_basic")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
						})
					})
				})
			}
		}
	}
	renderFooter := func() {
		state := buttons()
		kit.DialogFooter(c, func() {
			if state.reload {
				kit.Secondary(c, t("search_reload")).Key("reload").Disabled(state.locked).OnClick(func() {
					openEditor(st, m, current())
					s.Refresh()
				})
			}
			kit.Secondary(c, t("settings_cancel")).Key("cancel").Disabled(state.saving).OnClick(func() {
				act := s.SearchActions
				if st.retry && act != nil && act.ForgetPending != nil {
					act.ForgetPending()
				}
				st.CloseDialogs()
				s.Refresh()
			})
			saveLabel := t("settings_save")
			if state.retry {
				saveLabel = t("search_retry")
			}
			kit.PrimaryBusy(c, saveLabel, state.disabled, state.saving).Key("save").OnClick(func() {
				act := s.SearchActions
				defer s.Refresh()
				if st.retry {
					if act != nil && act.Retry != nil && act.Retry() {
						st.saving = true
					}
					return
				}
				draft := settings.SearchDriverDraft{
					Driver:   st.driver,
					Endpoint: strings.TrimSpace(st.endpoint),
					Key:      settings.SearchCredentialUpdate{Action: "keep"},
					Basic:    settings.SearchCredentialUpdate{Action: "keep"},
				}
				if st.driver == "model" {
					if st.modelKey != "" {
						if !slices.ContainsFunc(m.ModelOptions, func(opt kit.ModelOption) bool { return opt.ID == st.modelKey }) {
							kit.Toast(c, kit.Failed, t("search_model_unavailable"))
							return
						}
						prov, mod, ok := strings.Cut(st.modelKey, "/")
						if ok {
							draft.ModelProvider, draft.ModelID = prov, mod
						}
					}
				} else {
					if st.apiKey != "" {
						draft.Key = settings.SearchCredentialUpdate{Action: "set", Value: st.apiKey}
					} else if st.clearKey {
						draft.Key = settings.SearchCredentialUpdate{Action: "clear"}
					}
					if st.driver == "searxng" {
						if (st.username != "") != (st.password != "") {
							kit.Toast(c, kit.Failed, t("search_basic_invalid"))
							return
						}
						if st.username != "" {
							draft.Basic = settings.SearchCredentialUpdate{Action: "set", Username: st.username, Password: st.password}
						} else if st.clearBasic {
							draft.Basic = settings.SearchCredentialUpdate{Action: "clear"}
						}
					}
				}
				if !s.Live || act == nil || act.SaveDriver == nil {
					for i := range m.Drivers {
						if m.Drivers[i].ID == st.driver {
							m.Drivers[i].Endpoint = draft.Endpoint
							if draft.Key.Action == "set" {
								m.Drivers[i].KeyConfigured = true
							} else if draft.Key.Action == "clear" {
								m.Drivers[i].KeyConfigured = false
							}
							if draft.Basic.Action == "set" {
								m.Drivers[i].BasicConfigured = true
							} else if draft.Basic.Action == "clear" {
								m.Drivers[i].BasicConfigured = false
							}
							m.Drivers[i].ModelProvider = draft.ModelProvider
							m.Drivers[i].ModelID = draft.ModelID
						}
					}
					st.CloseDialogs()
					kit.Toast(c, kit.Done, t("search_saved"))
					return
				}
				st.saving = true
				gen := st.generation
				act.SaveDriver(draft, func(ok bool, retry bool) {
					if st.generation != gen {
						return
					}
					defer s.Refresh()
					st.saving = false
					st.retry = retry
					if ok {
						st.CloseDialogs()
					}
				})
			})
		})
	}
	open := ui.NewSignal(true)
	title := t("search_driver_" + st.driver)
	kit.Dialog(c, open, func(panel ui.Element) {
		panel.Key("search-editor-" + st.driver).Style(style.Width(func() float32 { return settings.DialogWidth(c, 480+2*kit.DialogInset) })).Label(title)
		ui.Dynamic(renderFields)
		ui.Dynamic(renderFooter)
	})
	ui.Watch(open.Get, func(shown, _ bool) {
		if shown || !st.editorOpen {
			return
		}
		if st.saving {
			open.Set(true)
			return
		}

		if act := s.SearchActions; st.retry && act != nil && act.ForgetPending != nil {
			act.ForgetPending()
		}
		st.CloseDialogs()
		s.Refresh()
	})
}

func driverLeadIcon(c *ui.Context, driver string) {
	p := theme.Of(c)
	switch driver {
	case "tinyfish":
		ui.Icon(icons.Web).Style(style.FontSize(18), style.TextColor(p.MutedForeground))
	case "model":
		ui.Icon(icons.Bot).Style(style.FontSize(18), style.TextColor(p.MutedForeground))
	default:
		if mark := icons.BrandColor(driver); mark != nil {
			ui.Image(mark).Style(style.Size(18, 18))
		} else {
			ui.Icon(icons.Search).Style(style.FontSize(18), style.TextColor(p.MutedForeground))
		}
	}
}

// driverDetail is a driver's description, what it needs or the model it
// searches with, and its tags: its quota (free, paid).
func driverDetail(c *ui.Context, m *settings.SearchSettingsState, driver settings.SearchDriver) (string, []string) {
	var parts []string
	switch {
	case driver.KeyRequired && !driver.KeyConfigured:
		parts = append(parts, i18n.T(c, "search_key_required"))
	case driver.ID == "searxng" && strings.TrimSpace(driver.Endpoint) == "":
		parts = append(parts, i18n.T(c, "search_endpoint_required"))
	case driver.ID == "model":
		if driver.ModelProvider == "" || driver.ModelID == "" {
			parts = append(parts, i18n.T(c, "search_model_follow"))
		} else {
			key := driver.ModelProvider + "/" + driver.ModelID
			idx := slices.IndexFunc(m.ModelOptions, func(opt kit.ModelOption) bool { return opt.ID == key })
			if idx < 0 {
				parts = append(parts, i18n.T(c, "search_model_unavailable"))
			} else if label := m.ModelOptions[idx].Name; label != "" {
				parts = append(parts, label)
			} else {
				parts = append(parts, driver.ModelID)
			}
		}
	}
	var tags []string
	if driver.Quota != "" {
		key := "search_quota_" + driver.Quota
		if label := i18n.T(c, key); label != key {
			tags = append(tags, label)
		}
	}
	return strings.Join(parts, " "), tags
}

// draft mirrors control edits into the owning settings draft for this mount.
func draft[T comparable](field *T, changed ...func()) *ui.Signal[T] {
	value := ui.NewSignal(*field)
	ui.Watch(value.Get, func(next, _ T) {
		if next == *field {
			return
		}
		*field = next
		for _, notify := range changed {
			notify()
		}
	})
	return value
}
