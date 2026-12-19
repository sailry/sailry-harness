//go:build mygo1

package plugins

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// elementLook is the edges a host look gave an element before its package's
// styles: a style naming one edge keeps the others.
// A resizable group's axis, set on its panels before they draw.
const (
	panelHorizontal = iota + 1
	panelVertical
)

type elementLook struct {
	padding, border, radius [4]float32
}

func (mounted *Mounted) applyStyles(context *ui.Context, target ui.Element, element *NativeElement) error {
	return mounted.applyStateStyles(context, target, element, nil)
}
func (mounted *Mounted) applyStateStyles(context *ui.Context, target ui.Element, element *NativeElement, state func(...sty.Attr) sty.Attr) error {
	apply := func(attrs ...sty.Attr) {
		if state != nil {
			target.Style(state(attrs...))
		} else {
			target.Style(attrs...)
		}
	}
	var padding, margin, border, radius [4]float32
	if element.look != nil {
		padding, border, radius = element.look.padding, element.look.border, element.look.radius
	}
	fontSize := float32(14)
	// MyGo's Grow, also of no share, turns an unset basis into 0%, which
	// nothing sets back: a package's plain container that asks for no share
	// is left as it is built, without one, so that its basis stays its own
	// size. One that holds a scrolling list and names no minimum would
	// otherwise be laid out with no size in a parent of a known one.
	grown := element.Module != "gpui-kit" || element.Export != "Div"
	for _, style := range element.Styles {
		name := style.Name
		var argument any
		if len(style.Arguments) > 0 {
			if err := json.Unmarshal(style.Arguments[0], &argument); err != nil {
				return err
			}
		}
		if tail, exists := runtimeScaleStyle(name); exists {
			name, argument = tail.name, tail.value
		}
		if name == "size" && element.Export == "ResizablePanel" && element.panelAxis != 0 {
			// A panel's size is its extent along its group's axis.
			if extent, ok := argument.(float64); ok {
				if element.panelAxis == panelVertical {
					apply(sty.Height(float32(extent)), sty.Shrink(0))
				} else {
					apply(sty.Width(float32(extent)), sty.Shrink(0))
				}
				continue
			}
		}
		if name == "size" && element.Module == "gpui-component" {
			if label, ok := argument.(string); ok {
				sizes := map[string]float32{"xsmall": 12, "small": 16, "medium": 20, "large": 24}
				if size, exists := sizes[label]; exists {
					switch element.Export {
					case "Icon":
						apply(sty.Size(size))
					case "Button":
						// Kit's button heights: 20, 24, 32 and 36.
						apply(sty.Height(map[string]float32{"xsmall": 20, "small": 24, "medium": 32, "large": 36}[label]))
						if size < 20 {
							padding[1], padding[3] = 8, 8
							apply(sty.Padding(padding[0], padding[1], padding[2], padding[3]))
						}
					case "Tag", "Badge":
						// A tag is as high as its text: gpui-component's
						// sizes change its padding, not a control height,
						// so it centers in a row lower than a control.
					default:
						apply(sty.MinHeight(size + 12))
					}
					continue
				}
			}
		}
		value, percentage, automatic, err := runtimeLength(argument)
		if err != nil {
			value = 0
		}
		if automatic {
			value = sty.AutoMargin
		}
		switch name {
		case "track_focus":
			if !mounted.suspended {
				id := uint64(runtimeFloat(argument))
				target.TabStop(false).FocusBind(mounted.focus, id)
				mounted.focusTargets[id] = target
				ui.OnCleanup(func() {
					if mounted.focusTargets[id] == target {
						delete(mounted.focusTargets, id)
					}
				})
			}
		case "w", "h", "size", "min_w", "min_h", "min_size", "max_w", "max_h", "max_size":
			if err != nil {
				return err
			}
			if automatic {
				// An automatic size is the element's own, as it is unset:
				// MyGo's Auto on a size stretches it to its limit instead.
				continue
			}
			if viewport, x, y := mounted.scrollViewport(); percentage && (x || y) {
				// A percentage of a scrolling axis, which MyGo leaves
				// unresolved, is that share of the scroll viewport.
				horizontal := name == "w" || name == "min_w" || name == "max_w"
				if name == "size" {
					if x {
						apply(sty.Width(viewport.W * value / 100))
					} else {
						apply(sty.Width(sty.Percent(value)))
					}
					if y {
						apply(sty.Height(viewport.H * value / 100))
					} else {
						apply(sty.Height(sty.Percent(value)))
					}
					continue
				}
				if horizontal && x || !horizontal && y {
					percentage = false
					if horizontal {
						value = viewport.W * value / 100
					} else {
						value = viewport.H * value / 100
					}
				}
			}
			if percentage {
				switch name {
				case "w":
					apply(sty.Width(sty.Percent(value)))
				case "h":
					apply(sty.Height(sty.Percent(value)))
				case "size":
					apply(sty.Width(sty.Percent(value)), sty.Height(sty.Percent(value)))
				case "min_w":
					apply(sty.MinWidth(sty.Percent(value)))
				case "min_h":
					apply(sty.MinHeight(sty.Percent(value)))
				case "max_w":
					apply(sty.MaxWidth(sty.Percent(value)))
				case "max_h":
					apply(sty.MaxHeight(sty.Percent(value)))
				}
			} else {
				switch name {
				case "w":
					apply(sty.Width(value))
				case "h":
					apply(sty.Height(value))
				case "size":
					apply(sty.Size(value))
				case "min_w":
					apply(sty.MinWidth(value))
				case "min_h":
					apply(sty.MinHeight(value))
				case "min_size":
					apply(sty.MinWidth(value), sty.MinHeight(value))
				case "max_w":
					apply(sty.MaxWidth(value))
				case "max_h":
					apply(sty.MaxHeight(value))
				case "max_size":
					apply(sty.MaxWidth(value), sty.MaxHeight(value))
				}
			}
		case "p", "px", "py", "pt", "pr", "pb", "pl":
			runtimeEdges(&padding, name, value)
			apply(sty.Padding(padding[0], padding[1], padding[2], padding[3]))
		case "m", "mx", "my", "mt", "mr", "mb", "ml":
			runtimeEdges(&margin, name, value)
			apply(sty.Margin(margin[0], margin[1], margin[2], margin[3]))
		case "gap":
			apply(sty.Gap(value))
		case "gap_x":
			apply(sty.GapX(value))
		case "gap_y":
			apply(sty.GapY(value))
		case "inset", "top", "right", "bottom", "left":
			if percentage {
				switch name {
				case "inset":
					apply(sty.Top(sty.Percent(value)), sty.Right(sty.Percent(value)), sty.Bottom(sty.Percent(value)), sty.Left(sty.Percent(value)))
				case "top":
					apply(sty.Top(sty.Percent(value)))
				case "right":
					apply(sty.Right(sty.Percent(value)))
				case "bottom":
					apply(sty.Bottom(sty.Percent(value)))
				case "left":
					apply(sty.Left(sty.Percent(value)))
				}
			} else {
				switch name {
				case "inset":
					apply(sty.Top(value), sty.Right(value), sty.Bottom(value), sty.Left(value))
				case "top":
					apply(sty.Top(value))
				case "right":
					apply(sty.Right(value))
				case "bottom":
					apply(sty.Bottom(value))
				case "left":
					apply(sty.Left(value))
				}
			}
		case "flex", "flex_row", "h_flex":
			apply(sty.Direction(sty.Horizontal))
		case "flex_col", "v_flex":
			apply(sty.Direction(sty.Vertical))
		case "flex_row_reverse":
			apply(sty.Direction(sty.Horizontal), sty.Reverse(true))
		case "flex_col_reverse":
			apply(sty.Direction(sty.Vertical), sty.Reverse(true))
		case "flex_wrap":
			apply(sty.Wrap(true))
		case "flex_1", "flex_auto":
			// The reference's basis is 0%, not 0: nothing in a parent of a
			// known size, the content in one as high or wide as what it
			// holds. A basis of 0 there collapses a scrolling list to
			// nothing, as it has no minimum of its own.
			apply(sty.Grow(1), sty.Shrink(1), sty.Basis(sty.Percent(0)))
			grown = true
		case "flex_none", "flex_initial":
			if grown {
				apply(sty.Grow(0))
			}
			if name == "flex_none" {
				apply(sty.Shrink(0))
			} else {
				apply(sty.Shrink(1))
			}
		case "flex_grow":
			if argument == nil {
				value = 1
			}
			apply(sty.Grow(value))
			grown = true
		case "flex_shrink", "flex_shrink_0":
			if argument == nil && name == "flex_shrink" {
				value = 1
			}
			apply(sty.Shrink(value))
		case "flex_basis":
			if automatic {
				continue
			}
			if percentage {
				apply(sty.Basis(sty.Percent(value)))
			} else {
				apply(sty.Basis(value))
			}
		case "items_start", "items_center", "items_end", "items_stretch", "items_baseline":
			apply(sty.Align(runtimeAlignment(strings.TrimPrefix(name, "items_"))))
		case "justify_start", "justify_center", "justify_end", "justify_between", "justify_around", "justify_evenly":
			apply(sty.Justify(runtimeAlignment(strings.TrimPrefix(name, "justify_"))))
		case "self_start", "self_center", "self_end", "self_stretch":
			apply(sty.AlignSelf(runtimeAlignment(strings.TrimPrefix(name, "self_"))))
		case "absolute":
			apply(sty.Position(sty.Absolute))
		case "hidden":
			target.Hidden(true)
		case "invisible":
			apply(sty.Invisible(true))
		case "overflow_hidden":
			apply(sty.Overflow(sty.Clip))
		case "overflow_x_hidden":
			apply(sty.Overflow(sty.ClipX))
		case "overflow_y_hidden":
			apply(sty.Overflow(sty.ClipY))
		case "rounded", "rounded_t", "rounded_b", "rounded_l", "rounded_r", "rounded_tl", "rounded_tr", "rounded_bl", "rounded_br":
			runtimeCorners(&radius, name, value)
			apply(sty.Radius(radius[0], radius[1], radius[2], radius[3]))
		case "rounded_none":
			radius = [4]float32{}
			apply(sty.Radius(0))
		case "rounded_sm":
			radius = [4]float32{4, 4, 4, 4}
			apply(sty.Radius(4))
		case "rounded_md":
			runtimeCorners(&radius, "rounded", theme.Of(context).Radius)
			apply(sty.Radius(theme.Of(context).Radius))
		case "rounded_lg":
			runtimeCorners(&radius, "rounded", theme.Of(context).RadiusLg)
			apply(sty.Radius(theme.Of(context).RadiusLg))
		case "rounded_xl", "rounded_2xl":
			runtimeCorners(&radius, "rounded", 12)
			apply(sty.Radius(12))
		case "rounded_full":
			runtimeCorners(&radius, "rounded", 9999)
			apply(sty.Radius(9999))
		case "bg":
			if background, ok := argument.(map[string]any); ok && runtimeBool(background["__background"]) {
				values, _ := background["values"].([]any)
				if len(values) != 0 {
					if runtimeString(background["kind"]) == "linear-gradient" && len(values) >= 5 {
						angle, _ := strconv.ParseFloat(runtimeString(values[0]), 32)
						first, firstErr := runtimeColor(context, runtimeString(values[1]))
						second, secondErr := runtimeColor(context, runtimeString(values[3]))
						if firstErr != nil || secondErr != nil {
							return fmt.Errorf("invalid plugin gradient colors")
						}
						apply(ui.GradientFill(ui.LinearGradient{From: first, To: second, Angle: float32(angle)}))
					} else {
						color, colorErr := runtimeColor(context, runtimeString(values[0]))
						if colorErr != nil {
							return colorErr
						}
						apply(sty.Background(color))
					}
				}
			} else {
				color, colorErr := runtimeColor(context, runtimeString(argument))
				if colorErr != nil {
					return colorErr
				}
				apply(sty.Background(color))
			}
		case "text_color", "border_color", "color":
			color, colorErr := runtimeColor(context, runtimeString(argument))
			if colorErr != nil {
				return colorErr
			}
			if name == "text_color" || name == "color" {
				apply(sty.TextColor(color))
			} else {
				apply(sty.BorderColor(color))
			}
		case "border":
			border = [4]float32{value, value, value, value}
			apply(sty.BorderWidth(border[0], border[1], border[2], border[3]))
		case "border_t":
			border[0] = value
			apply(sty.BorderWidth(border[0], border[1], border[2], border[3]))
		case "border_r":
			border[1] = value
			apply(sty.BorderWidth(border[0], border[1], border[2], border[3]))
		case "border_b":
			border[2] = value
			apply(sty.BorderWidth(border[0], border[1], border[2], border[3]))
		case "border_l":
			border[3] = value
			apply(sty.BorderWidth(border[0], border[1], border[2], border[3]))
		case "border_x":
			border[1], border[3] = value, value
			apply(sty.BorderWidth(border[0], border[1], border[2], border[3]))
		case "border_y":
			border[0], border[2] = value, value
			apply(sty.BorderWidth(border[0], border[1], border[2], border[3]))
		case "opacity":
			apply(sty.Opacity(value))
		case "text_size":
			fontSize = value
			apply(sty.FontSize(value))
		case "font_family":
			apply(sty.Font(runtimeString(argument)))
		case "font_weight":
			apply(sty.FontWeight(int(value)))
		case "font_thin", "font_extralight", "font_light", "font_normal", "font_medium", "font_semibold", "font_bold", "font_extrabold", "font_black":
			weights := map[string]int{"font_thin": 100, "font_extralight": 200, "font_light": 300, "font_normal": 400, "font_medium": 500, "font_semibold": 600, "font_bold": 700, "font_extrabold": 800, "font_black": 900}
			apply(sty.FontWeight(weights[name]))
		case "text_xs", "text_sm", "text_base", "text_lg", "text_xl", "text_2xl", "text_3xl":
			sizes := map[string]float32{"text_xs": 12, "text_sm": 14, "text_base": 16, "text_lg": 18, "text_xl": 20, "text_2xl": 24, "text_3xl": 30}
			fontSize = sizes[name]
			apply(sty.FontSize(sizes[name]))
		case "text_left", "text_center", "text_right":
			apply(sty.TextAlign(runtimeAlignment(strings.TrimPrefix(name, "text_"))))
		case "whitespace_nowrap", "truncate", "text_ellipsis":
			apply(sty.SingleLine(true))
		case "selectable":
			if runtimeBool(argument) || argument == nil {
				target.Selectable()
			}
		case "disabled":
			target.Disabled(runtimeBool(argument))
		case "accessibility_label", "label":
			target.Label(runtimeString(argument))
		case "tooltip":
			kit.Tooltip(context, target, runtimeString(argument))
		case "id":
		case "motion_id", "required", "selected_index", "menu", "current_page", "total_pages", "visible_pages", "header_visible", "secondary", "success", "warning", "link":
		case "cursor_pointer":
			apply(sty.Cursor(sty.CursorPointer))
		case "cursor_text":
			apply(sty.Cursor(sty.CursorText))
		case "cursor_default":
			apply(sty.Cursor(sty.CursorDefault))
		case "line_height":
			if _, absolute := argument.(string); absolute && fontSize > 0 {
				value /= fontSize
			}
			apply(sty.LineHeight(value))
		case "italic":
			apply(sty.Italic(true))
		case "underline":
			apply(sty.Underline(true))
		case "line_through":
			apply(sty.Strikethrough(true))
		case "shadow_none":
			apply(sty.Shadow(sty.BoxShadow{Y: 0, Blur: 0, Color: theme.Of(context).Foreground.Alpha(0)}))
		case "shadow_sm", "shadow_md", "shadow_lg", "shadow_xl":
			blur := map[string]float32{"shadow_sm": 3, "shadow_md": 8, "shadow_lg": 16, "shadow_xl": 24}[name]
			apply(sty.Shadow(sty.BoxShadow{Y: blur / 3, Blur: blur, Color: theme.Of(context).Foreground.Alpha(0.12)}))
		case "transition":
			if len(style.Arguments) < 2 {
				return fmt.Errorf("invalid plugin transition")
			}
			var property string
			var milliseconds, delay float64
			easing := "ease-out"
			if json.Unmarshal(style.Arguments[0], &property) != nil || json.Unmarshal(style.Arguments[1], &milliseconds) != nil {
				return fmt.Errorf("invalid plugin transition")
			}
			if len(style.Arguments) > 2 && json.Unmarshal(style.Arguments[2], &delay) != nil || len(style.Arguments) > 3 && json.Unmarshal(style.Arguments[3], &easing) != nil {
				return fmt.Errorf("invalid plugin transition")
			}
			ease := ui.EaseOut
			switch easing {
			case "linear":
				ease = ui.Linear
			case "ease-in":
				ease = ui.EaseIn
			case "ease-in-out":
				ease = ui.EaseInOut
			}
			properties := runtimeProperties(element)
			styleName := map[string]string{"width": "w", "height": "h"}[property]
			if styleName == "" {
				styleName = property
			}
			current, _, _, lengthErr := runtimeLength(properties[styleName])
			if lengthErr != nil {
				return lengthErr
			}
			animated := mounted.animate(element, property, current, ui.Animation{
				Duration: max(time.Duration(milliseconds*float64(time.Millisecond)), time.Millisecond),
				Delay:    time.Duration(delay * float64(time.Millisecond)), Ease: ease,
			})
			switch property {
			case "opacity":
				apply(sty.Opacity(animated.Get))
			case "width":
				apply(sty.Width(animated.Get))
			case "height":
				apply(sty.Height(animated.Get))
			case "left":
				apply(sty.Left(animated.Get))
			case "top":
				apply(sty.Top(animated.Get))
			}
		case "hover", "active", "focus":
			condition := map[string]func(...sty.Attr) sty.Attr{"hover": sty.Hover, "active": sty.Pressed, "focus": sty.Focused}[name]
			for _, child := range element.Slots[name] {
				if err := mounted.applyStateStyles(context, target, child, condition); err != nil {
					return err
				}
			}
		case "relative", "block", "inline_block", "visible", "flex_nowrap", "whitespace_normal", "not_italic", "no_underline",
			"key_context", "aria_level", "keep_mounted", "selected", "checked", "role", "aria_selected", "aria_active_descendant",
			"window_control_area", "tab_index", "tab_stop", "href", "value", "start", "open", "default_open", "pressed", "indeterminate",
			"controls_right", "row_count", "column_count", "title", "description", "icon", "variant", "small", "xsmall", "large",
			"primary", "ghost", "outline", "danger", "loading", "compact", "text", "bordered", "closable", "appearance",
			"multiple", "collapsible", "resizable", "default_size", "axis", "position", "closeable",
			"line_numbers", "language", "placeholder", "show_whitespaces", "read_only", "soft_wrap", "auto_grow",
			"move_to", "line_to", "curve_to", "cubic_bezier_to", "close", "dash_array", "track_scroll",
			"content_focus_handle", "range_style", "cell_style", "spring", "frame_budget", "size_range", "panel_size", "panel_visible",
			"overflow_scroll", "overflow_x_scroll", "overflow_y_scroll", "overflow_scrollbar", "overflow_x_scrollbar", "overflow_y_scrollbar":
		default:
			return fmt.Errorf("plugin style %q has no native mapping", name)
		}
	}
	return nil
}

