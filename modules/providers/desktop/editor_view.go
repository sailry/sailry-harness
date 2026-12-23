package desktop

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

const providerPickerWidth = 700

func providerEditorDialog(c *ui.Context, m *Controller) {
	if m.editorUpdates == nil {
		m.editorUpdates = ui.NewSignal(struct{}{})
	}
	// Keep the native dialog and its focus scope while this editor is open.
	// Replaying its enter/exit transition leaves two panels on screen.
	type page struct {
		generation  uint64
		step        providerStep
		open, login bool
	}
	ui.DynamicOn(func() page {
		m.editorUpdates.Get()
		e := &m.provider
		return page{e.generation, e.step, e.open, e.login()}
	}, func(page) { renderEditor(c, m) })
}
func renderEditor(c *ui.Context, m *Controller) {
	e := &m.provider
	if !e.open {
		e.key, e.originalKey, e.keyShown = "", "", false
		return
	}
	if e.discovering == nil {
		e.discovering = ui.NewSignal(false)
		e.discovered = ui.NewSignal(struct{}{})
	}
	t := func(k string) string { return i18n.T(c, k) }
	title := map[providerStep]string{stepBrand: "provider_add_title", stepMethod: "provider_choose_method", stepConfigure: "provider_configure"}[e.step]
	if e.editing != "" {
		title = "provider_edit_title"
	}
	back := func() {
		if e.step != stepBrand && e.editing == "" {
			kit.Action(c, icons.ChevronLeft, t("provider_step_back"), false).Key("back").OnClick(func() { e.back(); m.updateEditor() })
		}
	}
	footer := func() {
		action := t("provider_save")
		if e.login() && e.editing == "" {
			action = t("provider_save_login")
		}
		settings.DialogFooter(c, action, func() { e.open = false; m.updateEditor() }, func() {
			if problem := e.save(m); problem != "" {
				kit.Toast(c, kit.Failed, t(problem))
				return
			}
			if !m.Live {
				e.open = false
				m.Refresh()
			}
			m.updateEditor()
		}, e.saving)
	}
	size := c.Size()
	limit := float32(520)
	showModels := e.step == stepConfigure && (!e.login() || e.editing != "")
	if e.step == stepBrand {
		limit = providerPickerWidth
	} else if showModels {
		limit = 942
	}
	width := func() float32 { return min(size.Get().Width-48, limit) }
	split := ui.NewMemo(func() bool { return showModels && width() >= 780 })
	kit.Dialog(c, draft(&e.open, m.updateEditor), func(dialog ui.Element) {
		dialog.Key("provider-editor").Style(style.Width(width)).Label(func() string { return t(title) })
		if showModels {
			dialog.Style(style.Dynamic(func() style.Attr {
				if split.Get() {
					return style.Height(min(size.Get().Height-48, 620))
				}
				return style.Height(style.Auto)
			}))
		}
		brandQuery := draft(&e.brandQuery)
		if e.step == stepBrand {
			var height float32
			ui.Effect(func() {
				if brandQuery.Get() == "" {
					height = dialog.Size().Get().Height
				}
			})
			dialog.Style(style.Dynamic(func() style.Attr {
				if brandQuery.Get() != "" && height > 0 {
					return style.Height(min(height, size.Get().Height-48))
				}
				return style.Height(style.Auto)
			}))
		}

		ui.Dynamic(func() {
			m.editorUpdates.Get()
			p := theme.Of(c)
			header := func() {
				ui.Column().Key("top").Style(style.Padding(10, 20, 12, 20), style.Shrink(0)).Children(func() {
					kit.DialogHeaderRow(c, func() {
						back()
						ui.Text(t(title)).Style(style.FontSize(kit.DialogTitleFont), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
						if e.step == stepBrand {
							search := t("provider_picker_search")
							ui.SearchField(brandQuery).Key("provider-search").Label(search).Placeholder(search).Style(style.Width(func() float32 { return min(212, width()*.43) }))
						}
					}).Style(style.Padding(0, 32, 0, 0), style.Height(32))
				})
			}
			if e.step != stepConfigure {
				header()
				ui.ScrollView().Key(e.step).Style(style.Width(style.Fill), style.MinHeight(0), style.Shrink(1), style.Padding(0, 20, 18, 20), style.Gap(8)).Children(func() {
					if e.step == stepBrand {
						brandPicker(c, m, e.owner, m.ProviderBrands, brandQuery.Get, nil, nil)
					} else {
						methodList(c, m)
					}
				})
				return
			}
			form := func() { providerForm(c, m, e) }
			if split.Get() {
				ui.Row().Key("panes").Style(style.Reverse(true), style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
					ui.Column().Key("primary").Style(style.Basis(0), style.Grow(54), style.MinWidth(0)).Children(func() {
						header()
						ui.ScrollView().Key("fields").Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Padding(4, 20, 20, 20)).Children(form)
					})
					ui.ScrollView().Key("secondary").Style(style.Basis(0), style.Grow(46), style.MinWidth(0), style.Margin(8, 0, 8, 8), style.Padding(14), style.Radius(p.RadiusLg), style.Background(p.Muted.Alpha(.35))).Children(func() { providerModels(c, m, e) })
				})
			} else {
				header()
				ui.ScrollView().Key("main").Style(style.Width(style.Fill), style.MinHeight(0), style.Shrink(1), style.Padding(4, 20, 20, 20), style.Gap(20)).Children(func() {
					form()
					if showModels {
						providerModels(c, m, e)
					}
				})
			}
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Shrink(0), style.Background(p.Separator()))
			ui.Column().Key("actions").Style(style.Width(style.Fill), style.Shrink(0), style.Padding(0, 20, 12, 20)).Children(footer)
		})
	}, kit.DialogOptions{Bleed: true})
}

// Resolve names when drawing the picker so a locale change does not
// require reloading the catalog or renaming any saved channels.
func providerLabel(c *ui.Context, name string, locales map[string]string) string {
	if c != nil && len(locales) != 0 {
		if label := strings.TrimSpace(locales[i18n.Match(c.Locale())]); label != "" {
			return label
		}
	}
	return name
}

