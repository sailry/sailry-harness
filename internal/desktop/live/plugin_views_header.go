package live

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strings"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	desktopplugins "github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type pluginHeaderContent struct {
	Title            *string              `json:"title"`
	Tabs             *pluginHeaderTabs    `json:"tabs"`
	MinContentWidth  float32              `json:"min_content_width"`
	MinContentHeight float32              `json:"min_content_height"`
	Items            []pluginHeaderItem   `json:"items"`
	Actions          []pluginHeaderAction `json:"actions"`
	Filters          []pluginHeaderFilter `json:"filters"`
	FiltersLabel     string               `json:"filters_label"`
}

type pluginHeaderTabs struct {
	ID         string            `json:"id"`
	Items      []json.RawMessage `json:"items"`
	Selected   *string           `json:"selected"`
	MaxWidth   *float32          `json:"max_width"`
	CloseLabel string            `json:"close_label"`
}

type pluginHeaderItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Tone  string `json:"tone"`
}

type pluginHeaderAction struct {
	ID       string                 `json:"id"`
	Label    string                 `json:"label"`
	Icon     string                 `json:"icon"`
	Disabled bool                   `json:"disabled"`
	Menu     []pluginHeaderMenuItem `json:"menu"`
}

type pluginHeaderMenuItem struct {
	ID        string                 `json:"id"`
	Label     string                 `json:"label"`
	Icon      string                 `json:"icon"`
	Separator bool                   `json:"separator"`
	Header    bool                   `json:"header"`
	Enabled   bool                   `json:"enabled"`
	Checked   bool                   `json:"checked"`
	Children  []pluginHeaderMenuItem `json:"children"`
	Shortcut  string                 `json:"shortcut"`
	Value     json.RawMessage        `json:"value"`
}

type pluginHeaderFilter struct {
	ID         string               `json:"id"`
	Label      string               `json:"label"`
	Items      []pluginHeaderChoice `json:"items"`
	Selected   string               `json:"selected"`
	Disabled   bool                 `json:"disabled"`
	Primary    bool                 `json:"primary"`
	Searchable bool                 `json:"searchable"`
	Segmented  bool                 `json:"segmented"`
}

type pluginHeaderChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type pluginHeaderFilterState struct {
	open     bool
	query    string
	value    string
	selected int
}

func decodePluginHeader(body json.RawMessage) (pluginHeaderContent, error) {
	var content pluginHeaderContent
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&content); err != nil {
		return content, err
	}
	if len(content.Items) > 4 || len(content.Actions) > 3 || len(content.Filters) > 8 ||
		math.IsNaN(float64(content.MinContentWidth)) || math.IsInf(float64(content.MinContentWidth), 0) || content.MinContentWidth < 0 ||
		math.IsNaN(float64(content.MinContentHeight)) || math.IsInf(float64(content.MinContentHeight), 0) || content.MinContentHeight < 0 {
		return content, errors.New("invalid plugin header content")
	}
	for _, item := range content.Items {
		if item.Tone != "" && item.Tone != "default" && item.Tone != "success" && item.Tone != "danger" {
			return content, errors.New("invalid plugin header item tone")
		}
	}
	for _, action := range content.Actions {
		if len(action.Menu) > 256 || !validPluginHeaderMenu(action.Menu) {
			return content, errors.New("invalid plugin header menu")
		}
	}
	for _, filter := range content.Filters {
		if filter.ID == "" || len(filter.ID) > 128 || len(filter.Label) > 1024 || len(filter.Items) > 1024 {
			return content, errors.New("invalid plugin header filter")
		}
		for _, item := range filter.Items {
			if len(item.ID) > 512 || len(item.Label) > 4096 {
				return content, errors.New("invalid plugin header filter choice")
			}
		}
	}
	return content, nil
}

func validPluginHeaderMenu(items []pluginHeaderMenuItem) bool {
	for _, item := range items {
		if item.Separator {
			continue
		}
		if strings.TrimSpace(item.Label) == "" {
			return false
		}
		if item.Header {
			continue
		}
		if len(item.Children) > 0 {
			if !validPluginHeaderMenu(item.Children) {
				return false
			}
		} else if item.ID == "" || len(item.ID) > 256 {
			return false
		}
	}
	return true
}

