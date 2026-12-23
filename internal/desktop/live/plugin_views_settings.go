package live

import (
	"context"
	"errors"
	"slices"
	"strconv"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type pluginSchemaSettings struct {
	owner     *Runtime
	source    protocol.PluginReference
	reference protocol.PluginReference
	locale    string
	ctx       context.Context
	cancel    context.CancelFunc
	state     protocol.PluginSettingsState
	fields    []viewmodel.Setting
	secrets   map[string]int
	loading   bool
	pending   bool
	failure   error
}

func (r *Runtime) activeFailedPluginSettingsView() *pluginMountedView {
	state := r.pluginViews
	if state == nil || state.closed || r.App.Page != shell.SettingsPage {
		return nil
	}
	entry := state.settings[r.App.Settings.Section]
	if !r.pluginSettingsTargetCurrent(entry) || !entry.owner.controller.Connected() {
		return nil
	}
	key := pluginMountKey{scope: pluginScopeIdentity(entry.owner.controller.Target(), entry.scope), role: "settings", name: entry.scope.Package.Name}
	mounted := state.mounts[key]
	if mounted != nil && mounted.failure != nil && mounted.owner == entry.owner && mounted.scope.Package == entry.scope.Package {
		return mounted
	}
	return nil
}

func (r *Runtime) renderPluginSettings(view *ui.Context, entry pluginSettingsEntry) {
	type settingsKey struct {
		owner                       *Runtime
		reference                   protocol.PluginReference
		status, locale              string
		connected, current, enabled bool
	}
	ui.DynamicOn(func() settingsKey {
		r.App.Observe()
		next := r.pluginViews.settings[entry.section]
		return settingsKey{next.owner, next.scope.Package, next.status, r.packageLocale(), next.owner != nil && next.owner.controller.Connected(), r.pluginSettingsTargetCurrent(next), next.info.Summary.Enabled}
	}, func(k settingsKey) {
		if k.owner != nil || k.status != "" {
			r.mountPluginSettings(view, r.pluginViews.settings[entry.section])
		}
	})
}
func (r *Runtime) mountPluginSettings(view *ui.Context, entry pluginSettingsEntry) {
	page := entry.info.Extension.SettingsPage
	model := r.App.Settings.Model
	render := func() {
		status := entry.status
		if status == "" && (entry.owner == nil || !entry.owner.controller.Connected()) {
			status = "plugins_view_offline"
		}
		if status != "" {
			kit.Result(view, kit.ResultProps{Title: i18n.T(view, status), Card: true})
			return
		}
		if !r.pluginSettingsTargetCurrent(entry) {
			return
		}
		r.renderPluginSettingsContent(view, entry)
		settings.PackageConfigurationDialog(view, model)
	}
	if page.FullWidth {
		render()
		return
	}
	description := stringValue(entry.info.Summary.Description)
	if entry.info.Extension.Description != nil {
		description = pluginNavigation(*entry.info.Extension.Description, r.packageLocale())
	}
	kit.SettingsPage(view, entry.section, kit.PageWidth, pluginNavigation(page.Navigation, r.packageLocale()), description, render)
}

func (r *Runtime) renderPluginSettingsContent(view *ui.Context, entry pluginSettingsEntry) {
	page := entry.info.Extension.SettingsPage
	if page.EnabledControl {
		enabled := ui.NewSignal(entry.info.Summary.Enabled)
		kit.Card(view, func() {
			kit.Row(view, "plugin-enabled", i18n.T(view, "plugins_enabled"), "", func() {
				ui.Switch(enabled, "").Label(i18n.T(view, "plugins_enabled")).Disabled(!entry.owner.controller.Connected()).OnChange(func() {
					current, exists := r.pluginViews.settings[entry.section]
					if exists && current.owner == entry.owner && current.scope.Package == entry.scope.Package && r.pluginSettingsTargetCurrent(current) {
						entry.owner.togglePackage(entry.info.Summary.Name, enabled.Peek())
					}
				})
			})
		})
	}
	if page.Entry == nil {
		if entry.info.Settings != nil {
			r.renderPluginSchema(view, entry)
		}
		return
	}
	r.presentPluginView(view, entry.owner, entry.info, entry.scope, "settings", func(mounted *pluginMountedView) {
		if !r.renderMountedPlugin(view, mounted) {
			if mounted != nil && mounted.failure != nil {
				key := "plugins_view_load_failed"
				if faultCode(mounted.failure) == protocol.ErrorCodePermissionDenied {
					key = "permission_denied"
				}
				kit.Result(view, kit.ResultProps{Title: i18n.T(view, key), Card: true})
				return
			}
			ui.Box().Style(sty.Width(sty.Fill))
		}
	})
}

func rootPluginSchemaCurrent(root *Runtime, section settings.Section, schema *pluginSchemaSettings) bool {
	if root.pluginViews == nil || root.pluginViews.closed || root.pluginViews.schemas[section] != schema ||
		schema.ctx.Err() != nil || schema.locale != root.packageLocale() {
		return false
	}
	entry, exists := root.pluginViews.settings[section]
	return exists && entry.owner == schema.owner && root.pluginSettingsTargetCurrent(entry) &&
		(entry.scope.Package == schema.reference || entry.scope.Package == schema.source)
}

func (r *Runtime) closePluginSchema(section settings.Section, schema *pluginSchemaSettings) {
	schema.cancel()
	for index := range schema.fields {
		if schema.fields[index].Kind == "secret" {
			schema.fields[index].Value = ""
		}
	}
	delete(r.pluginViews.schemas, section)
}

func (r *Runtime) ensurePluginSchema(view *ui.Context, entry pluginSettingsEntry) *pluginSchemaSettings {
	root := r.localRuntime()
	schema := root.pluginViews.schemas[entry.section]
	if schema != nil && rootPluginSchemaCurrent(root, entry.section, schema) {
		return schema
	}
	if schema != nil {
		root.closePluginSchema(entry.section, schema)
	}
	if !entry.owner.controller.Connected() {
		return nil
	}
	ctx, cancel := context.WithCancel(entry.owner.ctx)
	schema = &pluginSchemaSettings{
		owner: entry.owner, source: entry.scope.Package, reference: entry.scope.Package, locale: root.packageLocale(),
		ctx: ctx, cancel: cancel, secrets: map[string]int{}, loading: true,
	}
	root.pluginViews.schemas[entry.section] = schema
	if !entry.owner.async(func() {
		output, err := entry.owner.controller.Do(ctx, protocol.Command{Kind: "read_plugin_settings", Data: protocol.CommandReadPluginSettingsPayload{Package: schema.reference}})
		state, valid := detail[protocol.PluginSettingsState](output.Data)
		if err == nil && (!valid || output.Kind != "plugin_settings" || state.Package != schema.reference) {
			err = errors.New("unexpected plugin settings response")
		}
		var models protocol.PluginModelsCatalog
		if err == nil {
			for _, property := range entry.info.Settings.Properties {
				if !property.Model {
					continue
				}
				output, err = entry.owner.controller.Do(ctx, protocol.Command{Kind: "list_plugin_models"})
				models, valid = detail[protocol.PluginModelsCatalog](output.Data)
				if err == nil && (!valid || output.Kind != "plugin_models") {
					err = errors.New("unexpected plugin model catalog response")
				}
				break
			}
		}
		root.enqueue(func(current *ui.Context) {
			if !rootPluginSchemaCurrent(root, entry.section, schema) {
				return
			}
			schema.loading, schema.failure = false, err
			if err != nil {
				entry.owner.reportKeys(current, err, "plugins_failed", "plugins_settings_conflict", "plugins_unknown")
				return
			}
			schema.state = state
			schema.fields = packageSettingsFields(entry.info.Settings, state, schema.locale, models)
		})
	}) {
		root.closePluginSchema(entry.section, schema)
		return nil
	}
	return schema
}

func (r *Runtime) renderPluginSchema(view *ui.Context, entry pluginSettingsEntry) {
	schema := r.ensurePluginSchema(view, entry)
	if schema == nil {
		return
	}
	r.bindPluginSchema(view, entry, schema)
}

func (r *Runtime) bindPluginSchema(view *ui.Context, entry pluginSettingsEntry, schema *pluginSchemaSettings) {
	type schemaKey struct {
		loading, pending, failed, connected bool
		reference                           protocol.PluginReference
	}
	state := ui.NewMemo(func() schemaKey {
		r.App.Observe()
		return schemaKey{schema.loading, schema.pending, schema.failure != nil, entry.owner.controller.Connected(), schema.reference}
	})
	ui.Dynamic(func() { state.Get(); r.mountPluginSchema(view, entry, schema) })
}
func (r *Runtime) mountPluginSchema(view *ui.Context, entry pluginSettingsEntry, schema *pluginSchemaSettings) {
	if schema.loading {
		kit.Busy(view)
		return
	}
	if schema.failure != nil {
		key := "plugins_settings_read_failed"
		if faultCode(schema.failure) == protocol.ErrorCodePermissionDenied {
			key = "permission_denied"
		}
		kit.Result(view, kit.ResultProps{Title: i18n.T(view, key), Card: true})
		return
	}
	disabled := schema.pending || !entry.owner.controller.Connected()
	for index := range schema.fields {
		field := &schema.fields[index]
		if settings.PluginEffortShown(schema.fields, *field) {
			continue
		}
		label := field.Title
		kit.Field(view, field.Name, label, "", func() {
			switch field.Kind {
			case "bool":
				value := ui.NewSignal(field.Value == "true")
				ui.Switch(value, "").Label(label).Disabled(disabled).OnChange(func() { field.Value = strconv.FormatBool(value.Peek()) })
			case "choice":
				value := ui.NewSignal(field.Value)
				kit.Select(view, field.Name, label, value, field.Options, disabled).Style(sty.Width(sty.Fill))
				ui.Watch(value.Get, func(next, _ string) { field.Value = next })
			case "model":
				settings.PluginModelField(view, schema.fields, field, entry.owner.modelOptions(), label, disabled)
			case "secret":
				action := ui.NewSignal(schema.secrets[field.Name])
				if field.Set {
					kit.Segmented(view, field.Name, action, []string{i18n.T(view, "plugins_settings_keep"), i18n.T(view, "plugins_settings_replace"), i18n.T(view, "plugins_settings_clear")}, kit.SegmentedProps{Block: true}).Label(label).Disabled(disabled).OnChange(func() { schema.secrets[field.Name] = action.Peek() })
				}
				ui.DynamicOn(action.Get, func(choice int) {
					if !field.Set || choice == 1 {
						value := ui.NewSignal(field.Value)
						ui.TextInput(value).Password(true).Key(field.Name).Label(label).Style(sty.Width(sty.Fill)).Disabled(disabled).OnChange(func() { field.Value = value.Peek() })
					} else {
						key := "plugins_settings_configured"
						if choice == 2 {
							key = "plugins_settings_clear_effect"
						}
						ui.Text(func() string { return i18n.T(view, key) }).Style(sty.FontSize(kit.RowFont), sty.TextColor(func() sty.Color { return theme.Of(view).MutedForeground }))
					}
				})
			default:
				value := ui.NewSignal(field.Value)
				ui.TextInput(value).Key(field.Name).Label(label).Style(sty.Width(sty.Fill)).Disabled(disabled).OnChange(func() { field.Value = value.Peek() })
			}
		})
	}
	// PrimaryBusy also draws the label, which the bare Primary left out.
	kit.PrimaryBusy(view, i18n.T(view, "settings_save"), !entry.owner.controller.Connected(), schema.pending).Key("save").OnClick(func() {
		if schema.pending || !entry.owner.controller.Connected() || !rootPluginSchemaCurrent(r.localRuntime(), entry.section, schema) {
			return
		}
		schema.pending = true
		r.App.Notify()
		entry.owner.savePackageSettings(entry.info, schema.state, slices.Clone(schema.fields), schema.secrets, func(state protocol.PluginSettingsState, saved bool) {
			if !rootPluginSchemaCurrent(r.localRuntime(), entry.section, schema) {
				return
			}
			schema.pending = false
			if !saved {
				return
			}
			schema.source = schema.reference
			schema.state = state
			schema.reference = schema.state.Package
			for index := range schema.fields {
				field := &schema.fields[index]
				if field.Kind == "secret" {
					field.Value, field.Set = "", slices.Contains(schema.state.Keepable, field.Name)
				}
			}
			clear(schema.secrets)
		})
	})
}