func localizedMethod(c *ui.Context, b *preview.Brand, x preview.Method) preview.Method {
	if x.Name == b.Name {
		x.Name = providerLabel(c, b.Name, b.Locales)
	}
	x.Name = providerLabel(c, x.Name, x.Locales)
	return x
}

// loginLabel names an account sign-in: the account's product (ChatGPT,
// Claude), else the method.
func loginLabel(c *ui.Context, x preview.Method) string {
	if x.Login != "" && x.Login != "provider_access_login" {
		return i18n.T(c, x.Login)
	}
	return x.Name
}

// pickerMethods limits the methods offered after selecting a brand to those
// matching its access group. A brand may offer several ways to connect.
func pickerMethods(b *preview.Brand, group string) []preview.Method {
	var methods []preview.Method
	for _, x := range b.Methods {
		access := "provider_access_key"
		if x.Login != "" {
			access = "provider_access_login"
		} else if x.Auth == preview.AuthNone {
			access = "provider_access_no_key"
		}
		if access == group {
			methods = append(methods, x)
		}
	}
	return methods
}

// brandPicker opens the selected brand's only method or asks which method
// to use. The welcome guide wraps the selection with before and after.
func brandPicker(c *ui.Context, m *Controller, node string, catalog func() []preview.Brand, search func() string, before, after func()) {
	p := theme.Of(c)
	choiceButton := func(key, label, mark string, pick func()) {
		choose := func() {
			if m.Live && !m.providerHostAvailable(node) {
				kit.Toast(c, kit.Failed, i18n.T(c, "onboarding_host_unavailable"))
				return
			}
			if !requireProviderCatalog(c, m, node) {
				return
			}
			if before != nil {
				before()
			}
			pick()
			if after != nil {
				after()
			}
		}
		if before == nil {
			btn := kit.Ghost(c, label, false).Key(key).Style(style.Height(44), style.Gap(8), style.MinWidth(0), style.Justify(style.Start)).OnClick(choose)
			btn.Children(func() {
				ui.Row().Style(style.Size(30, 30), style.Align(style.Center), style.Justify(style.Center), style.Shrink(0), style.Radius(p.Radius), style.Background(p.Muted)).Children(func() {
					if mark == "custom" {
						ui.Icon(icons.Code).Style(style.FontSize(19))
					} else {
						kit.Logo(c, mark, label, 19)
					}
				})
				ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
			})
			return
		}
		// The welcome guide uses a compact inline picker.
		b := ui.ButtonBase().Key(key).Label(label).Style(style.Height(32), style.Padding(0, 14, 0, 10), style.Gap(8), style.Radius(999), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.ButtonSecondary), style.Cursor(style.CursorPointer)).OnClick(choose)
		b.Style(style.Hover(style.Background(p.ButtonSecondaryHover)))
		b.Children(func() {
			kit.Logo(c, mark, label, 16)
			ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
		})
	}
	picker := ui.Column().Key("picker").Style(style.Gap(14), style.Width(style.Fill))
	if before != nil {
		picker.Style(style.Gap(22), style.Padding(10, 12, 28, 12))
	}
	group := func(key string, count func() int, fill func()) {
		ui.Column().Key(key).Style(style.Gap(7), style.Width(style.Fill)).Children(func() {
			title := func() string { return i18n.T(c, key) }
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(title).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
				if before == nil {
					if key == "provider_access_key" {
						ui.DynamicOn(count, func(n int) { kit.Tag(c, strconv.Itoa(n)) })
					}
					ui.Box().Style(style.Height(1), style.Grow(1), style.Background(p.Separator()))
				}
			})
			if before != nil {
				ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(fill)
				return
			}
			// Reserve the same columns even when a section or search has a single match.
			const gap float32 = 4
			size := c.Size()
			ui.Box().Style(style.Dynamic(func() style.Attr {
				width := min(providerPickerWidth, size.Get().Width-48) - 2*kit.DialogInset
				cols := max(1, min(4, int((width+gap)/144)))
				return style.Columns(style.Repeat(cols, style.Fr(1)))
			}), style.Gap(gap), style.Width(style.Fill)).Children(fill)
		})
	}
	type choice struct {
		brand   *preview.Brand
		methods []preview.Method
		label   string
		mark    string
	}
	// Search changes the membership of each grid. Keep the buttons that
	// still match, along with their focus and pointer capture.
	inventory := ui.NewMemoFunc(catalog, func(a, b []preview.Brand) bool { return reflect.DeepEqual(a, b) })
	query := ui.NewMemo(func() string {
		if search == nil {
			return ""
		}
		return normalizeProviderQuery(search())
	})
	picker.Children(func() {
		groups := []string{"provider_access_login", "provider_access_key", "provider_access_no_key"}
		if before == nil {
			groups = append(groups, "provider_picker_other")
		}
		var counts []func() int
		for _, access := range groups {
			choices := ui.NewMemoFunc(func() []choice {
				brands := inventory.Get()
				var items []choice
				for i := range brands {
					b := &brands[i]
					if node != "" && b.Node != node {
						continue
					}
					group := access
					if before == nil && (b.ID == "openrouter" || b.ID == "ollama" || b.ID == "custom") {
						if access == "provider_access_key" {
							continue
						}
						if access == "provider_picker_other" {
							group = "provider_access_key"
						}
					}
					methods := pickerMethods(b, group)
					if len(methods) == 0 {
						continue
					}
					for j := range methods {
						methods[j] = localizedMethod(c, b, methods[j])
					}
					x := choice{b, methods, providerLabel(c, b.Name, b.Locales), b.ID}
					if x.mark == "moonshot" && x.label == "Kimi" {
						x.mark = "kimi"
					}
					if access == "provider_picker_other" && b.ID == "custom" {
						x.label = i18n.T(c, "provider_access_endpoint")
					}
					if access == "provider_access_login" && len(methods) == 1 {
						x.label = loginLabel(c, methods[0])
						if icons.Brand(methods[0].Icon) != nil {
							x.mark = methods[0].Icon
						}
					}
					items = append(items, x)
				}
				if access == "provider_access_login" {
					slices.SortStableFunc(items, func(a, b choice) int { return strings.Compare(strings.ToLower(a.label), strings.ToLower(b.label)) })
				}
				return items
			}, func(a, b []choice) bool { return reflect.DeepEqual(a, b) })
			matches := ui.NewMemoFunc(func() []choice {
				all, q := choices.Get(), query.Get()
				if q == "" {
					return all
				}
				var filtered []choice
				for _, x := range all {
					if matchesPicker(c, q, x.label, x.brand, x.methods) {
						filtered = append(filtered, x)
					}
				}
				return filtered
			}, func(a, b []choice) bool { return reflect.DeepEqual(a, b) })
			count := func() int { return len(matches.Get()) }
			counts = append(counts, count)
			ui.Show(func() bool { return count() > 0 }, func() {
				group(access, count, func() {
					key := func(x choice) string { return channelKey(x.brand.Node, x.brand.ID) }
					ui.For(matches, key, func(x choice) {
						choiceButton(key(x), x.label, x.mark, func() { m.chooseProvider(x.brand, x.methods) })
					})
				})
			})
		}
		if before == nil {
			ui.Show(func() bool {
				for _, count := range counts {
					if count() > 0 {
						return false
					}
				}
				return true
			}, func() { ui.Dynamic(func() { kit.Result(c, kit.ResultProps{Title: i18n.T(c, "provider_empty_live")}) }) })
		}
	})
}

