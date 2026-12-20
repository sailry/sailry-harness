package plugins

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"

	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type nativeTableCache struct {
	columns    []string
	rows       [][]string
	cells      [][]nativeTableCell
	revision   string
	page       int
	widths     []float32
	alignments []string
	details    [][]string
	rowIDs     []string
	fill       *int
	resizable  bool
	rowHeight  float32
	header     bool
	stripe     bool
	bordered   bool
	empty      string
	emptyIcon  string
	menu       []nativeMenuItem
	err        error
}

func sameTableRows(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 || unsafe.SliceData(a) == unsafe.SliceData(b) {
		return true
	}
	return reflect.DeepEqual(a, b)
}

type tableDraft struct {
	layout    *ui.Signal[ui.TableLayout]
	selected  *ui.Signal[int]
	selection *ui.Set[int]
	revision  string
	page      int
	rows      [][]string
	rowIDs    []string
}

type nativeTableLine struct {
	Text      string `json:"text"`
	Icon      string `json:"icon"`
	Tone      string `json:"tone"`
	TextTone  string `json:"text_tone"`
	Badge     string `json:"badge"`
	BadgeIcon string `json:"badge_icon"`
	Note      string `json:"note"`
	Chip      string `json:"chip"`
	Meter     *struct {
		Value float64  `json:"value"`
		Label string   `json:"label"`
		Tone  string   `json:"tone"`
		Icon  string   `json:"icon"`
		Width *float32 `json:"width"`
		Fill  bool     `json:"fill"`
	} `json:"meter"`
}

type nativeTableCell struct {
	Primary   nativeTableLine  `json:"primary"`
	Secondary *nativeTableLine `json:"secondary"`
}

func parseNativeTable(props map[string]json.RawMessage) *nativeTableCache {
	columns := nativeProp(props, "columns", []string{})
	rows := nativeProp(props, "rows", [][]string{})
	cells := nativeProp(props, "cells", [][]nativeTableCell{})
	revision := nativeProp(props, "revision", "")
	page := nativeProp(props, "page", 0)
	if page < 0 {
		return &nativeTableCache{err: hostInvalid("invalid plugin table bounds")}
	}
	for _, row := range rows {
		if len(row) != len(columns) {
			return &nativeTableCache{err: hostInvalid("plugin table row width differs from its columns")}
		}
	}
	widths := nativeProp(props, "widths", []float32{})
	alignments := nativeProp(props, "alignments", []string{})
	details := nativeProp(props, "details", [][]string{})
	rowIDs := nativeProp(props, "row_ids", []string{})
	fill := nativeProp[*int](props, "fill", nil)
	if len(cells) != 0 && len(cells) != len(rows) || len(details) != 0 && len(details) != len(rows) {
		return &nativeTableCache{err: hostInvalid("plugin table cells differ from its rows")}
	}
	for _, row := range cells {
		if len(row) != len(columns) {
			return &nativeTableCache{err: hostInvalid("plugin table cell width differs from its columns")}
		}
		for _, cell := range row {
			if !validTableLine(cell.Primary) || cell.Secondary != nil && !validTableLine(*cell.Secondary) {
				return &nativeTableCache{err: hostInvalid("invalid plugin table cell")}
			}
		}
	}
	for _, row := range details {
		if len(row) != len(columns) {
			return &nativeTableCache{err: hostInvalid("plugin table details differ from its columns")}
		}
	}
	for _, width := range widths {
		if !finiteNumber(float64(width)) || width < 16 || width > 4096 {
			return &nativeTableCache{err: hostInvalid("invalid plugin table column width")}
		}
	}
	for _, alignment := range alignments {
		if alignment != "start" && alignment != "end" {
			return &nativeTableCache{err: hostInvalid("invalid plugin table alignment")}
		}
	}
	for _, bound := range []struct {
		name    string
		minimum float32
	}{{"row_height", 32}, {"header_height", 24}} {
		if height := nativeProp[*float32](props, bound.name, nil); height != nil && (!finiteNumber(float64(*height)) || *height < bound.minimum || *height > 96) {
			return &nativeTableCache{err: hostInvalid("invalid plugin table height")}
		}
	}
	if fill != nil && (*fill < 0 || *fill >= len(columns)) {
		return &nativeTableCache{err: hostInvalid("invalid plugin table fill column")}
	}
	if len(rowIDs) != 0 {
		if len(rowIDs) != len(rows) {
			return &nativeTableCache{err: hostInvalid("plugin table identifiers differ from its rows")}
		}
		unique := map[string]struct{}{}
		for _, identity := range rowIDs {
			if _, exists := unique[identity]; exists {
				return &nativeTableCache{err: hostInvalid("plugin table identifiers must be unique")}
			}
			unique[identity] = struct{}{}
		}
	}
	return &nativeTableCache{
		columns:    columns,
		rows:       rows,
		cells:      cells,
		revision:   revision,
		page:       page,
		widths:     widths,
		alignments: alignments,
		details:    details,
		rowIDs:     rowIDs,
		fill:       fill,
		resizable:  nativeProp(props, "resizable", true),
		rowHeight:  nativeProp(props, "row_height", float32(32)),
		header:     nativeProp(props, "header", true),
		stripe:     nativeProp(props, "stripe", false),
		bordered:   nativeProp(props, "bordered", true),
		empty:      nativeProp(props, "empty", ""),
		emptyIcon:  nativeProp(props, "empty_icon", ""),
		menu:       nativeProp(props, "menu", []nativeMenuItem{}),
	}
}