type runtimeScaledStyle struct {
	name  string
	value any
}

func runtimeScaleStyle(name string) (runtimeScaledStyle, bool) {
	for _, prefix := range []string{"border_t", "border_r", "border_b", "border_l", "border_x", "border_y", "border"} {
		if tail, exists := strings.CutPrefix(name, prefix+"_"); exists {
			if width, err := strconv.ParseFloat(tail, 32); err == nil {
				return runtimeScaledStyle{prefix, width}, true
			}
		}
	}
	for _, prefix := range []string{"min_w", "min_h", "max_w", "max_h", "gap_x", "gap_y", "w", "h", "p", "px", "py", "pt", "pb", "pl", "pr", "m", "mx", "my", "mt", "mb", "ml", "mr", "gap", "top", "bottom", "left", "right", "inset", "size"} {
		tail, exists := strings.CutPrefix(name, prefix+"_")
		if !exists {
			continue
		}
		if tail == "full" {
			return runtimeScaledStyle{prefix, "100%"}, true
		}
		if tail == "auto" {
			return runtimeScaledStyle{prefix, "auto"}, true
		}
		if tail == "px" {
			return runtimeScaledStyle{prefix, float64(1)}, true
		}
		value, err := strconv.ParseFloat(strings.ReplaceAll(tail, "p", "."), 32)
		if err == nil {
			return runtimeScaledStyle{prefix, float64(value * 4)}, true
		}
	}
	return runtimeScaledStyle{}, false
}