func normalizeProviderQuery(value string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '-', '_', ' ':
			return -1
		}
		return r
	}, strings.ToLower(strings.TrimSpace(value)))
}

func matchesPicker(c *ui.Context, query, label string, b *preview.Brand, methods []preview.Method) bool {
	matches := func(value string) bool { return strings.Contains(normalizeProviderQuery(value), query) }
	if matches(label) || matches(b.Name) || matches(icons.BrandSlug(b.ID)) {
		return true
	}
	for _, method := range methods {
		if matches(method.Name) || matches(method.Icon) || matches(i18n.T(c, method.Access)) {
			return true
		}
		for _, route := range methodRoutes(method) {
			if matches(protocolName(c, route.API)) || matches(route.API) || matches(route.ProductName) {
				return true
			}
			if strings.HasPrefix(query, "openai") && len(query) > len("openai") && (route.API == "responses" || route.API == "chat_completions") && matches("openai "+route.API) {
				return true
			}
		}
	}
	return false
}

func methodList(c *ui.Context, m *Controller) {
	e := &m.provider
	if e.brand == nil {
		return
	}
	settings.ModalList(c, "methods", "", "", "", len(e.methods), func() {
		for _, x := range e.methods {
			settings.ListRow{Subtitle: i18n.T(c, x.Access), Chevron: true, OnClick: func() { m.configureProvider(x) }}.Render(c, channelKey(x.Node, x.ID), x.Name)
		}
	}, nil)
}

// protocolName names a wire protocol: the two OpenAI ones by their i18n
// keys, another as it is written.
func protocolName(c *ui.Context, api string) string {
	switch api {
	case "responses":
		return i18n.T(c, "provider_api_responses")
	case "chat_completions":
		return i18n.T(c, "provider_api_chat_completions")
	}
	return api
}

// routeName names a route in an axis's control.
func routeName(c *ui.Context, r preview.Route, axis routeAxis) string {
	switch {
	case axis == axisProtocol:
		return protocolName(c, r.API)
	case axis == axisRegion && r.Region == "china":
		return i18n.T(c, "provider_region_china")
	case axis == axisRegion:
		return i18n.T(c, "provider_region_global")
	case r.ProductName != "":
		return r.ProductName
	case r.Product == "coding":
		return i18n.T(c, "provider_coding")
	}
	return i18n.T(c, "provider_metered")
}

// routeField is an axis's segmented control where the method has several
// routes along it. An edited channel may change its protocol while keeping
// the same product and region.
func routeField(c *ui.Context, m *Controller, e *providerEditor, key, label string, axis routeAxis) bool {
	choices := e.choices(axis)
	if len(choices) < 2 {
		return false
	}
	names := make([]string, len(choices))
	for i, j := range choices {
		names[i] = routeName(c, methodRoutes(e.method)[j], axis)
	}
	cur := e.current()
	chosen := max(0, slices.IndexFunc(choices, func(j int) bool {
		r := methodRoutes(e.method)[j]
		return map[routeAxis]bool{axisProtocol: r.API == cur.API, axisProduct: r.Product == cur.Product, axisRegion: r.Region == cur.Region}[axis]
	}))
	kit.Field(c, key, label, "", func() {
		kit.Segmented(c, "segments", draft(&chosen, func() { e.switchRoute(choices[chosen]); m.updateEditor() }), names, kit.SegmentedProps{Block: true, Disabled: e.saving || e.editing != "" && axis != axisProtocol}).Label(label)
	})
	return true
}