func (binding *NativeBinding) renderTable(view *ui.Context, element NativeElement, _ func(), _ func(CallbackRef, json.RawMessage)) (ui.Element, error) {
	identity, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	var cached *nativeTableCache
	if element.cache != nil && element.cache.table != nil {
		cached = element.cache.table
	} else {
		cached = parseNativeTable(props)
		if element.cache != nil {
			element.cache.table = cached
		}
	}
	if cached.err != nil {
		return ui.Element{}, cached.err
	}
	columns := cached.columns
	rows := cached.rows
	cells := cached.cells
	revision := cached.revision
	page := cached.page
	widths := cached.widths
	alignments := cached.alignments
	details := cached.details
	rowIDs := cached.rowIDs
	fill := cached.fill
	first := len(rows)
	if page <= len(rows)/50 {
		first = page * 50
	}
	count := min(50, len(rows)-first)
	binding.state.mu.Lock()
	state := binding.state.tables[identity]
	if state == nil {
		state = &tableDraft{selected: ui.NewSignal(-1), selection: ui.NewSet[int](), layout: ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal)}
		binding.state.tables[identity] = state
	} else if state.revision != revision || state.page != page || !sameTableRows(state.rows, rows) {
		retained := map[string]struct{}{}
		for _, index := range state.selection.PeekKeys() {
			absolute := index + state.page*50
			if absolute >= 0 && absolute < len(state.rowIDs) {
				retained[state.rowIDs[absolute]] = struct{}{}
			}
		}
		selected := -1
		var selection []int
		for index := 0; index < count; index++ {
			if first+index >= len(rowIDs) {
				break
			}
			if _, exists := retained[rowIDs[first+index]]; exists {
				selection = append(selection, index)
				if selected < 0 {
					selected = index
				}
			}
		}
		state.selected = ui.NewSignal(selected)
		state.selection = ui.NewSet(selection...)
	}
	state.revision, state.page = revision, page
	state.rows = rows
	state.rowIDs = rowIDs
	binding.state.mu.Unlock()

	definitions := make([]ui.TableColumn, len(columns))
	fixed := !cached.resizable
	for index, label := range columns {
		column := ui.TableColumn{Title: label, ID: strconv.Itoa(index), Width: 180, MinWidth: 16, MaxWidth: 4096, Fixed: fixed}
		if index < len(widths) && finiteNumber(float64(widths[index])) && widths[index] > 0 {
			column.Width = widths[index]
		}
		if index < len(alignments) && alignments[index] == "end" {
			column.Align = sty.End
		}
		if fill != nil && *fill == index {
			column.MinWidth = column.Width
			column.Width = 0
		}
		definitions[index] = column
	}
	emit := func(kind string, row, column *int, action string) {
		selected := []int{}
		for _, index := range state.selection.PeekKeys() {
			selected = append(selected, index+first)
		}
		slices.Sort(selected)
		event := map[string]any{"table": identity, "revision": revision, "kind": kind, "row": row, "column": column, "rows": selected}
		if action != "" {
			event["action"] = action
		}
		binding.emit("table", event)
	}
	menuItems := cached.menu
	cellMenu := func(menu *ui.Menu, row, column int) {
		for _, item := range menuItems {
			if item.Separator {
				menu.Separator()
				continue
			}
			menu.Item(item.Label).Disabled(item.Disabled || item.Enabled != nil && !*item.Enabled).OnClick(func() {
				absolute := row + first
				emit("action", &absolute, &column, item.ID)
			})
		}
	}
	// The frame, the header's fill and the rows' separators are Kit's table
	// look (kit.TableFrame, kit.TableCell), shared with the host's processes.
	rowHeight := cached.rowHeight
	header := cached.header
	stripe := cached.stripe
	const headHeight float32 = 32
	const cellPadding float32 = 6
	// Keep any optional alternate-row tint whisper-light so data stays primary.
	palette := theme.Of(view)
	stripeColor := palette.Foreground.Alpha(0.018)
	headerCell := func(cell ui.Element, _ int) {
		cell.Hidden(!header).Style(sty.FontSize(kit.RowFont), sty.TextColor(palette.MutedForeground))
	}
	result := ui.Column().Style(sty.Size(sty.Fill), sty.MinWidth(0))
	if len(columns) > 0 {
		// bordered:false is a table filling a region whose own edges bound
		// it, where a frame would draw a second border inside the first.
		if cached.bordered {
			kit.TableFrame(view, result)
		} else {
			kit.TableFlush(view, result)
		}
		if !header {
			result.Draw(nil)
		}
	}
	hovered := ui.NewSignal(false)
	pointer := ui.NewSignal(float32(0))
	result.OnHover(hovered.Set).OnPointerMove(func(_, y float32) { pointer.Set(y + result.Bounds().Y) })
	result.Children(func() {
		// MyGo fills a chosen row with its theme's accent, the app's
		// emphasis color: the table is built under the neutral theme, so a
		// chosen row takes the neutral selected fill, as the file picker's
		// and the host's processes do.
		var table ui.Element
		if len(columns) > 0 && (count > 0 || header) {
			area := ui.Themed(theme.Neutral(view)).Key("neutral").Style(sty.Background(sty.Transparent), sty.Width(sty.Fill), sty.MinHeight(0))
			if count > 0 {
				area.Style(sty.Grow(1))
			} else {
				area.Style(sty.Height(headHeight+1), sty.Shrink(0))
			}
			if !header {
				// The pinned MyGo table always builds a header and divider.
				// Hide its header cells from display and accessibility, and clip
				// that fixed-height strip above the frame; row interaction and
				// column layout still belong to ui.Table.
				area.Style(sty.Margin(-headHeight-1, 0, 0, 0))
			}
			area.Children(func() {
				indices := make([]int, count)
				for i := range indices {
					indices[i] = i
				}
				grid := ui.Table(indices, func(i int) int { return i }, definitions, func(row, column int) {
					absolute := first + row
					// A row is row_height high with the cell's padding, and
					// its content is centered in it.
					cell := kit.TableCell(view, rowHeight, row+1 == count, func(bounds ui.Rect) sty.Color {
						over := hovered.Peek() && pointer.Peek() >= bounds.Y-cellPadding && pointer.Peek() < bounds.Y+bounds.H+cellPadding
						if stripe && absolute%2 == 1 && !state.selection.PeekHas(row) && !over {
							return stripeColor
						}
						return sty.Transparent
					}).Style(sty.Gap(3))
					if stripe && absolute%2 == 1 {
						ui.Effect(func() { hovered.Get(); pointer.Get(); state.selection.Has(row); cell.Repaint() })
					}
					if index := column; index < len(alignments) && alignments[index] == "end" {
						cell.Style(sty.Align(sty.End))
					}
					if absolute < len(details) {
						cell.Tooltip(details[absolute][column])
					} else {
						cell.Tooltip(rows[absolute][column])
					}
					cell.Children(func() {
						if absolute < len(cells) && column < len(cells[absolute]) {
							binding.renderTableLine(view, palette, cells[absolute][column].Primary, false)
							if secondary := cells[absolute][column].Secondary; secondary != nil {
								binding.renderTableLine(view, palette, *secondary, true)
							}
						} else {
							nativeText(view, rows[absolute][column]).Style(sty.FontFeatures("tnum"), sty.SingleLine(true))
						}
					})
				}).Style(sty.Grow(1), sty.Width(sty.Fill))
				grid.HeaderCell(headerCell).CellMenu(cellMenu).Select(state.selected).SelectMany(state.selection).Columns(state.layout).RowHeight(rowHeight)
				grid.Rows.RowStyle(sty.Of(sty.BorderWidth(0, 0, 1, 0), sty.BorderColor(palette.Border.Alpha(0.55))))
				grid.OnActivate(func(row int) { absolute := first + row; emit("open", &absolute, nil, "") })
				table = grid.Element
			})
		}
		if count == 0 {
			ui.Column().Key("empty").Style(sty.Grow(1), sty.Width(sty.Fill), sty.MinHeight(0), sty.Align(sty.Center), sty.Justify(sty.Center)).Children(func() {
				kit.Result(view, kit.ResultProps{Title: cached.empty, Icon: nativeIcon(cached.emptyIcon)})
			})
			return
		}
		table.OnChange(func() {
			var row *int
			if state.selected.Peek() >= 0 {
				absolute := state.selected.Peek() + first
				row = &absolute
			}
			emit("selection", row, nil, "")
		})
		table.OnShortcut(ui.Cmd, ui.KeyC, func() {
			selected := []int{}
			for _, index := range state.selection.PeekKeys() {
				selected = append(selected, index+first)
			}
			slices.Sort(selected)
			lines := make([]string, 0, len(selected))
			for _, row := range selected {
				if row < len(rows) {
					lines = append(lines, strings.Join(rows[row], "\t"))
				}
			}
			view.WriteClipboardThen(strings.Join(lines, "\n"), func(err error) {
				if err != nil {
					binding.fail(err)
				}
			})
			var firstSelected *int
			if len(selected) > 0 {
				firstSelected = &selected[0]
			}
			emit("copy", firstSelected, nil, "")
		})
	})
	return result, nil
}