func runtimeLength(argument any) (float32, bool, bool, error) {
	if argument == nil {
		return 0, false, false, nil
	}
	switch value := argument.(type) {
	case float64:
		return float32(value), false, false, nil
	case string:
		if value == "auto" {
			return 0, false, true, nil
		}
		percentage := strings.HasSuffix(value, "%")
		scale := float64(1)
		if strings.HasSuffix(value, "rem") {
			scale = 16
			value = strings.TrimSuffix(value, "rem")
		}
		value = strings.TrimSuffix(strings.TrimSuffix(value, "px"), "%")
		number, err := strconv.ParseFloat(value, 32)
		if err != nil {
			return 0, false, false, fmt.Errorf("invalid plugin length %q", value)
		}
		return float32(number * scale), percentage, false, nil
	}
	return 0, false, false, fmt.Errorf("invalid plugin length")
}

func runtimeEdges(edges *[4]float32, name string, value float32) {
	switch name[1:] {
	case "":
		*edges = [4]float32{value, value, value, value}
	case "x":
		edges[1], edges[3] = value, value
	case "y":
		edges[0], edges[2] = value, value
	case "t":
		edges[0] = value
	case "r":
		edges[1] = value
	case "b":
		edges[2] = value
	case "l":
		edges[3] = value
	}
}