// providerForm contains the selected method's connection and authentication fields.
func providerForm(c *ui.Context, m *Controller, e *providerEditor) {
	p := theme.Of(c)
	t := func(k string) string { return i18n.T(c, k) }
	input := func(key, label, hint string, value *string, secret bool) {
		kit.Field(c, key, label, "", func() {
			if secret {
				keyInput := draft(value)
				e.keyInput = keyInput
				ui.OnCleanup(func() {
					if e.keyInput == keyInput {
						e.keyInput = nil
					}
				})
				kit.SecretInput(c, keyInput, draft(&e.keyShown), kit.SecretInputProps{Label: label, Placeholder: hint, Disabled: e.saving}).Style(style.Width(style.Fill))
				return
			}
			ui.TextInput(draft(value, func() {
				if value == &e.endpoint || value == &e.apiVersion || value == &e.region || value == &e.location || value == &e.project {
					for i := range e.models {
						e.models[i].changedCapabilities()
					}
				}
			})).Key("input").Label(label).Placeholder(hint).Style(style.Width(style.Fill)).Disabled(e.saving)
		})
	}
	ui.Column().Key("form").Disabled(e.discovering).DimDisabled(false).Style(style.Gap(16)).Children(func() {
		input("name", t("settings_name"), t("provider_name_hint"), &e.name, false)
		providerTargets(c, m, e)
		// The protocol is a choice where the method has several, and the
		// plain name of a method that names its only one.
		if !routeField(c, m, e, "api", t("provider_api"), axisProtocol) && len(e.method.Routes) == 0 && e.method.API != "" {
			kit.Field(c, "api", t("provider_api"), "", func() {
				ui.Text(protocolName(c, e.method.API)).Style(style.FontSize(kit.RowFont), style.Height(32), style.Padding(6, 0), style.Width(style.Fill), style.TextColor(p.MutedForeground))
			})
		}
		if e.current().Custom && !e.bedrock() && !e.vertex() {
			input("endpoint", t("provider_endpoint"), t("provider_endpoint_hint"), &e.endpoint, false)
		}
		routeField(c, m, e, "product", t("provider_product"), axisProduct)
		routeField(c, m, e, "region", t("provider_region"), axisRegion)
		if e.azure() {
			input("api-version", t("provider_api_version"), t("form_api_version_hint"), &e.apiVersion, false)
		}
		if e.bedrock() {
			input("cloud-region", t("provider_region"), bedrockDefaultRegion, &e.region, false)
		}
		if e.vertex() {
			input("cloud-project", t("provider_project"), "", &e.project, false)
			input("cloud-location", t("provider_location"), vertexDefaultLocation, &e.location, false)
		}
		if e.usesKey() {
			label, hint := t("provider_api_key"), t("provider_key_hint")
			if e.vertex() {
				// The service account's JSON key is the channel's credential.
				label, hint = t("provider_service_account"), t("provider_service_account_hint")
			}
			if e.keySet {
				hint = t("backup_keep_secret")
			}
			input("key", label, hint, &e.key, true)
		}
		if e.method.KeyURL != "" {
			b := ui.ButtonBase().Key("key-link").Label(t("provider_get_key")).Style(style.Cursor(style.CursorPointer), style.AlignSelf(style.Start)).OnClick(func() {
				if m.Live {
					c.OpenURL(e.method.KeyURL)
				} else {
					settings.PreviewNotice(c)
				}
			})
			b.Children(func() { ui.Text(t("provider_get_key")).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.Link)) })
		}
		if e.billsByRate() {
			label := t("provider_billing_rate")
			kit.Field(c, "billing-rate", label, t("provider_billing_rate_hint"), func() { billingRateInput(c, e, label) })
		}
		if e.method.OAuth != ([4]string{}) || !e.login() {
			// A disclosure: the chevron after the label turns down while the settings show.
			label, chevron := t("provider_oauth_advanced"), icons.ChevronRight
			if e.advanced {
				chevron = icons.ChevronDown
			}
			kit.GhostLook(c, ui.ButtonBase().Key("advanced").Label(label).Expanded(e.advanced), false).Style(style.Height(28), style.PaddingX(4), style.Gap(4), style.AlignSelf(style.Start)).Children(func() {
				ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
				ui.Icon(chevron).Style(style.FontSize(14), style.TextColor(theme.Of(c).MutedForeground))
			}).OnClick(func() {
				defer m.updateEditor()
				e.advanced = !e.advanced
				// Opening starts a channel without headers on an empty row;
				// saving skips rows left empty.
				if e.advanced && len(e.headers) == 0 {
					e.headers = []header{{}}
				}
			})
			if e.advanced {
				for i, k := range []string{"provider_oauth_catalog_version", "provider_oauth_user_agent", "provider_oauth_editor_version", "provider_oauth_editor_plugin_version"} {
					// Only the settings this sign-in has.
					if e.method.OAuth[i] != "" {
						input(k, t(k), "", &e.oauth[i], false)
					}
				}
				// An API-key channel's own request headers; sign-ins keep their client identity.
				if !e.login() {
					// A row a header, as the MCP editor's: its name, its value
					// and its removal; Add header is the + beside the title.
					ui.Column().Key("headers").Style(style.Gap(8)).Children(func() {
						ui.Row().Key("title").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
							ui.Text(t("provider_headers")).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).PopoverForeground))
							kit.Action(c, icons.Plus, t("mcp_add_header"), e.saving).Key("add").Style(style.Size(24, 24)).OnClick(func() { e.headers = append(e.headers, header{}); m.updateEditor() })
						})
						ui.Column().Key("rows").Style(style.Gap(6)).Children(func() {
							for i := range e.headers {
								ui.Row().Key([2]int{e.headersRemoved, i}).Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									ui.TextInput(draft(&e.headers[i].Name)).Key("name").Label(t("provider_headers")+" "+t("mcp_slot_name")).Placeholder(t("mcp_slot_name")).Style(style.Grow(2), style.Basis(0), style.MinWidth(0), style.Font("monospace")).Disabled(e.saving)
									ui.TextInput(draft(&e.headers[i].Value)).Key("value").Label(t("provider_headers")+" "+t("mcp_slot_value")).Placeholder(t("mcp_slot_value")).Style(style.Grow(3), style.Basis(0), style.MinWidth(0), style.Font("monospace")).Disabled(e.saving)
									kit.Action(c, icons.Close, t("settings_delete"), e.saving).Key("remove").OnClick(func() {
										e.headers = slices.Delete(e.headers, i, i+1)
										e.headersRemoved++
										m.updateEditor()
									})
								})
							}
						})
					})
				}
			}
		}
		// When adding a new OAuth channel, models cannot be queried before sign-in.
		// Hide the empty models section and show a clean hint; models appear when editing.
		if e.login() && e.editing == "" {
			kit.Alert(c, "oauth-models-hint", kit.Info, t("provider_oauth_auto_models_hint"), nil)
		}
	})
}

