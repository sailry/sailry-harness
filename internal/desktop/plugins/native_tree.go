package plugins

import (
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"strings"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type treeDraft struct {
	source    string
	hasSource bool
	items     []nativeTreeItem
	cursor    string
	expanded  *ui.Set[string]
	paths     map[string][]bool
	focus     *ui.Signal[string]
}

type nativeTreeItem struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Icon     string `json:"icon"`
	Expanded bool   `json:"expanded"`
	// Folder opens and closes the item with no children: an empty folder.
	Folder     bool                  `json:"folder"`
	Disabled   bool                  `json:"disabled"`
	Children   []nativeTreeItem      `json:"children"`
	Menu       []nativeMenuItem      `json:"menu"`
	Decoration *nativeTreeDecoration `json:"decoration"`
}

type nativeTreeDecoration struct {
	Selector string  `json:"selector"`
	Group    bool    `json:"group"`
	Detail   string  `json:"detail"`
	IconTone string  `json:"icon_tone"`
	IconSize float32 `json:"icon_size"`
	Badges   []struct {
		Text string `json:"text"`
		Tone string `json:"tone"`
	} `json:"badges"`
	BadgesWidth *float32 `json:"badges_width"`
	Check       *struct {
		ID       string `json:"id"`
		Label    string `json:"label"`
		Checked  bool   `json:"checked"`
		Mixed    bool   `json:"mixed"`
		Disabled bool   `json:"disabled"`
	} `json:"check"`
}

type nativeTreeDrag struct {
	owner *nativeState
	tree  string
	item  string
}

