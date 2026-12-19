//go:build mygo1

package plugins

import (
	"encoding/json"
	"math"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (binding *NativeBinding) renderControl(view *ui.Context, element NativeElement, children func(), _ func(CallbackRef, json.RawMessage)) (ui.Element, error) {
	identity, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	label := nativeProp(props, "label", "")
	disabled := nativeProp(props, "disabled", false)
	selected := nativeProp(props, "selected", false)
	send := func(value any) { binding.emit("control", map[string]any{"id": identity, "value": value}) }
	switch element.Export {
	case "IconButton":
		size := float32(28)
		if nativeProp(props, "size", "") == "medium" {
			size = 32
		}
		// The tooltip names the shortcut as the platform writes it (⌘↵),
		// not as the package declares it (secondary-enter).
		hint := ""
		if mods, key, err := nativeKeystroke(nativeProp(props, "shortcut", "")); err == nil && key != 0 {
			hint = kit.KeyText(mods, key)
		}
		var button ui.Element
		if nativeProp(props, "show_label", false) {
			button = kit.Ghost(view, label, selected).Style(sty.Height(size), sty.PaddingX(8), sty.Gap(6)).Children(func() {
				if icon := nativeIcon(nativeProp(props, "icon", "")); icon != nil {
					ui.Icon(icon).Style(sty.Size(16))
				}
				nativeText(view, label).Style(sty.SingleLine(true))
				if nativeProp(props, "dropdown_caret", false) {
					ui.Icon(icons.ChevronDown).Style(sty.Size(12))
				}
			})
			if hint != "" {
				kit.Tooltip(view, button, label+" "+hint)
			}
		} else {
			button = kit.IconButtonHint(view, nativeIcon(nativeProp(props, "icon", "")), label, hint, size, selected)
		}
		if nativeProp(props, "variant", "") == "primary" {
			button.Style(sty.Background(theme.Of(view).ButtonPrimary), sty.TextColor(theme.Of(view).OnPrimary))
		}
		if nativeProp(props, "circular", false) {
			button.Style(sty.Radius(size / 2))
		}
		if nativeProp(props, "full_width", false) {
			button.Style(sty.Width(sty.Fill))
		}
		button.Disabled(disabled).OnClick(func() { binding.emit("control", map[string]any{"id": identity}) })
		return button, nil
	case "Toggle":
		value := ui.NewSignal(nativeProp(props, "checked", false))
		var control ui.Element
		switch nativeProp(props, "variant", "") {
		case "button":
			control = kit.Ghost(view, label, value.Peek()).Style(sty.Padding(6, 10)).Children(func() { nativeText(view, nativeProp(props, "text", label)) })
			control.OnClick(func() { send(!value.Peek()) })
		case "checkbox":
			control = ui.Checkbox(value, "").Label(label).OnChange(func() { send(value.Peek()) })
		default:
			control = ui.Switch(value, "").Label(label).OnChange(func() { send(value.Peek()) })
		}
		return control.Disabled(disabled), nil
	case "SelectableRow":
		row := kit.Ghost(view, label, selected).Style(sty.Width(sty.Fill), sty.MinWidth(0), sty.Justify(sty.Start)).Disabled(disabled)
		if nativeProp(props, "variant", "") == "card" {
			// The reference's card is its outline button padded 12, on the
			// frosted surface and radius of a CardRow; the ghost's hover and
			// pressed fills tone it.
			palette := theme.Of(view)
			kit.CardSurface(view, row.Style(sty.BorderWidth(1), sty.BorderColor(palette.Border), sty.Padding(12), sty.Radius(palette.RadiusLg)))
		}
		row.Children(children)
		row.OnClick(func() { binding.emit("control", map[string]any{"id": identity, "click_count": 1}) })
		return row, nil
	case "SelectableText":
		return kit.Markdown(view, nativeProp(props, "text", ""), kit.MarkdownProps{}).Element, nil
	case "SelectField":
		return binding.renderSelect(view, identity, props)
	case "MenuButton":
		return binding.renderMenuButton(view, identity, props)
	case "Menu":
		return binding.renderMenu(view, identity, props)
	case "NativeContextMenu":
		return binding.renderContextMenu(view, identity, props, children)
	case "SegmentedTabs", "NavigationTabs":
		return binding.renderTabs(view, identity, props, element.Export == "NavigationTabs"), nil
	case "Measure":
		measure := ui.Box().Style(sty.Width(sty.Fill), sty.Height(0))
		size := measure.Size()
		ui.Watch(size.Get, func(bounds, _ ui.Size) {
			if bounds.Width <= 0 {
				return
			}
			width := uint32(min(max(math.Round(float64(bounds.Width)), 0), float64(^uint32(0))))
			binding.state.mu.Lock()
			previous, exists := binding.state.measure[identity]
			binding.state.measure[identity] = width
			binding.state.mu.Unlock()
			if !exists || previous != width {
				send(width)
			}
		})
		return measure, nil
	case "LoadMore":
		loading := nativeProp(props, "loading", false)
		sentinel := ui.Row().Style(sty.Width(sty.Fill), sty.Height(1), sty.Align(sty.Center), sty.Justify(sty.Center))
		if loading {
			sentinel.Style(sty.Height(32), sty.Gap(8)).Children(func() {
				kit.Busy(view)
				nativeText(view, label).Style(sty.TextColor(theme.Of(view).MutedForeground))
			})
		}
		visibility := sentinel.InView(ui.InViewOptions{})
		ui.Effect(func() {
			visible := visibility.Get()
			binding.state.mu.Lock()
			prior := binding.state.loadMore[identity]
			binding.state.loadMore[identity] = visible && !loading
			binding.state.mu.Unlock()
			if visible && !loading && !prior {
				send("load")
			}
		})
		return sentinel, nil
	case "FocusEntry":
		var renderErr error
		region := ui.Column().Style(sty.Size(sty.Fill), sty.MinWidth(0), sty.MinHeight(0)).TabStop(false).Children(func() {
			renderErr = renderNativeChildren(view, element, element.Children)
		})
		if renderErr != nil {
			return ui.Element{}, renderErr
		}
		binding.state.mu.Lock()
		focus := binding.state.focus == identity
		if focus {
			binding.state.focus = ""
		}
		binding.state.mu.Unlock()
		if focus {
			focused := false
			for _, child := range element.Children {
				if binding.focusNativeElement(child) {
					focused = true
					break
				}
			}
			if !focused {
				region.Focus()
			}
		}
		return region, nil
	case "ActionScope":
		region := ui.Column().Style(sty.Size(sty.Fill), sty.MinWidth(0)).Children(children)
		if close := nativeProp(props, "close", ""); close != "" {
			region.OnShortcut(ui.Cmd, ui.KeyW, func() {
				binding.emit("control", map[string]any{"id": close})
			})
		}
		return region, nil
	case "Appearance":
		value := nativeProp(props, "value", map[string]json.RawMessage{})
		// The reference's project icon: the glyph alone at 14, in its color.
		result := ui.Box().Style(sty.Size(14), sty.Shrink(0), sty.Align(sty.Center), sty.Justify(sty.Center))
		if color, err := nativeColor(nativeProp(value, "color", "")); err == nil {
			result.Style(sty.TextColor(color))
		}
		return result.Children(func() {
			if icon := nativeIcon(nativeProp(value, "icon", "")); icon != nil {
				ui.Icon(icon).Style(sty.Size(14))
			}
		}), nil
	case "AppearancePicker":
		return binding.renderAppearance(view, identity, props)
	case "ModelPopup":
		return binding.renderModelPopup(view, identity, func() map[string]json.RawMessage { return props })
	}
	return ui.Element{}, hostInvalid("unknown native control")
}

func (binding *NativeBinding) focusNativeElement(element *NativeElement) bool {
	if element == nil {
		return false
	}
	_, props, err := nativeElementProps(element)
	if err == nil && nativeProp(props, "disabled", false) {
		return false
	}
	if element.Focus != nil && element.Focus() {
		return true
	}
	if element.Module == "sailry/forms" && (element.Export == "TextField" || element.Export == "NumberField") {
		identity, _, err := nativeElementProps(element)
		if err == nil {
			binding.state.mu.Lock()
			draft := binding.state.text[identity]
			binding.state.mu.Unlock()
			if draft != nil {
				draft.input.Focus()
				return true
			}
		}
	}
	if element.Module == "sailry/credentials" && element.Export == "SecretField" {
		binding.state.mu.Lock()
		input, exists := binding.state.actionElements[element.ID]
		binding.state.mu.Unlock()
		if exists {
			input.Focus()
			return true
		}
	}
	for _, child := range element.Children {
		if binding.focusNativeElement(child) {
			return true
		}
	}
	return false
}