func providerModels(c *ui.Context, m *Controller, e *providerEditor) {
	t := func(k string) string { return i18n.T(c, k) }
	ui.Column().Key("model-settings").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		filter := draft(&e.modelQuery)
		ui.Row().Key("models-heading").Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
			count := ui.NewMemo(func() int { e.discovered.Get(); return len(e.models) })
			ui.Dynamic(func() {
				n := count.Get()
				ui.Row().Style(style.Gap(6), style.Grow(1), style.Align(style.Center)).Label(i18n.T(c, "provider_model_count", "count", n)).Children(func() {
					ui.Icon(icons.Cpu).Style(style.FontSize(16), style.TextColor(theme.Of(c).MutedForeground))
					ui.Text(t("provider_models")).Style(style.FontSize(kit.RowFont))
					kit.Tag(c, strconv.Itoa(n))
				})
			})
			ui.Dynamic(func() {
				pending := e.discovering.Get()
				label := t("provider_discover")
				if e.probing {
					label = t("provider_querying")
				}
				if pending {
					kit.BusyAction(c, label).Key("discover")
				} else {
					kit.Action(c, icons.Reload, label, e.probing).Key("discover").OnClick(func() {
						if e.probing || !e.login() && !requireProviderCatalog(c, m, e.owner) {
							return
						}
						if m.Live && m.ProviderActions.Discover != nil {
							e.probing = true
							e.discovering.Set(true)
							generation := e.generation
							draft := settings.ProviderDraft{Channel: preview.Channel{Node: e.owner, Group: e.group, Targets: slices.Clone(e.targets), TargetIDs: maps.Clone(e.targetIDs), TargetRevisions: maps.Clone(e.targetRevisions), ID: e.id, API: e.current().API, Endpoint: e.channelEndpoint(), Method: e.current().ID, APIVersion: strings.TrimSpace(e.apiVersion), Region: strings.TrimSpace(e.region), Project: strings.TrimSpace(e.project), Location: strings.TrimSpace(e.location)}, Key: e.keyUpdate(), OAuth: e.oauth, ExpectedRevision: e.revision, EditorGeneration: generation, Group: e.group, Targets: slices.Clone(e.targets), TargetRevisions: maps.Clone(e.targetRevisions)}
							m.ProviderActions.Discover(draft, func(models []preview.ChannelModel) {
								if e.generation != generation || !e.open {
									return
								}
								e.probing = false
								e.mergeDiscovered(models)
								e.discovering.Set(false)
								if len(models) > 0 {
									e.discovered.Notify()
								}
							})
							return
						}
						// The preview's listing: Discovered merged in, manual models
						// and the default kept.
						for _, x := range preview.Discovered {
							if !slices.ContainsFunc(e.models, func(d *modelDraft) bool { return d.id == x.ID }) {
								e.models = append(e.models, draftsOf([]preview.ChannelModel{x})...)
							}
						}
						kit.Toast(c, kit.Done, t("provider_discovered_preview"))
						e.discovered.Notify()
					})
				}
			})
			settings.IconButton(c, "add-model", icons.Plus, t("provider_add_model"), false, e.saving).Disabled(func() bool { return e.saving || e.discovering.Get() }).OnClick(func() {
				if !requireProviderCatalog(c, m, e.owner) {
					return
				}
				// A model typed in starts with the tags a save gives it.
				filter.Set("")
				e.models = append(e.models, &modelDraft{open: true, focusID: true})
				e.discovered.Notify()
			})
		})
		label := t("model_library_query")
		ui.SearchField(filter).Key("model-search").Label(label).Placeholder(label).Style(style.Width(style.Fill))
		// Discovery merges into the same draft. Its address stays stable
		// when the user edits an ID or removes an earlier model.
		selection := ui.NewSignal(struct{}{})
		defaults := ui.NewSelector(ui.NewMemo(func() *modelDraft {
			selection.Get()
			e.discovered.Get()
			if e.def >= 0 && e.def < len(e.models) {
				return e.models[e.def]
			}
			return nil
		}))
		matches := ui.NewMemoFunc(func() []*modelDraft {
			e.discovered.Get()
			query := strings.ToLower(strings.TrimSpace(filter.Get()))
			rows := make([]*modelDraft, 0, len(e.models))
			for _, d := range e.models {
				// Keep the row mounted while the user edits the ID that matched.
				if !d.open || d.matchedQuery != query {
					d.matchedQuery = ""
				}
				if query == "" || d.matchedQuery == query || strings.Contains(strings.ToLower(d.id), query) || strings.Contains(strings.ToLower(d.model.Name), query) {
					if d.open {
						d.matchedQuery = query
					}
					rows = append(rows, d)
				}
			}
			return rows
		}, slices.Equal)
		empty := ui.NewMemo(func() string {
			if len(matches.Get()) != 0 {
				return ""
			}
			if strings.TrimSpace(filter.Get()) != "" {
				return "model_library_no_results"
			}
			return "provider_models_empty"
		})
		ui.Dynamic(func() {
			if key := empty.Get(); key != "" {
				settings.ModalList(c, "models", "", "", t(key), 0, nil, nil)
				return
			}
			settings.ModalList(c, "models", "", "", "", len(e.models), func() {
				ui.For(matches, func(d *modelDraft) *modelDraft { return d }, func(d *modelDraft) {
					title := ui.NewMemo(func() string {
						e.discovered.Get()
						if d.id == d.model.ID && d.model.Name != "" {
							return d.model.Name
						}
						return d.id
					})
					ui.Dynamic(func() {
						providerModel(c, m, e, d, title.Get(), defaults.Is(d), selection.Notify)
					})
				})
			}, nil)
		})
	})
}