func validTableLine(line nativeTableLine) bool {
	if utf8.RuneCountInString(line.Badge) > 2 {
		return false
	}
	if meter := line.Meter; meter != nil && (!finiteNumber(meter.Value) || meter.Value < 0 || meter.Value > 100 || meter.Width != nil && (!finiteNumber(float64(*meter.Width)) || *meter.Width < 16 || *meter.Width > 240)) {
		return false
	}
	return true
}

func (binding *NativeBinding) renderTableLine(view *ui.Context, palette *theme.Palette, line nativeTableLine, secondary bool) {
	ui.Row().Style(sty.Gap(8), sty.MinWidth(0), sty.Align(sty.Center)).Children(func() {
		if line.Badge != "" || line.BadgeIcon != "" {
			ui.Box().Style(sty.Size(18), sty.Radius(5), sty.Background(palette.Muted), sty.Align(sty.Center), sty.Justify(sty.Center)).Children(func() {
				if icon := nativeIcon(line.BadgeIcon); icon != nil {
					ui.Icon(icon).Style(sty.Size(12))
				} else {
					nativeText(view, line.Badge).Style(sty.FontSize(kit.BadgeFont), sty.TextColor(palette.MutedForeground))
				}
			})
		}
		color := palette.Foreground
		if secondary {
			color = palette.MutedForeground
		}
		if icon := nativeIcon(line.Icon); icon != nil {
			tint := palette.MutedForeground
			if line.Tone != "" {
				tint = nativeTone(palette, line.Tone)
			}
			ui.Icon(icon).Style(sty.Size(15), sty.TextColor(tint))
		}
		if line.TextTone != "" {
			color = nativeTone(palette, line.TextTone)
		}
		nativeText(view, line.Text).Style(sty.FontFeatures("tnum"), sty.SingleLine(true), sty.TextColor(color))
		if line.Note != "" {
			nativeText(view, line.Note).Style(sty.TextColor(palette.MutedForeground), sty.SingleLine(true))
		}
		if line.Chip != "" {
			kit.Badge(view, line.Chip, kit.Neutral)
		}
		if meter := line.Meter; meter != nil {
			width := float32(36)
			if meter.Width != nil {
				width = *meter.Width
			}
			width = min(max(width, 16), 240)
			progress := ui.ProgressBar(min(max(meter.Value, 0), 100)/100).Label(meter.Label).Style(sty.Width(width), sty.TextColor(nativeTone(palette, meter.Tone)))
			if meter.Fill {
				progress.Style(sty.Grow(1))
			}
			if icon := nativeIcon(meter.Icon); icon != nil {
				ui.Icon(icon).Style(sty.Size(12), sty.TextColor(nativeTone(palette, meter.Tone)))
			}
		}
	})
}