func (binding *NativeBinding) renderTree(view *ui.Context, element NativeElement, _ func(), _ func(CallbackRef, json.RawMessage)) (ui.Element, error) {
	identity, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	source := nativeProp(props, "items", "")
	selected := nativeProp(props, "selected", []string{})
	var selectedSet map[string]struct{}
	if len(selected) > 4 {
		selectedSet = make(map[string]struct{}, len(selected))
		for _, id := range selected {
			selectedSet[id] = struct{}{}
		}
	}
	current := nativeProp(props, "current", "")
	variant := nativeProp(props, "variant", "resource")
	if variant != "resource" && variant != "branch" {
		return ui.Element{}, hostInvalid("invalid resource tree variant")
	}
	indent := nativeProp(props, "indent", float32(16))
	skip := max(0, nativeProp(props, "skip_depth", 0))
	guides := nativeProp(props, "guides", false)
	rootMenu := nativeProp(props, "menu", []nativeMenuItem{})
	binding.state.mu.Lock()
	state := binding.state.trees[identity]
	if state == nil || !state.hasSource || state.source != source {
		var items []nativeTreeItem
		decoder := json.NewDecoder(strings.NewReader(source))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&items) != nil || decoder.Decode(new(any)) != io.EOF || items == nil && strings.TrimSpace(source) != "[]" {
			binding.state.mu.Unlock()
			return ui.Element{}, hostInvalid("invalid resource tree items")
		}
		if state == nil {
			state = &treeDraft{focus: ui.NewSignal("")}
			binding.state.trees[identity] = state
		}
		if !state.hasSource || !reflect.DeepEqual(state.items, items) {
			state.items = items
			var expanded []string
			state.paths = map[string][]bool{}
			var indexItems func([]nativeTreeItem, []bool)
			indexItems = func(items []nativeTreeItem, ancestors []bool) {
				for i, item := range items {
					path := append(slices.Clone(ancestors), i+1 < len(items))
					state.paths[item.ID] = path
					if item.Expanded {
						expanded = append(expanded, item.ID)
					}
					indexItems(item.Children, path)
				}
			}
			indexItems(items, nil)
			state.expanded = ui.NewSet(expanded...)
		}
		state.source, state.hasSource = source, true
	}
	items := state.items
	state.cursor = current
	binding.state.mu.Unlock()
	emit := func(itemID, kind string, extra map[string]any) {
		event := map[string]any{"tree": identity, "id": itemID, "kind": kind}
		for key, value := range extra {
			event[key] = value
		}
		binding.emit("tree", event)
	}
	externalFiles := nativeProp(props, "external_files", false)
	// open:"double" opens a leaf on a double click, a click only selecting
	// it, as a file manager does; a click opens it otherwise.
	doubleOpen := nativeProp(props, "open", "click") == "double"
	palette := theme.Of(view)
	cursor := ui.NewSignal(current)
	children := func(item nativeTreeItem) []nativeTreeItem {
		if len(item.Children) > 0 {
			return item.Children
		}
		if item.Folder {
			return []nativeTreeItem{}
		}
		return nil
	}
	selectRow := func(id string, modifiers ui.Modifiers) {
		state.cursor = id
		emit(id, "select", map[string]any{"shift": modifiers&ui.Shift != 0, "additive": modifiers&(ui.Cmd|ui.Ctrl) != 0})
	}
	tree := ui.TreeBase(items, func(item nativeTreeItem) string { return item.ID }, children, func(item nativeTreeItem, parts ui.TreeRow) {
		decoration := nativeTreeDecoration{}
		if item.Decoration != nil {
			decoration = *item.Decoration
		}
		folder := parts.HasChildren()
		row := parts.Element().Label(item.Label).Style(sty.Direction(sty.Horizontal), sty.Align(sty.Center), sty.Height(28), sty.Gap(8), sty.PaddingX(8), sty.MinWidth(0), sty.Radius(palette.Radius)).Disabled(item.Disabled).Tooltip(item.Label)
		row.FocusBind(state.focus, item.ID).TabStop(false)
		depth := parts.Depth()
		left := 8 + indent*float32(max(0, depth-skip))
		var isSelected bool
		if selectedSet != nil {
			_, isSelected = selectedSet[item.ID]
		} else {
			isSelected = slices.Contains(selected, item.ID)
		}
		active := isSelected && !decoration.Group
		if variant == "branch" {
			left = 8 + 20*float32(depth)
			if len(selected) == 0 {
				active = state.cursor == item.ID
			}
		}
		row.Style(sty.PaddingStart(left)).AccessSelected(active)
		if active {
			row.Style(sty.Background(palette.Active))
		} else {
			row.Style(sty.Hover(sty.Background(palette.Hover)))
		}
		path := state.paths[item.ID]
		if variant == "branch" && depth > 0 {
			row.Draw(func(painter *ui.Painter, bounds ui.Rect) {
				middle := bounds.Y + bounds.H/2
				horizontal := bounds.X + left - 14
				end := bounds.Y + bounds.H
				if !path[len(path)-1] {
					end = middle
				}
				nativeTreeDashedLine(painter, horizontal, bounds.Y, horizontal, end, bounds.H/14, palette.MutedForeground.Alpha(0.65))
				nativeTreeDashedLine(painter, horizontal, middle, horizontal+8, middle, bounds.H/14, palette.MutedForeground.Alpha(0.65))
			})
		} else if guides {
			row.Draw(func(painter *ui.Painter, bounds ui.Rect) {
				visible := max(0, len(path)-1-skip)
				for column := 0; column < visible; column++ {
					last := column+1 == visible
					continued := path[skip+column+1]
					if !last && !continued {
						continue
					}
					horizontal := bounds.X + 10.5 + indent*float32(column)
					middle := bounds.Y + bounds.H/2
					end := bounds.Y + bounds.H
					if last && !continued {
						end = middle
					}
					guide := palette.MutedForeground.Alpha(0.5)
					nativeTreeDashedLine(painter, horizontal, bounds.Y, horizontal, end, bounds.H/14, guide)
					if last {
						nativeTreeDashedLine(painter, horizontal, middle, horizontal+indent-4, middle, bounds.H/14, guide)
					}
				}
			})
		}
		if folder {
			prior := state.expanded.PeekHas(item.ID)
			ui.Watch(parts.Expanded, func(next, _ bool) {
				if prior == next {
					return
				}
				prior = next
				kind := "collapse"
				if next {
					kind = "expand"
				}
				emit(item.ID, kind, nil)
			})
		}
		ui.DynamicOn(parts.Expanded, func(expanded bool) {
			var open *bool
			if folder {
				open = &expanded
			}
			if variant == "branch" && folder {
				glyph := icons.ChevronRight
				if expanded {
					glyph = icons.ChevronDown
				}
				ui.Icon(glyph).Style(sty.Size(12))
			}
			if variant == "resource" {
				binding.renderTreeContent(view, palette, item, decoration, open, emit)
			} else {
				nativeText(view, item.Label).Style(sty.SingleLine(true), sty.Grow(1), sty.MinWidth(0))
			}
		})
		var clicks int
		var modifiers ui.Modifiers
		row.OnClick(func() {
			selectRow(item.ID, modifiers)
			cursor.Set(item.ID)
			row.Focus()
			if modifiers&(ui.Shift|ui.Cmd|ui.Ctrl) == 0 {
				if folder {
					parts.Toggle()
				} else if !doubleOpen || clicks == 2 {
					emit(item.ID, "open", nil)
				}
			}
			clicks, modifiers = 0, 0
		})
		row.ObserveInput(func(event ui.InputEvent) {
			if event.Kind == ui.InputPointerDown && event.Button == 0 {
				clicks, modifiers = event.Clicks, event.Mods
			}
			if event.Kind == ui.InputPointerDown && event.Button == 1 && !item.Disabled {
				emit(item.ID, "context", nil)
			}
		})
		row.ContextMenu(func(menu *ui.Menu) {
			nativeTreeMenu(menu, item.Menu, func(entry nativeMenuItem) {
				emit(item.ID, "menu", nativeTreeAction(entry))
			})
		})
		if !item.Disabled {
			row.Drag(nativeTreeDrag{owner: binding.state, tree: identity, item: item.ID})
			row.OnDrop(func(drag nativeTreeDrag, _ ui.Point) {
				if drag.owner == binding.state && drag.tree == identity && drag.item != item.ID {
					emit(item.ID, "drop", map[string]any{"source": drag.item})
				}
			})
			if externalFiles {
				row.OnFileDrop(func(files []string) { binding.publishDroppedFiles(identity, item.ID, files) })
			}
		}
		for _, shortcut := range []struct {
			modifiers ui.Modifiers
			key       ui.Key
			action    string
		}{{ui.Cmd, ui.KeyA, "select_all"}, {ui.Cmd, ui.KeyC, "copy"}, {ui.Cmd, ui.KeyX, "cut"}, {ui.Cmd, ui.KeyV, "paste"}, {0, ui.KeyF2, "rename"}} {
			row.OnShortcut(shortcut.modifiers, shortcut.key, func() { emit(item.ID, "command", map[string]any{"action": shortcut.action}) })
		}
	}).Expanded(state.expanded).Select(cursor).RowHeight(29).RowLabel(func(item nativeTreeItem) string { return item.Label })
	root := tree.Element.Style(sty.Size(sty.Fill), sty.MinWidth(0), sty.Overflow(sty.Scroll))
	tree.OnKey(func(event ui.KeyEvent) bool {
		if next := cursor.Peek(); next != "" && next != state.cursor {
			selectRow(next, event.Mods)
		}
		return false
	})
	root.ContextMenu(func(menu *ui.Menu) {
		nativeTreeMenu(menu, rootMenu, func(entry nativeMenuItem) {
			emit("", "menu", nativeTreeAction(entry))
		})
	})
	if externalFiles {
		root.OnFileDrop(func(files []string) { binding.publishDroppedFiles(identity, "", files) })
	}
	return root, nil
}

