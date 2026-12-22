package plugins

import (
	"encoding/json"
	"slices"
	"strings"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type modalDraft struct {
	open   bool
	source bool
}

func (binding *NativeBinding) renderLayout(view *ui.Context, element NativeElement, children func(), _ func(CallbackRef, json.RawMessage)) (ui.Element, error) {
	identity, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	palette := theme.Of(view)
	switch element.Export {
	case "SettingsPage":
		// The application's own settings page: one centered column.
		return kit.Page(view, identity, nativeProp(props, "title", ""), nativeProp(props, "description", ""), children), nil
	case "SettingsGroup":
		var renderErr error
		first := 0
		headerAction := nativeProp(props, "header_action", false) && len(element.Children) > 0
		if headerAction {
			first = 1
		}
		result := ui.Column().Style(sty.Width(sty.Fill), sty.Gap(12)).Children(func() {
			if nativeProp(props, "heading", true) {
				ui.Row().Style(sty.Width(sty.Fill), sty.MinHeight(28), sty.Gap(12)).Children(func() {
					nativeText(view, nativeProp(props, "title", "")).Style(sty.Grow(1), sty.TextColor(palette.Foreground))
					if headerAction {
						ui.Row().Style(sty.Shrink(0), sty.Gap(8), sty.Justify(sty.End)).Children(func() {
							renderErr = renderNativeChildren(view, element, element.Children[:1])
						})
					}
				})
			}
			rows := func() {
				if renderErr != nil {
					return
				}
				// A group with an icon on one row keeps every row's text
				// aligned behind the slot.
				lead := binding.state.rowLead
				binding.state.rowLead = slices.ContainsFunc(element.Children[first:], rowHasIcon)
				defer func() { binding.state.rowLead = lead }()
				if nativeProp(props, "sortable", false) {
					renderErr = binding.renderSortable(view, element, identity, props, element.Children[first:])
				} else {
					renderErr = renderNativeChildren(view, element, element.Children[first:])
				}
			}
			if nativeProp(props, "variant", "") == "outline" {
				ui.Column().Style(sty.BorderWidth(1), sty.BorderColor(palette.Border), sty.Radius(palette.RadiusLg), sty.PaddingX(16)).Dividers(sty.Rule{Width: 1, Color: palette.Border}).Style(sty.TextColor(palette.SurfaceForeground)).Children(rows)
			} else {
				kit.Card(view, rows)
			}
		})
		return result, renderErr
	case "SettingsRow":
		label, description := nativeProp(props, "label", ""), nativeProp(props, "description", "")
		if nativeProp(props, "wide", false) {
			return kit.WideRow(view, identity, label, description, children), nil
		}
		var control func()
		if len(element.Children) > 0 {
			control = children
		}
		// The slot holds the row's icon, or stays empty beside rows that
		// have one; a name no icon set knows draws nothing.
		name := nativeProp(props, "icon", "")
		icon := nativeIcon(name)
		colored := icons.Colored(name)
		var lead func()
		if icon != nil || binding.state.rowLead {
			lead = func() {
				if icon != nil {
					if colored {
						ui.Image(icon).Fit(ui.Contain).Element.Style(sty.Size(rowIconSize))
					} else {
						ui.Icon(icon).Style(sty.FontSize(rowIconSize))
					}
				}
			}
		}
		return kit.LeadRow(view, identity, lead, label, description, control), nil
	case "CardList":
		// Rows stand 8 apart, as a card SelectableRow list's gap_2 does.
		return ui.Column().Style(sty.Width(sty.Fill), sty.Gap(8)).Children(func() {
			if len(element.Children) > 0 {
				children()
				return
			}
			if nativeProp(props, "loading", false) {
				// The reference's loading card: two skeleton lines.
				kit.CardSurface(view, ui.Column().Style(sty.Width(sty.Fill), sty.Padding(24, 16), sty.Gap(12), sty.Radius(palette.RadiusLg), sty.BorderWidth(1), sty.BorderColor(palette.Border))).Children(func() {
					kit.Skeleton(view, kit.SkeletonProps{Width: 160, Height: 16})
					kit.Skeleton(view, kit.SkeletonProps{Width: 256, Height: 16, Secondary: true})
				})
				return
			}
			if label := nativeProp(props, "empty_label", ""); label != "" && nativeProp(props, "loaded", true) {
				kit.Result(view, kit.ResultProps{Title: label, Icon: nativeIconOr(nativeProp(props, "empty_icon", ""), icons.Inbox), Card: true}).Style(sty.Width(sty.Fill))
			}
		}), nil
	case "CardRow":
		// A card row keeps the application's row metrics.
		return kit.CardSurface(view, ui.Row().Style(sty.Width(sty.Fill), sty.MinWidth(0), sty.MinHeight(kit.RowMinHeight), sty.Padding(kit.RowPad, 16), sty.Gap(12), sty.Radius(palette.RadiusLg), sty.BorderWidth(1), sty.BorderColor(palette.Border))).Children(children), nil
	case "CardColumn":
		// The reference's column widths: w_32 and w_48 metadata, a w_12
		// control, a title that takes the rest from min_w_24.
		column := ui.Column().Style(sty.MinWidth(0), sty.Gap(4), sty.FontSize(14))
		switch nativeProp(props, "variant", "content") {
		case "leading":
			column.Style(sty.Shrink(0))
		case "title":
			column.Style(sty.Grow(1), sty.Basis(0), sty.MinWidth(96))
		case "metadata":
			column.Style(sty.Width(128), sty.Shrink(0), sty.TextColor(palette.MutedForeground))
		case "wide_metadata":
			column.Style(sty.Width(192), sty.Shrink(0), sty.TextColor(palette.MutedForeground))
		case "control":
			column.Style(sty.Width(48), sty.Shrink(0), sty.Align(sty.Center), sty.Justify(sty.Center))
		case "inline":
			column = ui.Row().Style(sty.Shrink(0), sty.Gap(8), sty.FontSize(14), sty.TextColor(palette.MutedForeground))
		case "actions":
			gap := float32(8)
			if nativeProp(props, "spacing", "") == "regular" {
				gap = 12
			}
			column = ui.Row().Style(sty.Shrink(0), sty.Gap(gap))
		default:
			column.Style(sty.Grow(1), sty.Basis(0))
		}
		return column.Children(children), nil
	case "CardSummary":
		return ui.Row().Style(sty.MinWidth(0), sty.Grow(1), sty.Basis(0), sty.Gap(12)).Children(func() {
			children()
			ui.Column().Style(sty.Grow(1), sty.Basis(0), sty.MinWidth(0), sty.Gap(kit.TitleGap)).Children(func() {
				nativeText(view, nativeProp(props, "title", "")).Style(sty.FontSize(kit.RowFont), sty.SingleLine(true))
				subtitle := nativeProp(props, "subtitle", "")
				icon := nativeIcon(nativeProp(props, "icon", ""))
				if subtitle == "" && icon == nil {
					return
				}
				ui.Row().Style(sty.MinWidth(0), sty.Gap(8), sty.TextColor(palette.MutedForeground)).Children(func() {
					if icon != nil {
						ui.Icon(icon).Style(sty.FontSize(16), sty.Shrink(0))
					}
					nativeText(view, subtitle).Style(sty.FontSize(kit.RowFont), sty.SingleLine(true), sty.Shrink(1), sty.MinWidth(0))
				})
			})
		}), nil
	case "PanelHeader":
		height := float32(48)
		if nativeProp(props, "size", "") == "row" {
			height = 32
		}
		// The details' first full header is the Shell sidebar header's: its
		// content sits beside the column's toggle rather than in a row of
		// its own under it. Row headers stay where the details draw them.
		if height == 48 && binding.state.drawingDetails && binding.state.detailsHeading == nil {
			gap, content := nativeProp(props, "gap", float32(8)), element.Children
			binding.SetDetailsHeading(func(header *ui.Context) error {
				var err error
				ui.Row().Key("panel-header").Style(sty.Grow(1), sty.MinWidth(0), sty.Height(sty.Fill), sty.Align(sty.Center), sty.Gap(gap)).Children(func() {
					err = renderNativeChildren(header, element, content)
				})
				return err
			})
			return ui.Box().Style(sty.Size(0)), nil
		}
		header := ui.Row().Style(sty.Width(sty.Fill), sty.Height(height), sty.Shrink(0), sty.PaddingX(nativeProp(props, "padding", float32(12))), sty.Gap(nativeProp(props, "gap", float32(8))))
		if nativeProp(props, "bordered", false) {
			header.Style(sty.BorderWidth(0, 0, 1, 0), sty.BorderColor(palette.Border))
		}
		if nativeProp(props, "surface", "") == "content" {
			header.Style(sty.Background(palette.Background))
		}
		return header.Children(children), nil
	case "EmptyState":
		// Kit's empty state, placed as the reference places its variants: a
		// panel centers it in the space it is given, a list keeps its own
		// height, a card frames it.
		variant := nativeProp(props, "variant", "panel")
		result := ui.Column().Style(sty.Width(sty.Fill), sty.MinWidth(0), sty.Align(sty.Center), sty.Justify(sty.Center))
		switch {
		case variant == "panel":
			// The reference's panel is size_full in whatever holds it.
			result.Style(sty.Size(sty.Fill), sty.Grow(1), sty.MinHeight(0))
		case nativeProp(props, "fill_height", false):
			result.Style(sty.Grow(1), sty.Height(sty.Percent(100)), sty.MinHeight(0))
		}
		if nativeProp(props, "vertical_align", "") == "start" {
			result.Style(sty.Justify(sty.Start))
		}
		if variant == "panel" {
			// The reference pads the panel 24 and stacks the package's own
			// children 16 under the state.
			result.Style(sty.Padding(24), sty.Gap(16))
		}
		return result.Children(func() {
			state := kit.Result(view, kit.ResultProps{
				Title: nativeProp(props, "label", ""),
				Icon:  nativeIconOr(nativeProp(props, "icon", ""), icons.Inbox),
				Card:  variant == "card",
			})
			switch variant {
			case "panel":
				state.Style(sty.Padding(0))
			case "card":
				state.Style(sty.Width(sty.Fill))
			}
			children()
		}), nil
	case "Loading":
		return ui.Box().Style(sty.Size(sty.Fill), sty.Align(sty.Center), sty.Justify(sty.Center)).Children(func() { kit.Loader(view, 20) }), nil
	case "InputSurface":
		return ui.Column().Style(sty.Width(sty.Fill), sty.Gap(8), sty.Radius(palette.RadiusLg), sty.Background(palette.Muted)).Children(children), nil
	case "StatusList":
		return binding.renderStatusList(view, props, children), nil
	case "ScrollRegion":
		height := nativeProp(props, "max_height", float32(520))
		if !finiteNumber(float64(height)) || height <= 0 {
			height = 520
		}
		return ui.ScrollView().Style(sty.Width(sty.Fill), sty.MaxHeight(height), sty.MinWidth(0), sty.MinHeight(0), sty.Gap(12)).Children(children), nil
	case "TextLine":
		return binding.renderTextLine(view, props)
	case "Tooltip":
		// The reference's trigger is a block filling its parent, so what
		// it holds is laid out as if the trigger were not there.
		result := ui.Column().Style(sty.Size(sty.Fill), sty.MinWidth(0), sty.MinHeight(0)).Children(children)
		kit.Tooltip(view, result, nativeProp(props, "text", ""))
		return result, nil
	case "Modal":
		return binding.renderModal(view, element, identity, props)
	case "Details":
		return ui.Column().Style(sty.Gap(12)).Children(func() {
			if subtitle := nativeProp(props, "subtitle", ""); subtitle != "" {
				nativeText(view, subtitle).Style(sty.TextColor(palette.MutedForeground))
			}
			kit.Markdown(view, nativeProp(props, "content", ""), kit.MarkdownProps{})
		}), nil
	case "Collapse", "CollapseSlot":
		return binding.renderCollapse(view, element, identity, props, children)
	case "Workspace":
		return binding.renderWorkspace(view, element, identity, props, children)
	case "CardButton", "ComposedButton":
		return binding.renderActivityButton(view, element, identity, props, children), nil
	case "ClampedText":
		lines := nativeProp(props, "lines", 2)
		if lines < 1 || lines > 8 {
			lines = 2
		}
		color := palette.MutedForeground
		if nativeProp(props, "danger", false) {
			color = palette.Danger
		}
		return nativeText(view, nativeProp(props, "text", "")).Style(sty.MaxLines(lines), sty.MaxHeight(float32(lines)*20), sty.TextColor(color), sty.Overflow(sty.Clip)), nil
	case "HoverSwap":
		return binding.renderHoverSwap(view, element, children)
	case "ThinkingIcon":
		return kit.Indicator(view, kit.ThinkingOf(nativeProp(props, "phase", "")), 20), nil
	case "StatusRing":
		return binding.renderStatusRing(view, props), nil
	}
	return ui.Element{}, hostInvalid("unknown native layout")
}

// WorkspaceLayout is the current Workspace's column constraints. Widths are
// interpreted by the Shell, which owns their saved, user-adjustable state.
type WorkspaceLayout struct {
	ID                  string
	MinNavigationWidth  float32
	MinDetailsWidth     float32
	DefaultDetailsWidth float32
	DetailsLabel        string
}

func (binding *NativeBinding) WorkspaceLayout() WorkspaceLayout { return binding.state.workspace }

// WorkspaceSlotRevision advances only when the shell needs to redraw its
// deferred columns. Their render functions still receive every snapshot.
func (binding *NativeBinding) WorkspaceSlotRevision() uint64 { return binding.state.slotRevision }

func (binding *NativeBinding) clearWorkspace() {
	binding.state.slots = [2]*NativeElement{}
	binding.state.slotRevision++
	binding.state.workspace = WorkspaceLayout{}
	binding.state.navigationID = 0
	binding.state.detailsHeading = nil
	if binding.Navigation != nil {
		binding.Navigation(nil)
	}
	if binding.Details != nil {
		binding.Details(nil)
	}
	if binding.Invalidate != nil {
		binding.Invalidate()
	}
}

// renderWorkspace lays out a Workspace's children: its content, then the
// details the Shell's right sidebar shows unless has_details is false, then a
// resource column supplied to the Shell's left sidebar. A child with no place of
// its own stays under the content.
func (binding *NativeBinding) renderWorkspace(view *ui.Context, element NativeElement, identity string, props map[string]json.RawMessage, children func()) (ui.Element, error) {
	count := len(element.Children)
	details := binding.Details != nil && count > 1 && nativeProp(props, "has_details", true)
	navigation := count > 2 && nativeProp(props, "navigation", "none") == "resource"
	binding.state.workspace = WorkspaceLayout{
		ID:                  identity,
		MinNavigationWidth:  nativeProp(props, "min_navigation_width", float32(200)),
		MinDetailsWidth:     nativeProp(props, "min_details_width", float32(260)),
		DefaultDetailsWidth: nativeProp(props, "default_details_width", float32(400)),
		DetailsLabel:        nativeProp(props, "details_label", ""),
	}
	var slots [2]*NativeElement
	if navigation {
		if element.Children[2] == nil {
			return ui.Element{}, hostInvalid("workspace navigation is missing")
		}
		slots[0] = element.Children[2]
	}
	if details {
		if element.Children[1] == nil {
			return ui.Element{}, hostInvalid("workspace details are missing")
		}
		slots[1] = element.Children[1]
	}
	for index, next := range slots {
		old := binding.state.slots[index]
		if next == nil && old == nil || element.retainSlot != nil && element.retainSlot(old, next) {
			continue
		}
		binding.state.slots[index] = next
		binding.state.slotRevision++
	}
	var navigationID uint64
	if current := binding.state.slots[0]; current != nil {
		navigationID = current.ID
	}
	// The sidebar is built before the page, so it draws the previous
	// snapshot once. A changed snapshot asks for one more frame; stable
	// snapshots do not keep the window repainting.
	if binding.state.navigationID != navigationID {
		binding.state.navigationID = navigationID
		if binding.Invalidate != nil {
			binding.Invalidate()
		}
	}
	if binding.Navigation != nil {
		var render func(*ui.Context) error
		if navigation {
			child := element.Children[2:3]
			if element.retainChild != nil {
				element.retainChild(child[0])
			}
			render = func(target *ui.Context) error { return renderNativeChildren(target, element, child) }
		}
		binding.Navigation(render)
	}
	if binding.Details != nil {
		if details {
			child := element.Children[1:2]
			if element.retainChild != nil {
				element.retainChild(child[0])
			}
			binding.Details(func(target *ui.Context) error {
				// What the details draw may claim the sidebar's header
				// (DetailsHeading) each time it draws.
				state := binding.state
				had := state.detailsHeading != nil
				state.detailsHeading, state.drawingDetails = nil, true
				err := renderNativeChildren(target, element, child)
				state.drawingDetails = false
				if had != (state.detailsHeading != nil) && binding.Invalidate != nil {
					binding.Invalidate()
				}
				return err
			})
		} else {
			binding.state.detailsHeading = nil
			binding.Details(nil)
		}
	}
	if !details && !navigation {
		return ui.Column().Style(sty.Size(sty.Fill), sty.MinWidth(0), sty.MinHeight(0)).Children(children), nil
	}
	content := element.Children[:min(count, 2)]
	if details {
		content = content[:1]
	}
	var renderErr error
	result := ui.Column().Key("content").Style(sty.Size(sty.Fill), sty.MinWidth(0), sty.MinHeight(0)).Children(func() {
		renderErr = renderNativeChildren(view, element, content)
	})
	return result, renderErr
}

// DrawingDetails reports whether the element being drawn is in the details a
// Workspace gave the Shell's right sidebar.
func (binding *NativeBinding) DrawingDetails() bool { return binding.state.drawingDetails }

// SetDetailsHeading gives the sidebar's header what the details being drawn
// would otherwise show as their own first row.
func (binding *NativeBinding) SetDetailsHeading(draw func(*ui.Context) error) {
	binding.state.detailsHeading = draw
}

// DetailsHeading is what the details last drawn gave the sidebar's header.
func (binding *NativeBinding) DetailsHeading() func(*ui.Context) error {
	return binding.state.detailsHeading
}

// rowIconSize is a row's leading icon inside Kit's RowIcon slot.
const rowIconSize = 20

// rowHasIcon reports whether a group's child is a settings row whose icon
// name resolves.
func rowHasIcon(child *NativeElement) bool {
	if child.Module != "sailry/ui" || child.Export != "SettingsRow" {
		return false
	}
	_, props, err := nativeElementProps(child)
	return err == nil && nativeIcon(nativeProp(props, "icon", "")) != nil
}

// renderSortable draws a group's rows as Kit's sortable list: each behind
// its drag handle, a divider between them. A drop that moved a row is
// reported as a control event of the group, with the rows' identifiers in
// their new order; the package answers with its children in that order.
func (binding *NativeBinding) renderSortable(view *ui.Context, element NativeElement, identity string, props map[string]json.RawMessage, children []*NativeElement) error {
	label := nativeProp(props, "sort_label", "")
	if strings.TrimSpace(label) == "" {
		return hostInvalid("sortable group requires a sort label")
	}
	rows := slices.Clone(children)
	names := make(map[*NativeElement]string, len(rows))
	for _, row := range rows {
		name, _, err := nativeElementProps(row)
		if err != nil {
			return err
		}
		names[row] = name
	}
	var renderErr error
	lead := binding.state.rowLead
	kit.SortableList(view, &rows, func(row *NativeElement) string { return names[row] }, kit.SortableListProps{
		Divided:  true,
		Handle:   label,
		Disabled: nativeProp(props, "sort_disabled", false),
		OnMove: func(from, to int) {
			order := make([]string, len(rows))
			for index, row := range rows {
				order[index] = names[row]
			}
			binding.emit("control", map[string]any{"id": identity, "value": map[string]any{"from": from, "to": to, "order": order}})
		},
	}, func(row *NativeElement, handle func()) {
		handle()
		ui.Column().Style(sty.Grow(1), sty.Basis(0), sty.MinWidth(0), sty.MarginStart(8)).Children(func() {
			// Keyed rows and the lifted copy are mounted outside the group build.
			ui.Dynamic(func() {
				previous := binding.state.rowLead
				binding.state.rowLead = lead
				defer func() { binding.state.rowLead = previous }()
				if renderErr == nil {
					renderErr = renderNativeChildren(view, element, []*NativeElement{row})
				}
			})
		})
	})
	return renderErr
}

func (binding *NativeBinding) renderStatusList(view *ui.Context, props map[string]json.RawMessage, children func()) ui.Element {
	palette := theme.Of(view)
	rows := nativeProp(props, "items", []map[string]json.RawMessage{})
	return ui.Column().Style(sty.Size(sty.Fill), sty.MinWidth(0)).Children(func() {
		ui.ScrollView().Style(sty.Grow(1), sty.MinHeight(0), sty.Gap(8)).Children(func() {
			if body := nativeProp(props, "body", ""); body != "" && len(body) <= 32768 {
				nativeText(view, body)
			}
			if len(rows) == 0 {
				nativeText(view, nativeProp(props, "empty", "")).Style(sty.TextColor(palette.MutedForeground))
			}
			for _, row := range rows {
				text := nativeProp(row, "text", "")
				if len(text) > 32768 {
					continue
				}
				ui.Row().Key(nativeProp(row, "id", "")).Style(sty.Gap(8)).Children(func() {
					state := nativeProp(row, "state", "")
					if state == "in_progress" {
						kit.Busy(view)
					} else {
						icon := icons.CircleCheck
						if state == "completed" {
							icon = icons.Check
						}
						ui.Icon(icon).Style(sty.Size(14), sty.TextColor(palette.MutedForeground))
					}
					nativeText(view, text)
				})
			}
		})
		ui.Row().Style(sty.Justify(sty.End), sty.Gap(8)).Children(children)
	})
}

func (binding *NativeBinding) renderTextLine(view *ui.Context, props map[string]json.RawMessage) (ui.Element, error) {
	runs := nativeProp(props, "runs", []map[string]json.RawMessage{})
	lineHeight := nativeProp(props, "line_height", float32(1.2))
	if !finiteNumber(float64(lineHeight)) || lineHeight <= 0 {
		return ui.Element{}, hostInvalid("invalid text line height")
	}
	size := nativeProp(props, "reference_size", float32(0))
	total := 0
	for _, run := range runs {
		text := nativeProp(run, "text", "")
		font := nativeProp(run, "size", float32(14))
		weight := nativeProp(run, "weight", float32(400))
		gap := nativeProp(run, "gap", float32(0))
		total += len(text)
		if !finiteNumber(float64(font)) || font <= 0 || !finiteNumber(float64(weight)) || weight < 100 || weight > 900 || !finiteNumber(float64(gap)) || gap < 0 || total > 32768 {
			return ui.Element{}, hostInvalid("invalid text line run")
		}
		size = max(size, font)
	}
	return ui.Row().Style(sty.Align(sty.End), sty.Height(size*lineHeight)).Children(func() {
		for _, run := range runs {
			font := nativeProp(run, "size", float32(14))
			text := nativeText(view, nativeProp(run, "text", "")).Style(sty.FontSize(font), sty.FontWeight(int(nativeProp(run, "weight", float32(400)))), sty.MarginStart(nativeProp(run, "gap", float32(0))))
			if color, err := nativeColor(nativeProp(run, "color", "")); err == nil {
				text.Style(sty.TextColor(color))
			}
		}
	}), nil
}

func (binding *NativeBinding) renderModal(view *ui.Context, element NativeElement, identity string, props map[string]json.RawMessage) (ui.Element, error) {
	source := nativeProp(props, "open", false)
	binding.state.mu.Lock()
	state := binding.state.modals[identity]
	if state == nil {
		state = &modalDraft{}
		binding.state.modals[identity] = state
	}
	if state.source != source {
		state.open, state.source = source, source
	}
	binding.state.mu.Unlock()
	if !state.open {
		return ui.Box().Style(sty.Size(0)), nil
	}
	shown := ui.NewSignal(true)
	dismissable := nativeProp(props, "dismissable", true)
	form := nativeProp(props, "form", false)
	close := func() {
		if state.open && dismissable {
			state.open = false
			shown.Set(false)
			binding.emit("modal", identity)
		}
	}
	width := nativeProp(props, "width", float32(560))
	if !finiteNumber(float64(width)) || width <= 0 {
		width = 560
	}
	size := view.Size().Peek()
	windowWidth, windowHeight := size.Width, size.Height
	width = min(width, max(0, windowWidth-48))
	var dialog ui.Element
	var renderErr error
	// The window holds its native menu's commands behind a modal dialog.
	ui.Show(shown, func() {
		kit.NoteModal(view)
		ui.Overlay(func() {
			// The overlay owns its branch independently of the plugin's page.
			ui.Dynamic(func() {
				backdrop := ui.Box().Style(sty.Position(sty.Absolute), sty.Left(0), sty.Top(0), sty.Right(0), sty.Bottom(0), sty.Background(theme.Of(view).Backdrop())).Modal().Style(sty.Align(sty.Center))
				if form {
					backdrop.Style(sty.Justify(sty.Start), sty.Padding(windowHeight/10, 0, 0, 0))
				} else {
					backdrop.Style(sty.Justify(sty.Center))
				}
				backdrop.OnClick(func() {
					if !form {
						close()
					}
				})
				backdrop.OverlayShortcut(0, ui.KeyEscape, close)
				backdrop.Children(func() {
					panel := ui.Column().Style(sty.MinWidth(0), sty.MinHeight(0))
					if form {
						panel.Style(sty.Width(width), sty.MinHeight(96), sty.MaxHeight(windowHeight*0.8), sty.Gap(12), sty.Padding(20))
					} else {
						panel.Style(sty.Padding(40, 20, 20, 20))
					}
					dialog = kit.FloatingWithTint(view, panel, kit.DialogTint).OnClick(func() {})
					dialog.Children(func() {
						// An overlay is outside the Dynamic's tree and does not inherit its focus path.
						previous := binding.state.drawingModal
						binding.state.drawingModal = true
						defer func() { binding.state.drawingModal = previous }()
						if form {
							kit.DialogHeader(view, nativeProp(props, "title", ""))
							if len(element.Children) > 0 {
								ui.ScrollView().Style(sty.Grow(1), sty.Shrink(1), sty.MinHeight(0), sty.Width(sty.Fill), sty.Gap(16)).Children(func() {
									renderErr = renderNativeChildren(view, element, element.Children[:1])
								})
							}
							if len(element.Children) > 1 {
								// Kit's dialog footer ends its actions at the right.
								kit.DialogFooter(view, func() {
									if renderErr == nil {
										renderErr = renderNativeChildren(view, element, element.Children[1:2])
									}
								})
							}
						} else {
							renderErr = renderNativeChildren(view, element, element.Children)
						}
						kit.IconButton(view, icons.Close, i18n.T(view, "close"), 28, false).Style(sty.Position(sty.Absolute), sty.Top(12), sty.Right(12)).Disabled(!dismissable).OnClick(close)
					})
				})
			})
		})
	})
	return dialog, renderErr
}

func (binding *NativeBinding) renderCollapse(view *ui.Context, element NativeElement, identity string, props map[string]json.RawMessage, children func()) (ui.Element, error) {
	if element.Export == "CollapseSlot" {
		slot := ui.Column().Style(sty.MinWidth(0))
		if nativeProp(props, "variant", "") != "actions" {
			slot.Style(sty.Width(sty.Fill))
		}
		return slot.Children(children), nil
	}
	binding.state.mu.Lock()
	open := binding.state.collapses[identity]
	if open == nil {
		value := nativeProp(props, "default_open", false)
		open = &value
		binding.state.collapses[identity] = open
	}
	binding.state.mu.Unlock()
	expanded := ui.NewSignal(*open)
	headerCount, contentCount, actionsCount := 0, 0, 0
	slots := map[string]*NativeElement{}
	for _, child := range element.Children {
		if child.Module != "sailry/ui" || child.Export != "CollapseSlot" {
			return ui.Element{}, hostInvalid("collapse requires named slots")
		}
		_, slotProps, err := nativeElementProps(child)
		if err != nil {
			return ui.Element{}, err
		}
		variant := nativeProp(slotProps, "variant", "")
		slots[variant] = child
		switch variant {
		case "header":
			headerCount++
		case "content":
			contentCount++
		case "actions":
			actionsCount++
		default:
			return ui.Element{}, hostInvalid("invalid collapse slot")
		}
	}
	if headerCount != 1 || contentCount != 1 || actionsCount > 1 {
		return ui.Element{}, hostInvalid("collapse requires one header and content slot")
	}
	var renderErr error
	draw := func(slot string) {
		if child := slots[slot]; child != nil && renderErr == nil {
			renderErr = renderNativeChildren(view, element, []*NativeElement{child})
		}
	}
	plain := nativeProp(props, "variant", "") == "plain"
	result := ui.Column().Style(sty.Width(sty.Fill), sty.MinWidth(0)).Children(func() {
		heading := ui.Row().Group().Style(sty.Width(sty.Fill), sty.MinWidth(0))
		heading.Children(func() {
			button := kit.Ghost(view, nativeProp(props, "label", ""), false).Style(sty.Grow(1), sty.MinWidth(0), sty.Justify(sty.Start), sty.Height(36), sty.Gap(6))
			if plain {
				button.Style(sty.Height(32), sty.PaddingX(4))
			}
			button.Children(func() {
				ui.Icon(func() *ui.SVG {
					if expanded.Get() {
						return icons.ChevronDown
					}
					return icons.ChevronRight
				}).Style(sty.Size(14))
				draw("header")
			}).OnClick(func() {
				*open = !*open
				expanded.Set(*open)
				if binding.Invalidate != nil {
					binding.Invalidate()
				}
			})
			if slots["actions"] != nil {
				actions := ui.Row().Style(sty.Shrink(0), sty.Gap(8))
				actions.Children(func() { draw("actions") })
				actions.Style(sty.Opacity(0), sty.GroupHover(sty.Opacity(1)), sty.FocusWithin(sty.Opacity(1)))
			}
		})
		// The slot builds native children that read their own theme and
		// control signals, independently of the collapse header.
		ui.Dynamic(func() {
			if expanded.Get() {
				draw("content")
			}
		})
	})
	if !plain {
		result.Style(sty.Background(theme.Of(view).Muted), sty.BorderWidth(1), sty.BorderColor(theme.Of(view).Border), sty.Radius(theme.Of(view).Radius), sty.Overflow(sty.Clip))
	}
	return result, renderErr
}

func (binding *NativeBinding) renderHoverSwap(view *ui.Context, element NativeElement, children func()) (ui.Element, error) {
	_, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	region := ui.Box().Style(sty.Width(112), sty.Height(16), sty.Shrink(0))
	if len(element.Children) == 0 {
		return region, nil
	}
	active := binding.state.hoverGroups[nativeProp(props, "group", "")]
	var renderErr error
	region.Children(func() {
		show := func(index int) { renderErr = renderNativeChildren(view, element, element.Children[index:index+1]) }
		if active != nil && len(element.Children) > 1 {
			ui.Dynamic(func() {
				if active() {
					show(1)
				} else {
					show(0)
				}
			})
		} else {
			show(0)
		}
	})
	return region, renderErr
}