func (r *Runtime) pluginHeaderMount() *pluginMountedView {
	root := r.localRuntime()
	if root.pluginViews == nil {
		return nil
	}
	var key pluginMountKey
	switch root.App.Page {
	case shell.PluginPage:
		entry, exists := root.pluginViews.navigation[root.App.PluginFeature()]
		if !exists {
			return nil
		}
		key = pluginMountKey{scope: pluginScopeIdentity(entry.owner.controller.Target(), entry.scope), role: "navigation", name: entry.scope.Package.Name}
	case shell.SettingsPage:
		entry, exists := root.pluginViews.settings[root.App.Settings.Section]
		if !exists || !root.pluginSettingsTargetCurrent(entry) {
			return nil
		}
		key = pluginMountKey{scope: pluginScopeIdentity(entry.owner.controller.Target(), entry.scope), role: "settings", name: entry.scope.Package.Name}
	default:
		return nil
	}
	mounted := root.pluginViews.mounts[key]
	if mounted == nil || mounted.host == nil || mounted.mounted == nil || !root.pluginViewCurrent(mounted) {
		return nil
	}
	return mounted
}

func (r *Runtime) pluginHeaderKey() shell.PluginHeaderKey {
	if mounted := r.pluginHeaderMount(); mounted != nil && mounted.headerBody != "" {
		return shell.PluginHeaderKey{Generation: mounted.generation, Body: mounted.headerBody, Disconnected: mounted.disconnected}
	}
	return shell.PluginHeaderKey{}
}

func (r *Runtime) activePluginHeader() (*pluginMountedView, pluginHeaderContent) {
	mounted := r.pluginHeaderMount()
	if mounted == nil {
		return nil, pluginHeaderContent{}
	}
	native := mounted.host.Native()
	body := native.HeaderSnapshot()
	if len(body) == 0 {
		return nil, pluginHeaderContent{}
	}
	content, err := decodePluginHeader(body)
	if err != nil {
		return nil, pluginHeaderContent{}
	}
	return mounted, content
}

func (r *Runtime) renderPluginTitle(view *ui.Context) bool {
	mounted, content := r.activePluginHeader()
	if mounted == nil {
		return false
	}
	if content.Tabs != nil && len(content.Tabs.Items) > 0 {
		props, err := json.Marshal([]any{content.Tabs.ID, content.Tabs})
		if err != nil {
			return false
		}
		for _, component := range mounted.components {
			if component.Module == "sailry/ui" && component.Export == "NavigationTabs" {
				element, err := component.Render(view, desktopplugins.NativeElement{
					Module: component.Module, Export: component.Export, Props: props,
				}, func() {}, func(desktopplugins.CallbackRef, json.RawMessage) {})
				if err != nil {
					r.failPluginView(view, mounted, err, "plugin_callback_failed")
				} else if element != (ui.Element{}) && mounted.disconnected {
					element.Disabled(true).DimDisabled(false)
				}
				return err == nil
			}
		}
	}
	if content.Title == nil {
		return false
	}
	ui.Text(*content.Title).Key("plugin-title").Style(sty.FontSize(kit.RowFont), sty.SingleLine(true), sty.Shrink(1), sty.TextColor(func() sty.Color { return theme.Of(view).Foreground }))
	return true
}

func (r *Runtime) emitPluginHeader(mounted *pluginMountedView, identity string) {
	if mounted.host == nil || mounted.ctx.Err() != nil || !r.pluginViewCurrent(mounted) {
		return
	}
	native := mounted.host.Native()
	native.EmitHeaderAction(identity)
}