func nativeTone(palette *theme.Palette, name string) sty.Color {
	switch name {
	case "primary":
		return palette.Primary
	case "muted":
		return palette.MutedForeground
	case "warning":
		return palette.Warning
	case "success":
		return palette.Success
	case "danger":
		return palette.Danger
	case "info":
		return palette.Info
	case "chart_1", "chart_2", "chart_3", "chart_4", "chart_5", "chart_6", "chart_7", "chart_8":
		return palette.Chart[name[len("chart_")]-'1']
	}
	return palette.Foreground
}

type pickerDraft struct {
	open     *ui.Signal[bool]
	source   bool
	query    *ui.Signal[string]
	selected *ui.Signal[int]
}

func (binding *NativeBinding) renderPicker(view *ui.Context, element NativeElement, _ func(), _ func(CallbackRef, json.RawMessage)) (ui.Element, error) {
	identity, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	items := nativeProp(props, "items", []map[string]json.RawMessage{})
	if len(items) > 4096 {
		return ui.Element{}, hostInvalid("picker item limit exceeded")
	}
	binding.state.mu.Lock()
	state := binding.state.pickers[identity]
	source := nativeProp(props, "open", false)
	if state == nil {
		state = &pickerDraft{open: ui.NewSignal(source), source: source, query: ui.NewSignal(""), selected: ui.NewSignal(0)}
		binding.state.pickers[identity] = state
	} else if source != state.source {
		state.source = source
		state.open = ui.NewSignal(source)
	}
	binding.state.mu.Unlock()
	var values []map[string]json.RawMessage
	commands := func() []kit.CommandItem {
		commands := []kit.CommandItem{}
		values = nil
		query := strings.ToLower(state.query.Get())
		for _, item := range items {
			label := nativeProp(item, "label", "")
			if !strings.Contains(strings.ToLower(label+" "+nativeProp(item, "detail", "")), query) {
				continue
			}
			commands = append(commands, kit.CommandItem{ID: nativeProp(item, "id", ""), Label: label, Detail: nativeProp(item, "detail", ""), Icon: nativeIcon(nativeProp(item, "icon", "")), Group: nativeProp(item, "group", ""), Folder: nativeProp(item, "submenu", false), Checked: nativeProp(item, "checked", false), Disabled: nativeProp(item, "disabled", false)})
			values = append(values, item)
		}
		return commands
	}
	kit.Command(view, identity, state.open, state.query, state.selected, commands, kit.CommandProps{Placeholder: nativeProp(props, "title", ""), Empty: nativeProp(props, "empty", "")}, func(index int) {
		if index < 0 || index >= len(values) {
			return
		}
		item := values[index]
		binding.emit("picker", map[string]any{"picker": identity, "kind": "select", "id": nativeProp(item, "id", ""), "value": optionalRaw(item, "value")})
	})
	ui.Watch(state.open.Get, func(open, was bool) {
		if was && !open {
			binding.emit("picker", map[string]any{"picker": identity, "kind": "close"})
		}
	})
	return ui.Box().Style(sty.Size(0)), nil
}
