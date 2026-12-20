package plugins

import (
	"context"
	"encoding/json"
	"math"
	"strconv"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type textDraft struct {
	value       *ui.Signal[string]
	selection   editor.Selection
	modalCaret  func() (int, int)
	label       string
	placeholder string
	multiline   bool
	rows        []int
	// language makes a multiline field a code editor of that language.
	language *editor.Language
	focus    bool
	focused  bool
	input    ui.Element
}

type sliderDraft struct {
	value *ui.Signal[float64]
	min   float64
	max   float64
	step  float64
	label string
}

func (binding *NativeBinding) formOperation(ctx context.Context, name string, arguments []json.RawMessage) (json.RawMessage, error) {
	if name == "nextTextEvent" {
		return binding.next(ctx, "text")
	}
	if name == "nextSliderEvent" {
		return binding.next(ctx, "slider")
	}
	if name == "createDateTime" || name == "readDateTime" || name == "releaseDateTime" {
		return binding.dateOperation(name, arguments)
	}
	identity := ""
	if name != "createText" && name != "createSlider" {
		var err error
		identity, err = hostValue[string](arguments, 0)
		if err != nil {
			return nil, err
		}
	}
	binding.state.mu.Lock()
	var focus ui.Element
	defer func() {
		binding.state.mu.Unlock()
		// Focus may synchronously enqueue a text event, which also takes mu.
		if focus.Valid() {
			focus.Focus()
		}
	}()
	switch name {
	case "createText":
		value, err := hostValue[string](arguments, 0)
		if err != nil {
			return nil, err
		}
		options, err := hostOptional(arguments, 1, map[string]json.RawMessage{})
		if err != nil {
			return nil, err
		}
		rows := nativeProp(options, "rows", []int(nil))
		if len(rows) != 0 && (len(rows) != 2 || rows[0] <= 0 || rows[1] < rows[0]) {
			return nil, hostInvalid("text rows require positive ordered bounds")
		}
		var language *editor.Language
		if name := nativeProp(options, "language", ""); name != "" {
			if language = editor.LanguageNamed(name); language == nil || !nativeProp(options, "multiline", false) {
				return nil, hostInvalid("a code field requires multiline and a known language")
			}
		}
		if len(binding.state.text) >= 64 {
			return nil, hostInvalid("plugin field capacity exhausted")
		}
		binding.state.sequence++
		identity = "field-" + strconv.FormatUint(binding.state.sequence, 10)
		binding.state.text[identity] = &textDraft{
			value: ui.NewSignal(value), label: nativeProp(options, "label", ""),
			placeholder: nativeProp(options, "placeholder", ""),
			multiline:   nativeProp(options, "multiline", false), rows: rows, language: language,
		}
		return hostJSON(identity)
	case "releaseText":
		delete(binding.state.text, identity)
		return json.RawMessage("null"), nil
	case "readText", "setText", "focusText", "isTextFocused":
		draft, exists := binding.state.text[identity]
		if !exists {
			return nil, hostInvalid("plugin field is unavailable")
		}
		switch name {
		case "readText":
			return hostJSON(draft.value.Peek())
		case "isTextFocused":
			return hostJSON(draft.focused)
		case "focusText":
			if draft.input.Valid() {
				focus = draft.input
			} else {
				draft.focus = true
			}
		case "setText":
			value, err := hostValue[string](arguments, 1)
			if err != nil {
				return nil, err
			}
			draft.value.Set(value)
		}
		return json.RawMessage("null"), nil
	case "createSlider":
		value, err := hostValue[float64](arguments, 0)
		if err != nil {
			return nil, err
		}
		options, err := hostValue[map[string]json.RawMessage](arguments, 1)
		if err != nil {
			return nil, err
		}
		value = float64(float32(value))
		minimum := float64(float32(nativeProp(options, "min", math.NaN())))
		maximum := float64(float32(nativeProp(options, "max", math.NaN())))
		step := float64(float32(nativeProp(options, "step", math.NaN())))
		if !finiteNumber(value) || !finiteNumber(minimum) || !finiteNumber(maximum) || !finiteNumber(step) || minimum >= maximum || step <= 0 {
			return nil, hostInvalid("slider requires finite ordered bounds and a positive step")
		}
		if len(binding.state.sliders) >= 64 {
			return nil, hostInvalid("plugin field capacity exhausted")
		}
		binding.state.sequence++
		identity = "slider-" + strconv.FormatUint(binding.state.sequence, 10)
		binding.state.sliders[identity] = &sliderDraft{
			value: ui.NewSignal(min(max(value, minimum), maximum)), min: minimum, max: maximum, step: step,
			label: nativeProp(options, "label", ""),
		}
		return hostJSON(identity)
	case "releaseSlider":
		delete(binding.state.sliders, identity)
		return json.RawMessage("null"), nil
	case "readSlider", "setSlider":
		draft, exists := binding.state.sliders[identity]
		if !exists {
			return nil, hostInvalid("plugin field is unavailable")
		}
		if name == "readSlider" {
			return hostJSON(draft.value.Peek())
		}
		value, err := hostValue[float64](arguments, 1)
		value = float64(float32(value))
		if err != nil || !finiteNumber(value) {
			return nil, hostInvalid("slider requires a finite value")
		}
		draft.value.Set(min(max(value, draft.min), draft.max))
		return json.RawMessage("null"), nil
	}
	return nil, hostUnavailable("form operation is unavailable")
}

func (binding *NativeBinding) renderText(view *ui.Context, element NativeElement, children func(), _ func(CallbackRef, json.RawMessage)) (ui.Element, error) {
	identity, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	binding.state.mu.Lock()
	draft := binding.state.text[identity]
	binding.state.mu.Unlock()
	if draft == nil {
		return ui.Box(), nil
	}
	disabled := nativeProp(props, "disabled", false)
	readonly := nativeProp(props, "readonly", false)
	if draft.multiline && element.Export == "NumberField" {
		return ui.Box(), nil
	}
	if draft.language != nil {
		return binding.renderCodeText(view, identity, draft, props), nil
	}
	var input ui.Element
	var field *ui.TextInputElement
	var area *ui.TextAreaElement
	number := element.Export == "NumberField"
	var renderErr error
	adornment := func() {
		if len(element.Children) == 0 {
			return
		}
		renderErr = renderNativeChildren(view, element, element.Children[:1])
	}
	container := ui.Row().Key(identity).Style(sty.Width(sty.Fill), sty.MinWidth(0), sty.Gap(4))
	container.Children(func() {
		if nativeProp(props, "adornment", "") == "prefix" {
			adornment()
		}
		if draft.multiline {
			area = ui.TextArea(draft.value)
			input = area.Element.Key("input")
			if len(draft.rows) == 2 {
				input.Style(sty.MinHeight(float32(draft.rows[0])*22+12), sty.MaxHeight(float32(draft.rows[1])*22+12))
			}
		} else if !nativeProp(props, "appearance", true) {
			field = ui.TextInputBase(draft.value)
			input = field.Element.Key("input")
		} else {
			field = ui.TextInput(draft.value)
			input = field.Element.Key("input")
		}
		input.Style(sty.Grow(1), sty.MinWidth(0))
		if nativeProp(props, "adornment", "") != "prefix" {
			adornment()
		}
		if number {
			steps := ui.NewSignal(float64(0))
			ui.Stepper(steps, math.Inf(-1), math.Inf(1), 1).Key("stepper").
				Label(draft.label).Disabled(disabled || readonly).OnChange(func() {
				kind := "increment"
				if steps.Peek() < 0 {
					kind = "decrement"
				}
				steps.Set(0)
				binding.emit("text", map[string]any{"id": identity, "kind": kind})
			})
		}
	})
	if renderErr != nil {
		return ui.Element{}, renderErr
	}
	input.Label(draft.label).Placeholder(draft.placeholder).Style(sty.Width(sty.Fill)).Disabled(disabled).ReadOnly(readonly)
	if !nativeProp(props, "bordered", true) {
		input.Style(sty.BorderWidth(0))
	}
	if nativeProp(props, "size", "") == "small" {
		input.Style(sty.Height(28))
	}
	if height := nativeProp(props, "height", float32(0)); height > 0 {
		input.Style(sty.Height(height))
	}
	if binding.state.drawingModal {
		// MyGo carries selection within a Dynamic, but not across overlay roots.
		if draft.focused && draft.modalCaret != nil {
			start, end := draft.modalCaret()
			if area != nil {
				area.SetTextSelection(start, end)
			} else {
				field.SetTextSelection(start, end)
			}
		}
		if area != nil {
			draft.modalCaret = area.TextSelection
		} else {
			draft.modalCaret = field.TextSelection
		}
	}
	binding.bindTextFocus(identity, draft, input, disabled)
	input.OnChange(func() {
		binding.emit("text", map[string]any{"id": identity, "kind": "change"})
	})
	if field != nil {
		field.OnSubmit(func() {
			binding.emit("text", map[string]any{"id": identity, "kind": "enter"})
		})
	}
	if element.Export == "NumberField" {
		field.OnTextKey(func(key ui.TextKey) bool {
			kind := ""
			switch key.Key {
			case ui.KeyUp:
				kind = "increment"
			case ui.KeyDown:
				kind = "decrement"
			}
			if kind != "" && !disabled && !readonly {
				binding.emit("text", map[string]any{"id": identity, "kind": kind})
				return true
			}
			return false
		})
	}
	if number {
		kit.Tooltip(view, container, draft.label)
	}
	return container, nil
}

func (binding *NativeBinding) renderSlider(view *ui.Context, element NativeElement, _ func(), _ func(CallbackRef, json.RawMessage)) (ui.Element, error) {
	identity, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	binding.state.mu.Lock()
	draft := binding.state.sliders[identity]
	binding.state.mu.Unlock()
	if draft == nil {
		return ui.Box(), nil
	}
	slider := ui.StepSlider(draft.value, draft.min, draft.max, draft.step).Key(identity).
		Label(draft.label).Style(sty.Width(sty.Fill)).Disabled(nativeProp(props, "disabled", false))
	slider.OnChange(func() {
		binding.emit("slider", map[string]any{"id": identity, "kind": "change", "value": draft.value.Peek()})
	})
	slider.ObserveInput(func(event ui.InputEvent) {
		if event.Kind == ui.InputPointerUp && event.Button == 0 && !event.Canceled {
			binding.emitGuaranteed("slider", map[string]any{"id": identity, "kind": "release", "value": draft.value.Peek()})
		}
	})
	return slider, nil
}

func finiteNumber(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

// renderCodeText is a code field: Kit's editable code view with line
// numbers and the language's highlighting, in an input's frame, as high as
// its rows. ⌘↵ (Ctrl+Enter) sends "submit", Enter being a line break.
func (binding *NativeBinding) renderCodeText(view *ui.Context, identity string, draft *textDraft, props map[string]json.RawMessage) ui.Element {
	locked := nativeProp(props, "disabled", false) || nativeProp(props, "readonly", false)
	lines := 8
	if len(draft.rows) == 2 {
		lines = draft.rows[0]
	}
	box := ui.Column().Key(identity).Style(sty.Width(sty.Fill), sty.MinWidth(0), sty.Height(float32(lines)*20+16), sty.PaddingY(8), sty.BorderWidth(1), sty.BorderColor(func() sty.Color { return theme.Of(view).Input }), sty.Radius(func() float32 { return theme.Of(view).Radius }), sty.Overflow(sty.Clip))
	if nativeProp(props, "height", float32(0)) > 0 {
		box.Style(sty.Height(nativeProp(props, "height", float32(0))))
	}
	leaf := kit.Code(view, box, draft.value, kit.CodeOptions{Language: draft.language, Numbers: true, Editable: true, Wrap: true, Fill: true,
		Changed: func(text string) {
			draft.value.Set(text)
			binding.emit("text", map[string]any{"id": identity, "kind": "change"})
		},
		Bind: func(st *editor.State) {
			if draft.focused {
				st.SetSelections(draft.selection)
			}
			ui.Watch(st.Selection, func(next, _ editor.Selection) { draft.selection = next })
			st.ReadOnly = locked
			st.Placeholder, st.Label = draft.placeholder, draft.label
			st.OnInput = func(event editor.InputEvent) bool {
				if event.Kind != editor.InputKeyDown || event.Key != ui.KeyEnter || event.Mods&(ui.Cmd|ui.Ctrl) == 0 {
					return false
				}
				binding.emit("text", map[string]any{"id": identity, "kind": "submit"})
				return true
			}
		}})
	disabled := nativeProp(props, "disabled", false)
	binding.bindTextFocus(identity, draft, leaf.Disabled(disabled), disabled)
	return box
}

// A snapshot builds the replacement before removing the old field. Report
// the draft's focus, not the transient blur of the departing element. Watch
// rather than overriding the code editor's own focus handler.
func (binding *NativeBinding) bindTextFocus(identity string, draft *textDraft, input ui.Element, disabled bool) {
	draft.input = input
	set := func(focused bool) {
		if draft.focused == focused {
			return
		}
		draft.focused = focused
		kind := "blur"
		if focused {
			kind = "focus"
		}
		binding.emit("text", map[string]any{"id": identity, "kind": kind})
	}
	if draft.focus || (draft.focused && binding.state.drawingModal) {
		input.AutoFocus()
		draft.focus = false
	}
	ui.Watch(input.Focused, func(focused, was bool) {
		if focused {
			draft.input = input
		}
		if draft.input == input && (focused || was || disabled) {
			set(focused)
		}
	})
	ui.OnCleanup(func() {
		if draft.input == input {
			draft.input = ui.Element{}
			draft.modalCaret = nil
			set(false)
		}
	})
}