func nativeTreeAction(item nativeMenuItem) map[string]any {
	value := map[string]any{"action": item.ID}
	if len(item.Value) != 0 && string(item.Value) != "null" {
		value["value"] = item.Value
	}
	return value
}

func nativeTreeMenu(menu *ui.Menu, items []nativeMenuItem, choose func(nativeMenuItem)) {
	for _, item := range items {
		if item.Separator {
			menu.Separator()
			continue
		}
		menu.Item(item.Label).Disabled(item.Disabled || item.Enabled != nil && !*item.Enabled).OnClick(func() { choose(item) })
	}
}

func nativeTreeDashedLine(painter *ui.Painter, startX, startY, endX, endY, dash float32, color sty.Color) {
	if dash <= 0 {
		return
	}
	if startX == endX {
		for position := startY; position < endY; position += dash * 2 {
			painter.Line(startX, position, endX, min(position+dash, endY), 1, color)
		}
	} else {
		for position := startX; position < endX; position += dash * 2 {
			painter.Line(position, startY, min(position+dash, endX), endY, 1, color)
		}
	}
}

func (binding *NativeBinding) renderTreeContent(view *ui.Context, palette *theme.Palette, item nativeTreeItem, decoration nativeTreeDecoration, open *bool, emit func(string, string, map[string]any)) {
	if !decoration.Group {
		glyph := item.Icon
		if glyph == "" {
			glyph = "file"
			if open != nil {
				glyph = "folder"
			}
		}
		if glyph == "folder" && open != nil && *open {
			glyph = "folder-open"
		}
		size := decoration.IconSize
		if size == 0 {
			size = 16
		}
		if icon := nativeIcon(glyph); icon != nil {
			ui.Icon(icon).Style(sty.Size(size), sty.TextColor(nativeTone(palette, decoration.IconTone)))
		}
	}
	ui.Row().Style(sty.Grow(1), sty.MinWidth(0), sty.Gap(8)).Children(func() {
		nativeText(view, item.Label).Style(sty.Grow(1), sty.MinWidth(0), sty.SingleLine(true))
		if decoration.Detail != "" {
			nativeText(view, decoration.Detail).Style(sty.TextColor(palette.MutedForeground), sty.SingleLine(true), sty.Shrink(1))
		}
	})
	if decoration.BadgesWidth != nil || len(decoration.Badges) > 0 {
		badges := ui.Row().Style(sty.Gap(8), sty.Justify(sty.End), sty.Shrink(0))
		if decoration.BadgesWidth != nil {
			badges.Style(sty.Width(*decoration.BadgesWidth))
		}
		badges.Children(func() {
			for _, badge := range decoration.Badges {
				nativeText(view, badge.Text).Style(sty.FontSize(kit.BadgeFont), sty.TextColor(nativeTone(palette, badge.Tone)))
			}
		})
	}
	if decoration.Group {
		glyph := icons.ChevronRight
		if open != nil && *open {
			glyph = icons.ChevronDown
		}
		ui.Icon(glyph).Style(sty.Size(12))
	}
	if check := decoration.Check; check != nil {
		state := ui.CheckOff
		if check.Checked {
			state = ui.CheckOn
		}
		if check.Mixed {
			state = ui.CheckMixed
		}
		ui.CheckboxState(ui.NewSignal(state), "").Key(check.ID).Label(check.Label).Disabled(check.Disabled).OnChange(func() { emit(item.ID, "check", nil) })
	}
}
