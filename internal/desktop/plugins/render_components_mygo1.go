//go:build mygo1

package plugins

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (mounted *Mounted) widgetID(element *NativeElement) uint64 {
	key := mounted.widgetKey(element)
	if mounted.seenKeys != nil {
		mounted.seenKeys[key] = struct{}{}
	}
	if identifier, exists := mounted.widgetIDs[key]; exists {
		if mounted.seenWidgets != nil {
			mounted.seenWidgets[identifier] = struct{}{}
		}
		return identifier
	}
	mounted.nextWidget++
	mounted.widgetIDs[key] = mounted.nextWidget
	if mounted.seenWidgets != nil {
		mounted.seenWidgets[mounted.nextWidget] = struct{}{}
	}
	return mounted.nextWidget
}

func (mounted *Mounted) emitValue(element *NativeElement, name string, value any) {
	if mounted.suspended {
		return
	}
	callback, exists := element.Callbacks[name]
	if !exists {
		return
	}
	data, err := json.Marshal(value)
	if err == nil {
		err = mounted.Dispatch(callback, data)
	}
	if err != nil {
		mounted.failure = err
	}
}

func (mounted *Mounted) renderTabs(context *ui.Context, element *NativeElement, properties map[string]any) (ui.Element, error) {
	if properties["menu"] == true {
		return ui.Element{}, fmt.Errorf("TabBar overflow menus are unavailable")
	}
	labels := make([]string, len(element.Children))
	for index, child := range element.Children {
		if child.Export != "Tab" {
			return ui.Element{}, fmt.Errorf("TabBar accepts only Tab children")
		}
		labels[index] = runtimeString(runtimeProperties(child)["label"])
	}
	identifier := mounted.widgetID(element)
	selected := mounted.selectors[identifier]
	if selected == nil {
		selected = ui.NewSignal(0)
		mounted.selectors[identifier] = selected
	}
	selected.Set(int(runtimeFloat(properties["selected_index"])))
	var result ui.Element
	if runtimeString(properties["variant"]) == "segmented" {
		result = kit.Segmented(context, mounted.widgetKey(element), selected, labels, kit.SegmentedProps{})
	} else {
		result = ui.Tabs(selected, labels...).Element
	}
	result.OnChange(func() { mounted.emitValue(element, "on_change", selected.Peek()) })
	return result, nil
}

func (mounted *Mounted) renderRadioGroup(context *ui.Context, element *NativeElement, properties map[string]any) (ui.Element, error) {
	identifier := mounted.widgetID(element)
	selected := mounted.selectors[identifier]
	if selected == nil {
		selected = ui.NewSignal(0)
		mounted.selectors[identifier] = selected
	}
	selected.Set(int(runtimeFloat(properties["selected_index"])))
	var renderErr error
	result := ui.RadioGroup(func() {
		for index, child := range element.Children {
			if child.Export != "Radio" {
				renderErr = fmt.Errorf("RadioGroup accepts only Radio children")
				return
			}
			properties := runtimeProperties(child)
			item := ui.Radio(selected, index, runtimeString(properties["label"])).Key(mounted.widgetKey(child))
			item.OnChange(func() { mounted.emitValue(element, "on_change", selected.Peek()) })
			if err := mounted.applyStyles(context, item, child); err != nil {
				renderErr = err
				return
			}
		}
	})
	if element.Export == "HorizontalRadioGroup" {
		result.Style(sty.Direction(sty.Horizontal))
	} else {
		result.Style(sty.Direction(sty.Vertical))
	}
	return result, renderErr
}

func (mounted *Mounted) renderField(context *ui.Context, element *NativeElement, properties map[string]any, children func()) (ui.Element, error) {
	label := runtimeString(properties["label"])
	if runtimeBool(properties["required"]) && label != "" {
		label += " *"
	}
	result := ui.Column().Style(sty.Gap(6))
	result.Children(func() {
		if label != "" {
			ui.Text(label).Style(sty.FontSize(kit.RowFont))
		}
		children()
		if description := runtimeString(properties["description"]); description != "" {
			ui.Text(description).Style(sty.FontSize(kit.CaptionFont), sty.TextColor(theme.Of(context).MutedForeground))
		}
	})
	return result, nil
}

func (mounted *Mounted) renderStatusBar(context *ui.Context, element *NativeElement, children func()) (ui.Element, error) {
	result := ui.Row().Style(sty.Align(sty.Center))
	var renderErr error
	slot := func(name string) {
		for _, child := range element.Slots[name] {
			if _, err := mounted.renderElement(context, child); err != nil && renderErr == nil {
				renderErr = err
			}
		}
	}
	result.Children(func() {
		slot("left_content")
		ui.Row().Style(sty.Grow(1), sty.MinWidth(0)).Children(children)
		slot("right_content")
	})
	return result, renderErr
}

func (mounted *Mounted) renderCollapsible(context *ui.Context, element *NativeElement, properties map[string]any, children func()) (ui.Element, error) {
	result := ui.Column()
	open := runtimeBool(properties["open"])
	var renderErr error
	result.Children(func() {
		children()
		target := float32(0)
		if open {
			target = 1
		}
		progress := mounted.animate(element, "reveal", target, ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut})
		if !open && progress.Peek() == 0 {
			return
		}
		panel := ui.Column().Style(sty.Shrink(0))
		var content ui.Element
		panel.Children(func() {
			content = ui.Column().Style(sty.Shrink(0)).Children(func() {
				for _, child := range element.Slots["content"] {
					if _, err := mounted.renderElement(context, child); err != nil && renderErr == nil {
						renderErr = err
					}
				}
			})
		})
		if progress.Peek() < 1 || !open {
			panel.Style(sty.Overflow(sty.ClipY), sty.Height(func() float32 { return progress.Get() * content.Size().Get().Height }))
		}
	})
	return result, renderErr
}