func runtimeCorners(corners *[4]float32, name string, value float32) {
	switch name {
	case "rounded":
		*corners = [4]float32{value, value, value, value}
	case "rounded_t":
		corners[0], corners[1] = value, value
	case "rounded_r":
		corners[1], corners[2] = value, value
	case "rounded_b":
		corners[2], corners[3] = value, value
	case "rounded_l":
		corners[0], corners[3] = value, value
	case "rounded_tl":
		corners[0] = value
	case "rounded_tr":
		corners[1] = value
	case "rounded_br":
		corners[2] = value
	case "rounded_bl":
		corners[3] = value
	}
}

func runtimeAlignment(name string) sty.Alignment {
	switch name {
	case "center":
		return sty.Center
	case "end", "right":
		return sty.End
	case "stretch":
		return sty.Stretch
	case "between":
		return sty.SpaceBetween
	case "around":
		return sty.SpaceAround
	case "evenly":
		return sty.SpaceEvenly
	case "baseline":
		return sty.Baseline
	}
	return sty.Start
}

func runtimeColor(context *ui.Context, name string) (sty.Color, error) {
	if strings.HasPrefix(name, "#") {
		value := strings.TrimPrefix(name, "#")
		if len(value) != 3 && len(value) != 4 && len(value) != 6 && len(value) != 8 {
			return sty.Color{}, fmt.Errorf("invalid plugin color %q", name)
		}
		if _, err := strconv.ParseUint(value, 16, 32); err != nil {
			return sty.Color{}, err
		}
		return sty.Hex(name), nil
	}
	palette := theme.Of(context)
	colors := map[string]sty.Color{
		"background": palette.Background, "foreground": palette.Foreground, "surface": palette.Surface,
		"group_box": palette.Surface, "border": palette.Border, "muted": palette.Muted, "muted_foreground": palette.MutedForeground,
		"primary": palette.Primary, "primary_foreground": palette.PrimaryForeground, "secondary": palette.Secondary,
		"destructive": palette.Danger, "destructive_foreground": palette.DangerForeground, "warning": palette.Warning,
		"success": palette.Success, "info": palette.Info, "popover": palette.Popover, "popover_foreground": palette.PopoverForeground,
		"surface_foreground": palette.SurfaceForeground, "group_box_foreground": palette.SurfaceForeground,
		"secondary_foreground": palette.SecondaryForeground, "accent": palette.Hover, "accent_foreground": palette.HoverForeground,
		"input": palette.Input, "ring": palette.Ring, "selection": palette.Selection,
		"transparent": palette.Background.Alpha(0),
	}
	if color, exists := colors[name]; exists {
		return color, nil
	}
	return sty.Color{}, fmt.Errorf("plugin semantic color %q is unavailable", name)
}