// billingRateInput is the rate's number input with % at its end, marked
// invalid while the text is not a rate; the draft stays as typed. MyGo has
// no trailing input slot, so the sign sits over the input's end padding as
// SecretInput's reveal button does, passing pointer input to the field.
func billingRateInput(c *ui.Context, e *providerEditor, label string) {
	value := draft(&e.billingRate)
	ui.Box().Key("billing-rate").Style(style.Width(style.Fill)).Children(func() {
		ui.TextInput(value).Key("input").Label(label+" (%)").Placeholder(formatBillingRate(nil)).Invalid(func() bool { _, valid := parseBillingRate(value.Get()); return !valid }).Style(style.PaddingEnd(32), style.Width(style.Fill)).Disabled(e.saving)
		ui.Row().Key("unit").Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Right(12), style.Align(style.Center)).IgnoreInput(true).Children(func() {
			ui.Text("%").Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground))
		})
	})
}

// providerTargets is the form's host choice: one multi-select dropdown of
// every host, the channel's own host checked and fixed, the others toggled
// as copy destinations. It shows only for an auth that can be copied and
// while another host can be chosen; otherwise the channel stays where it is.
func providerTargets(c *ui.Context, m *Controller, e *providerEditor) {
	hosts := e.targetHosts(m)
	if providerAuthAllowsMultipleTargets(e.auth()) && slices.ContainsFunc(hosts, func(host settings.ProviderHost) bool {
		return host.Node != e.owner && (host.Connected || slices.Contains(e.targets, host.Node))
	}) {
		providerHostSelect(c, hosts, e)
	}
}

func providerHostSelect(c *ui.Context, hosts []settings.ProviderHost, e *providerEditor) {
	label := i18n.T(c, "provider_hosts")
	selection := ui.NewSignal(struct{}{})
	display := func() string {
		selection.Get()
		names := make([]string, 0, len(e.targets)+1)
		for _, host := range hosts {
			if host.Node == e.owner || slices.Contains(e.targets, host.Node) {
				names = append(names, settings.ProviderHostName(c, host))
			}
		}
		return strings.Join(names, ", ")
	}
	const id = "provider-hosts"
	kit.Field(c, "hosts", label, "", func() {
		kit.MenuButton(c, id, func(b ui.Element) {
			kit.SelectTrigger(c, b.Label(label).Disabled(e.saving), display, func() bool { return false }, func() bool { return kit.MenuOpen(c, id) }).Style(style.Width(style.Fill))
		}, func(menu *kit.Menu) {
			for _, host := range hosts {
				owner := host.Node == e.owner
				selected := owner || slices.Contains(e.targets, host.Node)
				item := menu.Item(settings.ProviderHostName(c, host)).Icon(icons.Platform(host.Platform)).Checked(selected).Disabled(owner || !host.Connected && !selected)
				if !host.Connected {
					item.Trailing(i18n.T(c, "connections_offline"))
				}
				if item.Chosen() && !owner {
					e.toggleCopyTarget(host.Node)
					selection.Notify()
					kit.OpenMenu(c, id, true)
				}
			}
		}, kit.MenuOptions{CheckRight: true, MaxHeight: 320, Match: true})
	})
}

// providerModel is the model's title, Default, its check to make it the
// default and its removal; open, its ID, context limit and reasoning efforts.
func providerModel(c *ui.Context, m *Controller, e *providerEditor, row *modelDraft, title string, selected bool, changedDefault func()) {
	p := theme.Of(c)
	t := func(k string) string { return i18n.T(c, k) }
	if title == "" {
		title = t("provider_new_model")
	}
	meta := ""
	if selected {
		meta = t("provider_model_default")
	}
	settings.ListRow{Meta: meta, Expanded: &row.open, OnClick: func() {
		row.open = !row.open
	},
		Trailing: func() {
			tip := t("provider_set_default")
			if selected {
				tip = t("provider_default")
			}
			b := kit.Action(c, icons.Check, tip, selected).Key("default").Disabled(func() bool { return e.saving || e.discovering.Get() })
			if selected {
				b.Style(style.TextColor(p.Success), style.Opacity(1))
			}
			b.OnClick(func() {
				if i := slices.Index(e.models, row); i >= 0 {
					e.def = i
					changedDefault()
				}
			})
		},
		Remove: func() {
			i := slices.Index(e.models, row)
			if e.probing || i < 0 {
				return
			}
			e.models = slices.Delete(e.models, i, i+1)
			defer e.discovered.Notify()
			switch {
			case e.def == i:
				e.def = 0
			case e.def > i:
				e.def--
			}
		}, RemoveLabel: t("settings_delete"),
		Content: func() {
			ui.Column().Style(style.Width(style.Fill)).Disabled(e.discovering).DimDisabled(false).Children(func() {
				// Draft addresses survive discovery appends. Rebind only when
				// the catalog changed fields outside the capability controls.
				version := ui.NewMemo(func() uint64 { e.discovered.Get(); return row.formVersion })
				ui.Dynamic(func() {
					version.Get()
					row.pending = e.saving
					e.lookupModelCapabilities(c, m, row)
					modelForm(c, row, e.current().API)
				})
			})
		},
	}.Render(c, row, title)
}

// modelForm is the model ID, the context limit with its common sizes, and the
// reasoning efforts with the default. An Azure OpenAI model is named by its
// deployment.
func modelForm(c *ui.Context, d *modelDraft, api string) {
	p := theme.Of(c)
	t := func(k string) string { return i18n.T(c, k) }
	name := t("provider_model_id")
	if api == "azure_open_ai" {
		name = t("provider_deployment_id")
	}
	ui.Column().Key("model-form").Style(style.Gap(16)).Children(func() {
		kit.Field(c, "id", name, "", func() {
			input := ui.TextInput(draft(&d.id, d.changedCapabilities)).Key("input").Label(name).Placeholder(t("form_model_hint")).Style(style.Width(style.Fill)).Disabled(d.pending)
			if d.focusID {
				d.focusID = false
				input.AutoFocus().ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Center})
			}
		})
		// The label with the common sizes at its right, the input under
		// them at full width.
		context := draft(&d.context)
		ui.Column().Key("context").Style(style.Gap(8)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(t("provider_context")).Style(style.FontSize(kit.RowFont), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true), style.TextColor(p.PopoverForeground))
				for _, n := range []int{128000, 200000, 400000, 1000000} {
					s := strconv.Itoa(n)
					b := kit.Ghost(c, tokens(c, n), d.context == s).Key(n).Style(style.Height(24), style.PaddingX(8), style.BorderWidth(1), style.BorderColor(p.Border), style.Shrink(0)).Disabled(d.pending)
					b.Children(func() { ui.Text(tokens(c, n)).Style(style.FontSize(kit.CaptionFont)) }).OnClick(func() { context.Set(s) })
				}
			})
			ui.TextInput(context).Key("input").Label(t("provider_context")).Placeholder(t("form_tokens_hint")).Style(style.Width(style.Fill)).Disabled(d.pending)
		})
		capabilityForm(c, d, api)
		effortsForm(c, d)
	})
}

