package plugins

import (
	"bytes"
	"encoding/json"
	"fmt"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (binding *NativeBinding) components() []NativeComponent {
	type renderer = func(*ui.Context, NativeElement, func(), func(CallbackRef, json.RawMessage)) (ui.Element, error)
	components := []NativeComponent{}
	add := func(module, name string, render renderer) {
		components = append(components, NativeComponent{Module: module, Export: name, Render: func(view *ui.Context, element NativeElement, children func(), emit func(CallbackRef, json.RawMessage)) (ui.Element, error) {
			binding.state.mu.Lock()
			failure := binding.state.failure
			binding.state.mu.Unlock()
			if failure != nil {
				return ui.Element{}, failure
			}
			return render(view, element, children, emit)
		}})
	}
	for _, name := range []string{"TextField", "NumberField"} {
		add("sailry/forms", name, binding.renderText)
	}
	add("sailry/forms", "DateTimeField", binding.renderDateTime)
	add("sailry/forms", "SliderField", binding.renderSlider)
	add("sailry/forms", "ConfigurationButton", binding.renderConfiguration)
	add("sailry/credentials", "SecretField", binding.renderSecret)
	add("sailry", "Header", binding.renderHeader)
	for _, name := range []string{
		"ActionScope", "FocusEntry", "IconButton", "Toggle", "SelectableRow", "SelectableText",
		"SelectField", "SegmentedTabs", "NavigationTabs", "MenuButton", "Menu", "NativeContextMenu",
		"Measure", "LoadMore", "Appearance", "AppearancePicker", "ModelPopup",
	} {
		add("sailry/ui", name, binding.renderControl)
	}
	for _, name := range []string{
		"SettingsPage", "SettingsGroup", "SettingsRow", "CardList", "CardRow", "CardSummary", "CardColumn",
		"PanelHeader", "EmptyState", "Loading", "InputSurface", "StatusList", "ScrollRegion", "TextLine",
		"Tooltip", "Modal", "Details", "Collapse", "CollapseSlot",
		"CardButton", "ComposedButton", "ClampedText", "HoverSwap", "ThinkingIcon", "StatusRing",
	} {
		add("sailry/ui", name, binding.renderLayout)
	}
	add("sailry/ui", "Workspace", binding.renderLayout)
	components[len(components)-1].workspace = binding
	add("sailry/ui", "DataTable", binding.renderTable)
	add("sailry/ui", "PathBar", binding.renderPath)
	add("sailry/ui", "ResourceTree", binding.renderTree)
	add("sailry/ui", "Picker", binding.renderPicker)
	for _, name := range []string{"Heatmap", "LineChart", "StackedChart", "ProgressBar"} {
		add("sailry/ui", name, binding.renderChart)
	}
	add("sailry/card", "Action", binding.renderCardAction)
	// These built-ins dispatch through their native ID and use only their
	// props to construct a workspace slot. A custom renderer replacing one
	// of them must not inherit that guarantee.
	for i := range components {
		if components[i].Module == "sailry/ui" {
			switch components[i].Export {
			case "PanelHeader", "IconButton", "Menu", "NativeContextMenu", "ResourceTree":
				components[i].stableSlot = true
			}
		}
	}
	for _, entry := range []struct{ module, name string }{
		{"sailry", "Image"}, {"sailry", "Terminal"}, {"sailry", "BrowserAnnotationImage"}, {"sailry", "BrowserSurface"}, {"sailry", "Conversation"},
		{"sailry/ui", "FilePreview"}, {"sailry/documents", "DocumentSurface"}, {"sailry/artifacts", "ArtifactSurface"}, {"sailry/card", "Qr"},
	} {
		add(entry.module, entry.name, func(*ui.Context, NativeElement, func(), func(CallbackRef, json.RawMessage)) (ui.Element, error) {
			return ui.Element{}, hostUnavailable(fmt.Sprintf("%s.%s requires its native surface owner", entry.module, entry.name))
		})
	}
	return components
}

func nativeIcon(name string) *ui.SVG {
	icon, _ := icons.Plugin(name)
	return icon
}

// nativeIconOr is the named icon, or fallback for none or an unknown name.
func nativeIconOr(name string, fallback *ui.SVG) *ui.SVG {
	if icon := nativeIcon(name); icon != nil {
		return icon
	}
	return fallback
}

func nativeText(view *ui.Context, text string) ui.Element {
	return ui.Text(text).Style(sty.FontSize(kit.RowFont))
}

func (binding *NativeBinding) renderHeader(view *ui.Context, element NativeElement, _ func(), _ func(CallbackRef, json.RawMessage)) (ui.Element, error) {
	_, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	content := nativeProp(props, "content", "")
	if len(content) > 2*1024*1024 || !json.Valid([]byte(content)) {
		// Header content is a projection: a transient invalid update keeps
		// the last accepted header instead of failing the mounted page.
		return ui.Box().Style(sty.Size(0)), nil
	}
	binding.state.mu.Lock()
	changed := !bytes.Equal(binding.state.header, []byte(content))
	binding.state.mu.Unlock()
	if changed && binding.Header != nil {
		if err := binding.Header(json.RawMessage(content)); err != nil {
			return ui.Box().Style(sty.Size(0)), nil
		}
	}
	if changed {
		binding.state.mu.Lock()
		binding.state.header = append(binding.state.header[:0], content...)
		binding.state.mu.Unlock()
	}
	if changed && binding.Invalidate != nil {
		binding.Invalidate()
	}
	return ui.Box().Style(sty.Size(0)), nil
}

func (binding *NativeBinding) renderConfiguration(view *ui.Context, element NativeElement, _ func(), _ func(CallbackRef, json.RawMessage)) (ui.Element, error) {
	_, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	label := nativeProp(props, "label", "")
	available := binding.Operations["sailry/forms.openConfiguration"] != nil
	button := kit.Ghost(view, label, false).Style(sty.Padding(6, 10), sty.Gap(6)).
		Disabled(nativeProp(props, "disabled", false) || !available).Children(func() {
		ui.Icon(icons.Settings).Style(sty.Size(16))
		nativeText(view, label).Style(sty.SingleLine(true))
	})
	button.OnClick(func() { binding.invoke("sailry/forms", "openConfiguration") })
	return button, nil
}

func nativeColor(value string) (sty.Color, error) {
	var color theme.Color
	body, _ := json.Marshal(value)
	if err := json.Unmarshal(body, &color); err != nil {
		return sty.Color{}, err
	}
	if !color.OK {
		return sty.Color{}, hostInvalid("invalid native color")
	}
	// Raw theme colors carry RGBA channels; Style also needs its explicit-set bit.
	v := color.V
	return sty.RGBA(v.R, v.G, v.B, float32(v.A)/255), nil
}

func (binding *NativeBinding) renderCardAction(view *ui.Context, element NativeElement, _ func(), _ func(CallbackRef, json.RawMessage)) (ui.Element, error) {
	identity, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	label := nativeProp(props, "label", "")
	var button ui.Element
	if nativeProp(props, "primary", false) {
		button = kit.Primary(view, label, nativeProp(props, "disabled", false))
	} else {
		button = kit.Ghost(view, label, false).Disabled(nativeProp(props, "disabled", false)).Style(sty.Padding(6, 10))
	}
	button.Children(func() { nativeText(view, label) })
	button.OnClick(func() { binding.invoke("sailry/card", "action", identity, props["action"]) })
	return button, nil
}