func (r *Runtime) renderPluginHeader(view *ui.Context) {
	root := r.localRuntime()
	type headerKey struct {
		conversation            string
		session, demo           bool
		mounted                 *pluginMountedView
		body                    string
		disconnected, configure bool
	}
	ui.DynamicOn(func() headerKey {
		root.App.Observe()
		key := headerKey{demo: root.App.Demo(), configure: root.pluginPageSettings() != nil}
		if root.App.Page == shell.ConversationPage {
			if cv := root.App.SelectedConversation(); cv != nil && len(cv.Turns) > 0 {
				key.conversation = cv.ID
				key.session = true
			}
		}
		if mounted, _ := r.activePluginHeader(); mounted != nil {
			key.mounted, key.body, key.disconnected = mounted, mounted.headerBody, mounted.disconnected
		}
		return key
	}, func(headerKey) { r.mountPluginHeader(view) })
}
func (r *Runtime) mountPluginHeader(view *ui.Context) {
	root := r.localRuntime()
	if root.App.Page == shell.ConversationPage {
		if conversation := root.App.SelectedConversation(); conversation != nil && len(conversation.Turns) > 0 {
			if root.App.Demo() {
				// A demo conversation is no session of a Node: the statistics
				// package alone is mounted over it (plugin_demo.go).
				if registry := root.demoPluginRegistry(conversation); registry != nil {
					root.renderPluginControls(view, registry, protocol.PluginUiSlotHeader, composer.ControlStart)
				}
			} else {
				draft := root.App.ComposerOn(conversation.Node, conversation.ID)
				if owner := root.conversationRuntime(conversation, draft); owner != nil {
					scope := composerPluginScope(owner, conversation, draft)
					if scope.Session != nil {
						if registry := owner.pluginRegistry(scope, conversation.ID); registry != nil {
							owner.renderPluginControls(view, registry, protocol.PluginUiSlotHeader, composer.ControlStart)
						}
					}
				}
			}
		}
	}
	mounted, content := r.activePluginHeader()
	configure := root.pluginPageSettings()
	if mounted == nil || len(content.Items) == 0 && len(content.Actions) == 0 && len(content.Filters) == 0 && configure == nil {
		return
	}
	current := view
	row := ui.Row().Key([2]any{"plugin-header", mounted.generation}).Style(sty.MinWidth(0), sty.Shrink(1), sty.Gap(12), sty.Align(sty.Center)).Disabled(mounted.disconnected).DimDisabled(false)
	width := row.Size()
	row.Children(func() {
		if len(content.Filters) != 0 {
			ui.DynamicOn(func() bool { w := width.Get().Width; return w > 0 && w < 660 }, func(compact bool) {
				ui.Row().Key("filters").Style(sty.MinWidth(0), sty.Shrink(1), sty.Gap(4)).Children(func() {
					overflow := false
					for _, filter := range content.Filters {
						if compact && !filter.Primary {
							overflow = true
							continue
						}
						r.renderPluginHeaderFilter(current, mounted, filter)
					}
					if overflow {
						button := kit.IconButton(current, icons.Settings2, content.FiltersLabel, shell.HeaderButton, false).Key("overflow")
						open := ui.NewSignal(false)
						button.OnClick(func() { open.Set(!open.Peek()) })
						kit.Popover(current, button, open, func(ui.Element) {
							ui.Column().Style(sty.Width(240), sty.Gap(4), sty.Padding(8)).Children(func() {
								for _, filter := range content.Filters {
									if !filter.Primary {
										r.renderPluginHeaderFilter(current, mounted, filter)
									}
								}
							})
						})
					}
				})
			})
		}
		for index, item := range content.Items {
			ui.Row().Key(index).Style(sty.Gap(8)).Children(func() {
				ui.Text(item.Label).Style(sty.FontSize(kit.RowFont), sty.TextColor(func() sty.Color { return theme.Of(current).MutedForeground }))
				ui.Text(item.Value).Style(sty.FontSize(kit.RowFont), sty.TextColor(func() sty.Color {
					palette := theme.Of(current)
					switch item.Tone {
					case "success":
						return palette.Success
					case "danger":
						return palette.Danger
					}
					return palette.Foreground
				}))
			})
		}
		if len(content.Actions) == 0 && configure == nil {
			return
		}
		// The page's actions are header buttons like the native ones: the
		// same Kit icon button, size and gap.
		ui.Row().Key("actions").Style(sty.Shrink(0), sty.Gap(shell.ButtonGap), sty.Align(sty.Center)).Children(func() {
			for _, action := range content.Actions {
				icon, _ := icons.Plugin(action.Icon)
				if action.Menu != nil {
					kit.MenuButton(current, action.ID, func(button ui.Element) {
						kit.IconLook(current, button.Disabled(action.Disabled), icon, action.Label, "", shell.HeaderButton, false)
					}, func(menu *kit.Menu) { r.pluginHeaderMenu(menu, mounted, action.Menu) })
				} else {
					kit.IconButton(current, icon, action.Label, shell.HeaderButton, false).Key(action.ID).Disabled(action.Disabled).
						OnClick(func() { r.emitPluginHeader(mounted, action.ID) })
				}
			}
			if configure != nil {
				// The host's own entry to the package's settings, after
				// the page's actions.
				kit.IconButton(current, icons.Settings, i18n.T(current, "settings"), shell.HeaderButton, false).Key("plugin-settings").OnClick(configure)
			}
		})
	})
}