func (mounted *Mounted) renderAccordion(context *ui.Context, element *NativeElement, properties map[string]any) (ui.Element, error) {
	open := make([]*ui.Signal[bool], len(element.Children))
	for index, child := range element.Children {
		if child.Export != "AccordionItem" {
			return ui.Element{}, fmt.Errorf("Accordion accepts only AccordionItem children")
		}
		identifier := mounted.widgetID(child)
		value := mounted.toggles[identifier]
		if value == nil {
			value = ui.NewSignal(false)
			mounted.toggles[identifier] = value
		}
		value.Set(runtimeBool(runtimeProperties(child)["open"]))
		open[index] = value
	}
	parts := ui.AccordionBase()
	result := parts.Root
	if properties["bordered"] != false {
		result.Style(sty.BorderWidth(1), sty.BorderColor(theme.Of(context).Border))
	}
	var renderErr error
	result.Children(func() {
		for index, child := range element.Children {
			item := ui.Column().Key(mounted.widgetKey(child))
			item.Children(func() {
				section := parts.Item(open[index])
				section.Trigger.Disabled(runtimeBool(runtimeProperties(child)["disabled"]))
				section.Trigger.Children(func() {
					for _, title := range child.Slots["title"] {
						if _, err := mounted.renderElement(context, title); err != nil && renderErr == nil {
							renderErr = err
						}
					}
				})
				section.Trigger.OnChange(func() {
					if open[index].Peek() && !runtimeBool(properties["multiple"]) {
						for other, value := range open {
							if other != index {
								value.Set(false)
							}
						}
					}
					indices := []int{}
					for index, value := range open {
						if value.Peek() {
							indices = append(indices, index)
						}
					}
					mounted.emitValue(element, "on_toggle", indices)
				})
				section.Panel(func(ui.Element) {
					for _, nested := range child.Children {
						if _, err := mounted.renderElement(context, nested); err != nil && renderErr == nil {
							renderErr = err
						}
					}
				})
			})
			if err := mounted.applyStyles(context, item, child); err != nil && renderErr == nil {
				renderErr = err
			}
		}
	})
	return result, renderErr
}

// maxVisiblePages bounds the page buttons of a Pagination.
const maxVisiblePages = 9

func (mounted *Mounted) renderPagination(context *ui.Context, element *NativeElement, properties map[string]any) (ui.Element, error) {
	current, total, visible := 1, 1, 7
	if value := int(runtimeFloat(properties["current_page"])); value > 0 {
		current = value
	}
	if value := int(runtimeFloat(properties["total_pages"])); value > 0 {
		total = value
	}
	// The package gives the count: a frame builds no more page buttons
	// than a row shows.
	if value := int(runtimeFloat(properties["visible_pages"])); value > 0 {
		visible = min(value, maxVisiblePages)
	}
	result := ui.Row().Style(sty.Gap(4))
	result.Children(func() {
		previous := kit.IconButton(context, icons.ChevronLeft, "", 28, false).Disabled(current <= 1)
		previous.OnClick(func() { mounted.emitValue(element, "on_change", max(1, current-1)) })
		if !runtimeBool(properties["compact"]) {
			start := max(1, min(current-visible/2, total-visible+1))
			for page := start; page <= total && page < start+visible; page++ {
				button := kit.Ghost(context, strconv.Itoa(page), page == current).Key(page)
				button.OnClick(func() { mounted.emitValue(element, "on_change", page) })
			}
		}
		next := kit.IconButton(context, icons.ChevronRight, "", 28, false).Disabled(current >= total)
		next.OnClick(func() { mounted.emitValue(element, "on_change", min(total, current+1)) })
	})
	return result, nil
}

func (mounted *Mounted) renderDiff(context *ui.Context, element *NativeElement, properties map[string]any) (ui.Element, error) {
	state, _ := properties["state"].(map[string]any)
	patch := runtimeString(state["patch"])
	files, err := editor.ParsePatch(patch)
	if err != nil {
		return ui.Element{}, err
	}
	result := ui.Column().Style(sty.MinWidth(0), sty.MinHeight(0))
	result.Children(func() {
		for index, file := range files {
			box := ui.Column().Key(index).Style(sty.Width(sty.Fill), sty.MinHeight(0))
			box.Children(func() {
				if properties["header_visible"] != false {
					name := file.NewName
					if name == "" {
						name = file.OldName
					}
					ui.Text(name).Style(sty.FontSize(kit.CaptionFont), sty.TextColor(theme.Of(context).MutedForeground))
				}
				diff := &editor.DiffState{Layout: editor.DiffUnified, Indicators: editor.DiffClassic, FitContent: true}
				diff.SetPatch(file)
				if runtimeString(state["mode"]) == "split" {
					diff.Layout = editor.DiffSplit
				} else {
					diff.Layout = editor.DiffUnified
				}
				leaf := editor.DiffView(diff).Style(sty.Width(sty.Fill))
				if index == 0 {
					element.Focus = func() bool {
						leaf.Focus()
						return true
					}
				}
			})
		}
	})
	return result, nil
}