// effortsForm is the model's reasoning efforts as tags in one field, an
// input after them: Enter or a comma adds what it holds, Backspace in it
// empty removes the last, and each tag has its removal. A click on a tag
// makes it the default, which shows in the primary tint and stays the
// effort it was as others go. CrychicUI's TagInput has neither a default
// nor a tag's own removal, and takes its input apart from its tags.
func effortsForm(c *ui.Context, d *modelDraft) {
	t := func(k string) string { return i18n.T(c, k) }
	tags := ui.NewSignal(struct{}{})
	// add takes a typed effort; it reports whether the input may clear.
	add := func(text string) bool {
		x := strings.TrimSpace(text)
		switch {
		case x == "":
			return true
		case slices.Contains(d.efforts, x):
			kit.Toast(c, kit.Failed, t("provider_effort_invalid"))
			return false
		}
		d.efforts = append(d.efforts, x)
		tags.Notify()
		return true
	}
	remove := func(j int) {
		defer tags.Notify()
		d.efforts = slices.Delete(d.efforts, j, j+1)
		if d.def > j {
			d.def--
		}
		if d.def >= len(d.efforts) {
			d.def = 0
		}
	}
	kit.Field(c, "efforts", t("provider_efforts"), "", func() {
		field := ui.Row().Key("field").Style(style.Width(style.Fill), style.Wrap(true), style.GapX(6), style.GapY(6), style.Align(style.Center), style.BorderWidth(1))
		field.Style(style.Dynamic(func() style.Attr {
			th := c.Theme()
			return style.Of(style.Padding(th.Space(1.5), th.Space(2.5)), style.Radius(th.Radius), style.Background(th.Surface), style.BorderColor(th.Border), style.FocusWithin(style.BorderColor(theme.Of(c).Ring)))
		}))
		field.Children(func() {
			ui.Dynamic(func() {
				tags.Get()
				for j, x := range d.efforts {
					effortTag(c, j, x, j == d.def, d.pending, func() { d.def = j; tags.Notify() }, func() { remove(j) })
				}
			})
			text := draft(&d.effort)
			in := ui.TextInput(text)
			in.Key("input").Label(t("provider_effort_placeholder")).Placeholder(t("provider_effort_placeholder")).Style(style.Grow(1), style.MinWidth(120), style.Padding(0), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent)).Disabled(d.pending)
			in.OnTextKey(func(k ui.TextKey) bool {
				switch {
				case k.Key == ui.KeyEnter && k.Mods == 0:
					if add(k.Text()) {
						k.SetText("")
					}
					return true
				case k.Key == ui.KeyBackspace && k.Text() == "" && len(d.efforts) > 0:
					remove(len(d.efforts) - 1)
					return true
				}
				return false
			})
			in.OnChange(func() {
				if typed, ok := strings.CutSuffix(text.Peek(), ","); ok {
					if add(typed) {
						typed = ""
					}
					text.Set(typed)
				}
			})
		})
	})
}

// effortTag is one effort in the efforts field: its name, a click on which
// makes it the default, and beside it its removal, two buttons in one
// pill.
func effortTag(c *ui.Context, j int, name string, isDefault, pending bool, choose, remove func()) {
	p := theme.Of(c)
	tip := i18n.T(c, "provider_set_default")
	if isDefault {
		tip = i18n.T(c, "provider_effort_default")
	}
	pill := ui.Row().Key(j).Style(style.Height(24), style.PaddingEnd(2), style.Radius(999), style.Align(style.Center), style.Shrink(0), style.TextColor(p.Foreground))
	pill.Children(func() {
		b := ui.ButtonBase().Key("choose").Label(name+" · "+tip).Style(style.Height(24), style.PaddingStart(8), style.PaddingEnd(2), style.Gap(2), style.Align(style.Center), style.Cursor(style.CursorPointer)).Disabled(pending).AccessSelected(isDefault)
		kit.Tooltip(c, b, tip)
		b.OnClick(choose).Children(func() {
			if isDefault {
				ui.Icon(icons.Check).Style(style.FontSize(12), style.Shrink(0))
			}
			ui.Text(name).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
		})
		switch {
		case isDefault:
			pill.Style(style.Background(p.Primary.Alpha(0.14)), style.TextColor(p.Primary))
		default:
			pill.Style(style.Background(p.Muted), style.Hover(style.Background(p.Hover)))
		}
		kit.IconButton(c, icons.Close, i18n.T(c, "settings_delete"), 20, false).Key("remove").Disabled(pending).OnClick(remove)
	})
}

// inputLabels name ModelInputs' kinds in the capability form, by i18n key.
var inputLabels = map[string]string{"text": "provider_cap_text", "image": "media_image", "video": "media_video",
	"audio": "provider_cap_audio_input", "pdf": "provider_cap_pdf"}

// setInput ticks or clears an input kind. An unknown list first takes the
// inputs it stood for, so the other kinds stay as shown; Vision follows
// the image input.
func (d *modelDraft) setInput(kind string, on bool) {
	x := &d.model
	inputs := []string{}
	for _, k := range viewmodel.ModelInputs {
		if k == kind && on || k != kind && x.AcceptsInput(k) {
			inputs = append(inputs, k)
		}
	}
	x.Inputs = inputs
	x.Vision = x.AcceptsInput("image")
}