// pluginPageSettings opens the settings of the package whose page shows:
// its settings page, or its settings form. It is nil off a package page and
// for a package with neither.
func (r *Runtime) pluginPageSettings() func() {
	root := r.localRuntime()
	if root.pluginViews == nil || root.App.Page != shell.PluginPage {
		return nil
	}
	entry, exists := root.pluginViews.navigation[root.App.PluginFeature()]
	if !exists {
		return nil
	}
	name := entry.info.Summary.Name
	if hasPluginSettingsContent(entry.info) {
		return func() {
			root.openPluginSettings(entry.owner, entry.info)
		}
	}
	if entry.info.Settings == nil || len(entry.info.Settings.Properties) == 0 {
		return nil
	}
	return func() { entry.owner.configurePackage(name) }
}

func (r *Runtime) pluginHeaderMenu(menu *kit.Menu, mounted *pluginMountedView, items []pluginHeaderMenuItem) {
	for _, item := range items {
		if item.Separator {
			menu.Separator()
			continue
		}
		if item.Header {
			menu.Item(item.Label).Disabled(true)
			continue
		}
		if len(item.Children) > 0 {
			menu.Submenu(item.Label, func(sub *kit.Menu) { r.pluginHeaderMenu(sub, mounted, item.Children) }).Disabled(!item.Enabled)
			continue
		}
		entry := menu.Item(item.Label).Disabled(!item.Enabled).Checked(item.Checked).Shortcut(item.Shortcut)
		if icon, err := icons.Plugin(item.Icon); err == nil {
			entry.Icon(icon)
		}
		if entry.Chosen() {
			r.emitPluginHeader(mounted, item.ID)
		}
	}
}

func (r *Runtime) renderPluginHeaderFilter(view *ui.Context, mounted *pluginMountedView, filter pluginHeaderFilter) {
	selected := -1
	labels, values := make([]string, 0, len(filter.Items)), make([]string, 0, len(filter.Items))

	for index, item := range filter.Items {
		labels, values = append(labels, item.Label), append(values, item.ID)
		if item.ID == filter.Selected {
			selected = index
		}
	}
	emit := func(value string) {
		body, _ := json.Marshal(map[string]string{"id": filter.ID, "value": value})
		r.emitPluginHeader(mounted, string(body))
	}
	if filter.Segmented {
		value := ui.NewSignal(selected)
		kit.Segmented(view, filter.ID, value, labels, kit.SegmentedProps{}).Label(filter.Label).Disabled(filter.Disabled).OnChange(func() {
			if i := value.Peek(); i >= 0 && i < len(values) {
				emit(values[i])
			}
		})
		return
	}
	if !filter.Searchable {
		value := ui.NewSignal(filter.Selected)
		kit.Select(view, filter.ID, filter.Label, value, labels, filter.Disabled, values).Style(sty.Width(112), sty.MinWidth(0))
		previous := filter.Selected
		ui.Watch(value.Get, func(v, _ string) {
			if v != previous {
				previous = v
				emit(v)
			}
		})
		return
	}
	label := filter.Selected
	if selected >= 0 {
		label = labels[selected]
	}
	open := ui.NewSignal(false)
	button := kit.SelectTrigger(view, ui.ButtonBase().Key(filter.ID).Label(filter.Label).Disabled(filter.Disabled), func() string { return label }, func() bool { return false }, open.Get).Style(sty.Width(112), sty.MinWidth(0)).OnClick(func() { open.Set(!open.Peek()) })
	kit.Popover(view, button, open, func(ui.Element) {
		query := ui.NewSignal("")
		ui.Column().Style(sty.Width(240), sty.Gap(4), sty.Padding(4)).Children(func() {
			ui.TextInput(query).Key("query").Label(filter.Label).Style(sty.Width(sty.Fill))
			ui.ScrollView().Style(sty.MaxHeight(256), sty.Width(sty.Fill)).Children(func() {
				ui.DynamicOn(query.Get, func(q string) {
					for _, item := range filter.Items {
						if q != "" && !strings.Contains(strings.ToLower(item.Label), strings.ToLower(q)) {
							continue
						}
						kit.Ghost(view, item.Label, item.ID == filter.Selected).Key(item.ID).Style(sty.Width(sty.Fill), sty.Justify(sty.Start), sty.Padding(6, 10)).Children(func() { ui.Text(item.Label).Style(sty.SingleLine(true)) }).OnClick(func() { open.Set(false); emit(item.ID) })
					}
				})
			})
		})
	})
}