// capabilityForm edits inputs, functions and generation routes. The catalog
// owns native outputs independently of these overrides.
func capabilityForm(c *ui.Context, d *modelDraft, api string) {
	// The lookup timer and every ID edit also notify capabilities. Only
	// changes visible in the checkboxes and catalog hint need a new form.
	type controls struct {
		custom, unknown, tools, reasoning bool
		inputs                            [len(viewmodel.ModelInputs)]bool
		image, video, speech              bool
	}
	state := ui.NewMemo(func() controls {
		d.observeCapabilities()
		x := &d.model
		v := controls{
			custom:  x.CustomCapabilities,
			unknown: !x.CustomCapabilities && x.Inputs == nil && strings.TrimSpace(d.id) != "",
			tools:   x.Tools, reasoning: x.Reasoning,
			image:  slices.Contains(x.Generates, viewmodel.GenerateImage) || slices.Contains(x.Generates, viewmodel.GenerateImageTool),
			video:  slices.Contains(x.Generates, viewmodel.GenerateVideo),
			speech: slices.Contains(x.Generates, viewmodel.GenerateSpeech),
		}
		for i, kind := range viewmodel.ModelInputs {
			v.inputs[i] = x.AcceptsInput(kind)
		}
		return v
	})
	ui.Dynamic(func() { state.Get(); capabilityFields(c, d, api) })
}
func capabilityFields(c *ui.Context, d *modelDraft, api string) {
	p := theme.Of(c)
	t := func(k string) string { return i18n.T(c, k) }
	x := &d.model
	check := func(group, key, name string, on *bool, apply ...func(bool)) {
		value := draft(on, func() {
			x.CustomCapabilities = true
			for _, set := range apply {
				set(*on)
			}
			d.changedCapabilities()
		})
		ui.Checkbox(value, t(name)).Key(key).Label(t(group) + " " + t(name)).Disabled(d.pending)
	}
	input := func(kind string) {
		on := x.AcceptsInput(kind)
		check("provider_cap_input", "input-"+kind, inputLabels[kind], &on, func(v bool) { d.setInput(kind, v) })
	}
	generates := func(key, name string, on bool, set func(bool)) { check("provider_cap_generates", key, name, &on, set) }
	toggle := func(value string) func(bool) {
		return func(on bool) {
			x.Generates = slices.DeleteFunc(x.Generates, func(v string) bool { return v == value })
			if on {
				x.Generates = append(x.Generates, value)
			}
		}
	}
	// A group is a row of the capability table: its label in the first
	// column, sized to the longest, with its tooltip, and its boxes beside it.
	group := func(key, tip string, boxes func()) {
		label := ui.Text(t(key)).Key(key+"-label").Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.SingleLine(true), style.AlignSelf(style.Center))
		if tip != "" {
			kit.Tooltip(c, label, t(tip))
		}
		ui.Row().Key(key).Style(style.Wrap(true), style.GapX(16), style.GapY(6), style.Align(style.Center), style.MinWidth(0)).Children(boxes)
	}
	ui.Column().Key("capabilities").Style(style.Gap(8)).Children(func() {
		// The heading with Follow catalog at its right, which wraps under it
		// in a narrow form.
		ui.Row().Key("head").Style(style.Wrap(true), style.GapX(12), style.GapY(6), style.Align(style.Center)).Children(func() {
			ui.Text(t("provider_capabilities")).Key("heading").Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.TextColor(p.PopoverForeground))
			ui.Row().Key("follow").Style(style.Gap(8), style.Align(style.Center), style.Shrink(0)).Children(func() {
				follow := !x.CustomCapabilities
				label := ui.Text(t("provider_cap_follow_catalog")).Key("label").Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
				if follow && x.Inputs == nil && strings.TrimSpace(d.id) != "" {
					kit.Tooltip(c, label, t("provider_cap_catalog_unknown"))
				}
				ui.Switch(draft(&follow, func() {
					if follow {
						d.followCatalog()
					} else {
						x.CustomCapabilities = true
					}
					d.changedCapabilities()
				}), "").Key("switch").Label(t("provider_cap_follow_catalog")).Disabled(d.pending)
			})
		})
		// The form's surface, not the window's, under the unchecked boxes.
		ui.Themed(func() *ui.Theme {
			surface := *c.Theme()
			surface.Background = style.Transparent
			return &surface
		}).Style(style.Background(style.Transparent)).Children(func() {
			ui.Box().Style(style.Columns(style.Tracks(style.FitContent(), style.Fr(1))), style.GapX(16), style.GapY(10)).Children(func() {
				// Inputs are what the model accepts, not what every protocol
				// and attachment kind sends.
				group("provider_cap_input", "provider_cap_input_hint", func() {
					for _, kind := range viewmodel.ModelInputs {
						input(kind)
					}
				})
				group("provider_cap_functions", "", func() {
					check("provider_cap_functions", "tools", "provider_cap_tools", &x.Tools)
					check("provider_cap_functions", "reasoning", "provider_cap_reasoning", &x.Reasoning)
				})
				group("provider_cap_generates", "", func() {
					// The image route follows the model's output kind and the
					// provider protocol, rather than treating a tool as an endpoint.
					image := slices.Contains(x.Generates, viewmodel.GenerateImage) || slices.Contains(x.Generates, viewmodel.GenerateImageTool)
					generates("image", "media_image", image, func(on bool) {
						toggle(viewmodel.GenerateImage)(false)
						toggle(viewmodel.GenerateImageTool)(false)
						if on {
							kind := d.imageGeneration(api)
							d.hosted = kind == viewmodel.GenerateImageTool
							toggle(kind)(true)
						}
					})
					generates("video", "media_video", slices.Contains(x.Generates, viewmodel.GenerateVideo), toggle(viewmodel.GenerateVideo))
					generates("speech", "media_speech", slices.Contains(x.Generates, viewmodel.GenerateSpeech), toggle(viewmodel.GenerateSpeech))
				})
			})
		})
	})
}
