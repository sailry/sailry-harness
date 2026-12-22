package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"math"
	"slices"
	"strings"

	"github.com/MoeForge/moego/base64"
	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type mountedControls struct {
	inputs       map[uint64]*ui.Signal[string]
	toggles      map[uint64]*ui.Signal[bool]
	popovers     map[uint64]*ui.Signal[bool]
	selectors    map[uint64]*ui.Signal[int]
	focus        *ui.Signal[uint64]
	focusTargets map[uint64]ui.Element
	revision     *ui.Signal[uint64]
	workspace    *NativeBinding
	animations   map[uint64]map[string]*ui.Animated
}

func newMountedControls() mountedControls {
	return mountedControls{
		inputs: map[uint64]*ui.Signal[string]{}, toggles: map[uint64]*ui.Signal[bool]{},
		popovers: map[uint64]*ui.Signal[bool]{}, selectors: map[uint64]*ui.Signal[int]{},
		focus: ui.NewSignal(uint64(0)), focusTargets: map[uint64]ui.Element{},
		revision: ui.NewSignal(uint64(0)), animations: map[uint64]map[string]*ui.Animated{},
	}
}

// The script owns each snapshot's initial values. Keep the signal on an
// edit echo, but never write into a control that is about to be replaced.
func snapshotSignal[T comparable](values map[uint64]*ui.Signal[T], id uint64, initial T) *ui.Signal[T] {
	if current := values[id]; current != nil && current.Peek() == initial {
		return current
	}
	values[id] = ui.NewSignal(initial)
	return values[id]
}

func (mounted *Mounted) refreshView() {
	if mounted.revision != nil {
		mounted.revision.Update(func(v uint64) uint64 { return v + 1 })
	}
}

func (mounted *Mounted) suspendView() {
	if mounted.focus != nil {
		mounted.focus.Set(0)
	}
	mounted.refreshView()
}

// A package owns its own reactive branch. Script notifications, viewport
// changes and theme switches leave the shell and sibling mounts intact.
func (mounted *Mounted) Render(context *ui.Context) (ui.Element, error) {
	if mounted.closed {
		return ui.Element{}, errors.New("plugin view is closed")
	}
	size := context.Size()
	revision := mounted.revision
	var result ui.Element
	var err error
	// Script work can change callback generations without changing the UI.
	// Keep the native branch subscribed only to the published presentation.
	type inputs struct {
		revision uint64
		size     ui.Size
		palette  *theme.Palette
	}
	frame := ui.NewSignal[*NativeElement](nil)
	ui.Watch(func() inputs {
		return inputs{revision.Get(), size.Get(), theme.Of(context)}
	}, func(in, prev inputs) {
		var next *NativeElement
		if !mounted.closed {
			next, err = mounted.prepareSnapshot(context, in.size, in.palette)
			if err != nil {
				mounted.failure = err
			}
		}
		current := frame.Peek()
		if current == next {
			// The same snapshot may need a fresh layout after measuring
			// a scroll region, or a disabled presentation on suspend.
			frame.Notify()
		} else if in.palette != prev.palette || !mounted.retainPresentation(current, next) {
			// setViewport already reran the script. A passive layout can
			// reflow in place unless the script changed its structure.
			frame.Set(next)
		}
	})
	ui.Dynamic(func() {
		root := frame.Get()
		if root == nil || mounted.closed {
			if mounted.suspended && !mounted.closed {
				result = ui.Box()
			}
			return
		}
		result, err = mounted.renderFrame(context, root)
		if err != nil {
			mounted.failure = err
		} else if mounted.suspended && result != (ui.Element{}) {
			result.Disabled(true).DimDisabled(false)
		}
	})
	return result, err
}

// An animation belongs to the current branch. On a new script snapshot it
// starts from the last displayed value of that widget, never a stale target.
func (mounted *Mounted) animate(element *NativeElement, property string, target float32, a ui.Animation) *ui.Animated {
	id := mounted.widgetID(element)
	tracks := mounted.animations[id]
	if tracks == nil {
		tracks = map[string]*ui.Animated{}
		mounted.animations[id] = tracks
	}
	start := target
	if prev := tracks[property]; prev != nil {
		start = prev.Peek()
	}
	track := ui.NewAnimated(start, a)
	tracks[property] = track
	if start != target {
		track.Set(target)
	}
	return track
}

func (mounted *Mounted) prepareSnapshot(context *ui.Context, bounds ui.Size, palette *theme.Palette) (*NativeElement, error) {
	if mounted.suspended {
		return mounted.last, nil
	}
	mounted.focusContext = context
	// Completions drained here already contribute to the snapshot below.
	// They need no second revision while this view is being constructed.
	mounted.preparing = true
	defer func() { mounted.preparing = false }()
	if err := mounted.pump(false); err != nil {
		return nil, err
	}
	size := [2]float32{bounds.Width, bounds.Height}
	if bounds.Width > 0 && bounds.Height > 0 && size != mounted.viewport {
		if _, err := mounted.call("setViewport", map[string]float32{"width": bounds.Width, "height": bounds.Height}); err != nil {
			return nil, err
		}
		mounted.viewport = size
	}
	if palette != mounted.palette {
		if _, err := mounted.call("setTheme", runtimeTheme(palette)); err != nil {
			return nil, err
		}
		mounted.palette = palette
	}
	mounted.preparing = false
	return mounted.snapshot()
}

func (mounted *Mounted) renderFrame(context *ui.Context, root *NativeElement) (ui.Element, error) {
	clear(mounted.seenKeys)
	clear(mounted.seenWidgets)
	clear(mounted.seenImages)
	// A Workspace publishes slots outside the page tree. Retire them only
	// after a successful frame that no longer renders the component.
	previous := mounted.workspace
	mounted.workspace = nil
	result, err := mounted.renderElement(context, root)
	if mounted.closed {
		return result, err
	}
	if err != nil {
		mounted.workspace = previous
		return result, err
	}
	if previous != nil && mounted.workspace == nil {
		previous.clearWorkspace()
	}
	for key, id := range mounted.widgetIDs {
		if _, ok := mounted.seenKeys[key]; !ok {
			delete(mounted.widgetIDs, key)
			delete(mounted.inputs, id)
			delete(mounted.toggles, id)
			delete(mounted.popovers, id)
			delete(mounted.selectors, id)
			delete(mounted.scrollBoxes, id)
		}
	}
	for id := range mounted.inputs {
		if _, ok := mounted.seenWidgets[id]; !ok {
			delete(mounted.inputs, id)
		}
	}
	for id := range mounted.toggles {
		if _, ok := mounted.seenWidgets[id]; !ok {
			delete(mounted.toggles, id)
		}
	}
	for id := range mounted.popovers {
		if _, ok := mounted.seenWidgets[id]; !ok {
			delete(mounted.popovers, id)
		}
	}
	for id := range mounted.selectors {
		if _, ok := mounted.seenWidgets[id]; !ok {
			delete(mounted.selectors, id)
		}
	}
	for id := range mounted.scrollBoxes {
		if _, ok := mounted.seenWidgets[id]; !ok {
			delete(mounted.scrollBoxes, id)
		}
	}
	for id := range mounted.animations {
		if _, ok := mounted.seenWidgets[id]; !ok {
			delete(mounted.animations, id)
		}
	}
	for name := range mounted.images {
		if _, ok := mounted.seenImages[name]; !ok {
			delete(mounted.images, name)
		}
	}
	return result, nil
}

// Workspace slots render after the page's cache sweep. Keep existing widget
// identities only while their elements are present in the published slot.
func (mounted *Mounted) retainDeferredWidgets(element *NativeElement) {
	if element == nil {
		return
	}
	key := mounted.widgetKey(element)
	if id, ok := mounted.widgetIDs[key]; ok {
		mounted.seenKeys[key] = struct{}{}
		mounted.seenWidgets[id] = struct{}{}
	}
	for _, child := range element.Children {
		mounted.retainDeferredWidgets(child)
	}
	for _, slot := range element.Slots {
		for _, child := range slot {
			mounted.retainDeferredWidgets(child)
		}
	}
}

func (mounted *Mounted) renderElement(context *ui.Context, element *NativeElement) (ui.Element, error) {
	if mounted.closed {
		return ui.Element{}, nil
	}
	if element == nil {
		return ui.Element{}, errors.New("plugin element is missing")
	}

	// beta.14 bubbles a key to the parent unless this node takes it.
	if down, up := element.Callbacks["on_key_down"], element.Callbacks["on_key_up"]; down.ID != 0 || up.ID != 0 {
		element.keyInput = mounted.keyInput(nativeKeyCallbacks{down: down, up: up})
	}
	element.RenderChild = mounted.renderElement
	var result ui.Element
	var resultErr error
	parent := mounted.scrollAxes(element)
	children := func() {
		if mounted.closed {
			return
		}
		mounted.scrolling = append(mounted.scrolling, parent)
		truncating := mounted.truncating
		mounted.truncating = truncating || slices.ContainsFunc(element.Styles, func(style ElementStyle) bool {
			return style.Name == "truncate" || style.Name == "whitespace_nowrap" || style.Name == "text_ellipsis"
		})
		defer func() {
			mounted.scrolling, mounted.truncating = mounted.scrolling[:len(mounted.scrolling)-1], truncating
		}()
		if box := mounted.scrollBoxes[parent.id]; (parent.x && box.W == 0 || parent.y && box.H == 0) &&
			slices.ContainsFunc(element.Children, func(child *NativeElement) bool { return scrollPercentage(child, parent) }) {
			// The viewport is known a frame after the container first
			// shows: its content waits for it rather than move once laid out.
			return
		}
		for _, child := range element.Children {
			if _, err := mounted.renderElement(context, child); err != nil && resultErr == nil {
				resultErr = err
			}
		}
	}
	emit := func(callback CallbackRef, event json.RawMessage) {
		if mounted.suspended {
			return
		}
		if err := mounted.Dispatch(callback, event); err != nil {
			mounted.failure = err
		}
	}
	if element.Module == "sailry" && element.Export == "Image" {
		var err error
		result, err = mounted.renderCapturedImage(context, element)
		if err != nil {
			return ui.Element{}, err
		}
	} else if component, exists := mounted.runtime.components[element.Module+"/"+element.Export]; exists {
		var err error
		if component.workspace != nil {
			mounted.workspace = component.workspace
			element.retainChild = mounted.retainDeferredWidgets
			element.retainSlot = mounted.retainSlot
		}
		result, err = component.Render(context, *element, children, emit)
		if err != nil {
			return ui.Element{}, err
		}
	} else if element.Module == "gpui-kit" || element.Module == "gpui-base" || element.Module == "gpui-component" {
		var err error
		result, err = mounted.renderCore(context, element, children)
		if err != nil {
			return ui.Element{}, err
		}
	} else {
		return ui.Element{}, fmt.Errorf("plugin native component %s.%s is unavailable", element.Module, element.Export)
	}
	if resultErr != nil {
		return ui.Element{}, resultErr
	}
	result.Key(mounted.widgetKey(element))
	if err := mounted.applyStyles(context, result, element); err != nil {
		return ui.Element{}, err
	}
	if callback, exists := element.Callbacks["on_click"]; exists {
		cache := element.cached()
		if cache.click == nil {
			cache.click = new(callback)
		}
		result.OnClick(func() { emit(*cache.click, json.RawMessage(`{}`)) })
	}
	if element.keyInput != nil {
		bindPluginKeys(result, element.keyInput)
	}
	if bind := mounted.runtime.bindings.BindActions; bind != nil && !mounted.suspended {
		bind(context, result, *element, emit)
	}
	return result, nil
}

// scrollAxes reports the axes a package's own container scrolls.
func (mounted *Mounted) scrollAxes(element *NativeElement) scrollParent {
	if element.Module != "gpui-kit" && element.Module != "gpui-base" && element.Module != "gpui-component" {
		return scrollParent{}
	}
	var parent scrollParent
	for _, style := range element.Styles {
		switch style.Name {
		case "overflow_scroll", "overflow_scrollbar":
			parent.x, parent.y = true, true
		case "overflow_x_scroll", "overflow_x_scrollbar":
			parent.x = true
		case "overflow_y_scroll", "overflow_y_scrollbar":
			parent.y = true
		}
	}
	if parent.x || parent.y {
		parent.id = mounted.widgetID(element)
	}
	return parent
}

// scrollPercentage reports whether an element sizes itself by a percentage
// of an axis its parent scrolls.
func scrollPercentage(element *NativeElement, parent scrollParent) bool {
	for _, style := range element.Styles {
		name := style.Name
		var argument any
		if len(style.Arguments) > 0 && json.Unmarshal(style.Arguments[0], &argument) != nil {
			continue
		}
		if tail, exists := runtimeScaleStyle(name); exists {
			name, argument = tail.name, tail.value
		}
		horizontal, vertical := false, false
		switch name {
		case "w", "min_w", "max_w":
			horizontal = true
		case "h", "min_h", "max_h":
			vertical = true
		case "size":
			horizontal, vertical = true, true
		default:
			continue
		}
		if _, percentage, _, err := runtimeLength(argument); err == nil && percentage && (horizontal && parent.x || vertical && parent.y) {
			return true
		}
	}
	return false
}

// scrollViewport is the box a percentage on a scrolling axis of the parent
// being built resolves against, once that parent has been laid out.
func (mounted *Mounted) scrollViewport() (box ui.Rect, x, y bool) {
	if len(mounted.scrolling) == 0 {
		return ui.Rect{}, false, false
	}
	parent := mounted.scrolling[len(mounted.scrolling)-1]
	box = mounted.scrollBoxes[parent.id]
	return box, parent.x && box.W > 0, parent.y && box.H > 0
}

func (mounted *Mounted) renderCapturedImage(context *ui.Context, element *NativeElement) (ui.Element, error) {
	properties := runtimeProperties(element)
	resource := runtimeString(properties["path"])
	_, bitmap := mounted.bundle.Images[resource]
	_, source := mounted.bundle.Files[resource]
	if !bitmap && (!source || !strings.HasSuffix(resource, ".svg")) {
		return ui.Box(), nil
	}
	image, err := mounted.image(resource)
	if err != nil {
		return ui.Element{}, err
	}
	fit := ui.Contain
	switch runtimeString(properties["fit"]) {
	case "fill":
		fit = ui.FillBox
	case "cover":
		fit = ui.Cover
	}
	result := ui.Image(func() ui.ImageSource { return image }).Fit(fit).Element.Style(sty.Size(sty.Fill))
	width, widthOK := properties["width"].(float64)
	height, heightOK := properties["height"].(float64)
	if widthOK && heightOK && width > 0 && height > 0 && width <= math.MaxFloat32 && height <= math.MaxFloat32 {
		result.Style(sty.Width(float32(width)), sty.Height(float32(height)), sty.AspectRatio(float32(width)/float32(height)))
	}
	if runtimeBool(properties["circular"]) {
		result.Style(sty.Radius(9999))
	}
	return result, nil
}

func (mounted *Mounted) renderCore(context *ui.Context, element *NativeElement, children func()) (ui.Element, error) {
	properties := runtimeProperties(element)
	label := runtimeString(properties["label"])
	if label == "" {
		label = element.Text
	}
	var result ui.Element
	switch element.Export {
	case "Text", "Label", "ShimmerText", "Kbd", "TableHead", "TableCell":
		// The bridge emits literal strings as gpui-kit/Text leaves. Keep
		// only those bound: component labels may also name their widget.
		if element.Module == "gpui-kit" && element.Export == "Text" && len(element.Children) == 0 && properties["label"] == nil {
			cache := element.cached()
			if cache.text == nil {
				cache.text = ui.NewSignal(element.Text)
			}
			result = ui.Text(cache.text)
		} else {
			result = ui.Text(label)
		}
		if mounted.truncating {
			// MyGo keeps a line to itself on the text, not on its container.
			result.Style(sty.SingleLine(true), sty.Shrink(1), sty.MinWidth(0))
		}
		if element.Export == "ShimmerText" {
			result = kit.Shimmer(context, label, 14, theme.Of(context).Foreground)
		}
	case "Div", "VFlex", "Form", "VForm", "Table", "TableBody", "AccordionItem", "AccordionPanel", "ResizablePanel":
		axes := mounted.scrollAxes(element)
		switch {
		case axes.x && axes.y:
			result = ui.Column().Style(sty.Overflow(sty.ScrollBoth))
		case axes.x:
			result = ui.Column().Style(sty.Overflow(sty.ScrollX))
		case axes.y:
			result = ui.ScrollView()
		default:
			result = ui.Column()
		}
		if _, sized := properties["size"]; element.Export == "ResizablePanel" && element.panelAxis != 0 && !sized {
			result.Style(sty.Grow(1), sty.Basis(0), sty.MinWidth(0), sty.MinHeight(0))
		}
		if axes.x || axes.y {
			// MyGo leaves a percentage of a scrolling axis unresolved, where
			// the reference resolves it against the scroll viewport: keep
			// the viewport for the children to resolve theirs against.
			if mounted.scrollBoxes == nil {
				mounted.scrollBoxes = map[uint64]ui.Rect{}
			}
			if slices.ContainsFunc(element.Children, func(child *NativeElement) bool { return scrollPercentage(child, axes) }) {
				size := result.Size()
				ui.Watch(size.Get, func(sz, _ ui.Size) {
					box := ui.Rect{W: sz.Width, H: sz.Height}
					if !mounted.closed && box.W > 0 && box.H > 0 && mounted.scrollBoxes[axes.id] != box {
						mounted.scrollBoxes[axes.id] = box
						mounted.refreshView()
					}
				})
			}
		}
	case "HFlex", "ToggleGroup", "TableHeader", "TableRow":
		result = ui.Row()
	case "HResizable", "VResizable", "Resizable":
		// A resizable group fills its place and lays its panels along its
		// axis: a panel with a size keeps it there, the others share the
		// rest. The panels are not dragged: MyGo's Split holds two panes
		// and sizes the first, where a group sizes any of several.
		vertical := element.Export == "VResizable" || element.Export == "Resizable" && runtimeString(properties["axis"]) == "vertical"
		result = ui.Row()
		axis := panelHorizontal
		if vertical {
			result, axis = ui.Column(), panelVertical
		}
		result.Style(sty.Size(sty.Fill), sty.MinWidth(0), sty.MinHeight(0), sty.Align(sty.Stretch))
		for _, child := range element.Children {
			child.panelAxis = axis
		}
	case "Tabs", "TabBar":
		return mounted.renderTabs(context, element, properties)
	case "HorizontalRadioGroup", "RadioGroup":
		return mounted.renderRadioGroup(context, element, properties)
	case "Field":
		return mounted.renderField(context, element, properties, children)
	case "Accordion":
		return mounted.renderAccordion(context, element, properties)
	case "Collapsible":
		return mounted.renderCollapsible(context, element, properties, children)
	case "StatusBar":
		return mounted.renderStatusBar(context, element, children)
	case "Pagination":
		return mounted.renderPagination(context, element, properties)
	case "Button", "Link", "Tab", "AccordionTrigger":
		if element.Module == "gpui-base" {
			// The reference's Base controls have no look: the package's own
			// styles are all they draw, selected or not. A Button and a Tab
			// center their content on a line as high as its text; a Link
			// and an AccordionTrigger are plain blocks.
			result = ui.ButtonBase().Label(label).Style(sty.Shrink(1)).DimDisabled(false)
			if element.Export == "Button" || element.Export == "Tab" {
				result.Style(sty.LineHeight(1))
			} else {
				result.Style(sty.Direction(sty.Vertical), sty.Align(sty.Stretch), sty.Justify(sty.Start))
			}
			if len(element.Children) == 0 && label != "" {
				result.Children(func() { ui.Text(label) })
			}
			break
		}
		variant := runtimeString(properties["variant"])
		// labeled is whether the Kit button built its own label.
		labeled := true
		// The Kit look's edges, which the package's own styles refine edge
		// by edge as the reference refines its Button's.
		palette := theme.Of(context)
		look := &elementLook{padding: [4]float32{0, 12, 0, 12}, radius: [4]float32{palette.Radius, palette.Radius, palette.Radius, palette.Radius}}
		element.look = look
		switch {
		case variant == "primary" || runtimeBool(properties["primary"]):
			result = kit.Primary(context, label, runtimeBool(properties["disabled"]))
			labeled = false
		case variant == "outline" || runtimeBool(properties["outline"]) || runtimeBool(properties["secondary"]):
			result = kit.Secondary(context, label)
			look.border = [4]float32{1, 1, 1, 1}
		case variant == "danger" || runtimeBool(properties["danger"]):
			result = kit.Danger(context, label)
		case runtimeBool(properties["success"]):
			result = kit.Primary(context, label, runtimeBool(properties["disabled"])).Style(sty.Background(theme.Of(context).Success))
			labeled = false
		case runtimeBool(properties["warning"]):
			result = kit.Primary(context, label, runtimeBool(properties["disabled"])).Style(sty.Background(theme.Of(context).Warning))
			labeled = false
		case runtimeBool(properties["link"]):
			result = kit.Ghost(context, label, false).Style(sty.TextColor(theme.Of(context).Link))
			labeled = false
			look.padding = [4]float32{}
		case element.Export != "Button" || runtimeBool(properties["ghost"]) || runtimeBool(properties["text"]) || variant == "ghost":
			result = kit.Ghost(context, label, runtimeBool(properties["selected"])).Style(sty.Padding(6, 10))
			labeled = false
			look.padding = [4]float32{6, 10, 6, 10}
		default:
			// The reference's Button without a variant is Kit's default
			// button, as the application's own secondary actions.
			result = kit.Secondary(context, label)
			look.border = [4]float32{1, 1, 1, 1}
		}
		// An icon-only button has no text from which to derive its name.
		// Keep the tooltip out of the visual label and respect explicit names.
		if element.Export == "Button" && label == "" && len(element.Children) == 1 && element.Children[0].Export == "Icon" && runtimeString(properties["accessibility_label"]) == "" {
			if hint := runtimeString(properties["tooltip"]); hint != "" {
				result.Label(hint)
			}
		}
		if !labeled && len(element.Children) == 0 && label != "" {
			result.Children(func() { ui.Text(label).Style(sty.FontSize(kit.RowFont), sty.SingleLine(true)) })
		}
	case "Checkbox", "Radio", "Toggle", "Switch":
		identifier := mounted.widgetID(element)
		value := snapshotSignal(mounted.toggles, identifier, runtimeBool(properties["checked"]) || runtimeBool(properties["selected"]))
		switch element.Export {
		case "Checkbox", "Radio":
			result = ui.Checkbox(value, label)
		case "Toggle":
			result = ui.Toggle(value, label)
		case "Switch":
			result = ui.Switch(value, "").Label(label)
		}
		result.OnChange(func() { mounted.emitValue(element, "on_change", value.Peek()) })
	case "Spinner":
		result = kit.Busy(context)
	case "Progress", "ProgressTrack", "ProgressIndicator", "SliderTrack", "SliderIndicator":
		value := runtimeFloat(properties["value"])
		result = ui.ProgressBar(float64(value) / 100)
	case "Icon":
		name := runtimeString(properties["icon"])
		if name == "" {
			if arguments, ok := properties["arguments"].([]any); ok && len(arguments) != 0 {
				name = runtimeString(arguments[0])
			}
		}
		icon, err := icons.Plugin(name)
		if err != nil {
			return ui.Element{}, err
		}
		if icons.Colored(name) {
			// A brand mark in its own colors, at an icon's default size.
			result = ui.Image(icon).Element.Style(sty.Size(16))
		} else {
			result = ui.Icon(icon)
		}
	case "Tag", "Badge":
		// Kit tags are text leaves in beta.14. Flatten the script's text
		// children before creating them rather than parenting text to text.
		var text strings.Builder
		text.WriteString(label)
		var appendLabel func(*NativeElement)
		appendLabel = func(child *NativeElement) {
			text.WriteString(child.Text)
			for _, nested := range child.Children {
				appendLabel(nested)
			}
		}
		for _, child := range element.Children {
			appendLabel(child)
		}
		result = kit.Tag(context, text.String())
		// gpui-component's variants: secondary and outline are neutral, the
		// status ones take their tone; primary keeps Kit's tag.
		palette := theme.Of(context)
		switch variant := runtimeString(properties["variant"]); variant {
		case "secondary", "outline":
			result.Style(sty.Background(palette.Muted), sty.TextColor(palette.Foreground))
		case "danger", "success", "warning", "info":
			tone := map[string]sty.Color{"danger": palette.Danger, "success": palette.Success, "warning": palette.Warning, "info": palette.Info}[variant]
			result.Style(sty.Background(tone.Alpha(0.12)), sty.TextColor(tone))
		}
		return result, nil
	case "Editor", "Input", "Textarea", "NumberInput", "OtpInput":
		state, _ := properties["state"].(map[string]any)
		if state == nil {
			if arguments, ok := properties["arguments"].([]any); ok && len(arguments) > 0 {
				state, _ = arguments[0].(map[string]any)
			}
		}
		identifier := mounted.widgetID(element)
		value := snapshotSignal(mounted.inputs, identifier, runtimeString(state["value"]))
		if element.Export == "Editor" {
			result = ui.Column()
			leaf := kit.Code(context, result, value, kit.CodeOptions{
				Editable: !runtimeBool(properties["read_only"]),
				Numbers:  runtimeBool(properties["line_numbers"]),
				Changed: func(text string) {
					value.Set(text)
					mounted.changeState(state, text)
				},
			})
			element.Focus = func() bool {
				leaf.Focus()
				return true
			}
		} else {
			if element.Export == "Textarea" {
				result = ui.TextArea(value).Element
			} else {
				result = ui.TextInput(value).Element
			}
			result.Placeholder(runtimeString(state["placeholder"])).Label(label)
			result.OnChange(func() { mounted.changeState(state, value.Peek()) })
		}
	case "Diff":
		return mounted.renderDiff(context, element, properties)
	case "TextView":
		result = ui.Column()
		if runtimeString(properties["format"]) == "markdown" {
			kit.Markdown(context, element.Text, kit.MarkdownProps{})
		} else {
			ui.Text(element.Text).Selectable()
		}
	case "Svg", "Image", "AvatarImage":
		resource := runtimeString(properties["path"])
		if resource == "" {
			resource = runtimeString(properties["id"])
		}
		image, err := mounted.image(resource)
		if err != nil {
			return ui.Element{}, err
		}
		result = ui.Image(func() ui.ImageSource { return image }).Fit(ui.Contain).Element
	case "Avatar", "AvatarFallback", "Attachment", "AccordionHeader", "TableCaption", "Scrollbar":
		result = ui.Box()
	case "Popover", "HoverCard", "Popup", "DropdownMenu":
		identifier := mounted.widgetID(element)
		open := mounted.popovers[identifier]
		if open == nil {
			open = ui.NewSignal(false)
			mounted.popovers[identifier] = open
		}
		trigger := element.Slots["trigger"]
		if len(trigger) == 0 {
			result = kit.Ghost(context, label, open.Peek())
		} else {
			var err error
			result, err = mounted.renderElement(context, trigger[0])
			if err != nil {
				return ui.Element{}, err
			}
		}
		result.OnClick(func() { open.Set(!open.Peek()) })
		kit.Popover(context, result, open, func(ui.Element) {
			for _, child := range element.Slots["content"] {
				if _, err := mounted.renderElement(context, child); err != nil {
					mounted.failure = err
				}
			}
			children()
		})
		return result, nil
	case "Path":
		return mounted.renderPath(context, element, properties)
	default:
		return ui.Element{}, fmt.Errorf("plugin core element %q has no native renderer", element.Export)
	}
	if len(element.Children) != 0 {
		result.Children(children)
	}
	for _, name := range []string{"header", "content", "input", "panel", "footer", "image", "fallback"} {
		if slot := element.Slots[name]; len(slot) != 0 {
			result.Children(func() {
				for _, child := range slot {
					if _, err := mounted.renderElement(context, child); err != nil {
						mounted.failure = err
					}
				}
			})
		}
	}
	return result, nil
}

func (mounted *Mounted) changeState(state map[string]any, value string) {
	if mounted.suspended {
		return
	}
	if identifier := runtimeFloat(state["__coreState"]); identifier > 0 {
		if _, err := mounted.call("stateChange", uint64(identifier), value); err != nil {
			mounted.failure = err
		} else {
			mounted.refreshView()
		}
	}
}

func (mounted *Mounted) image(name string) (ui.ImageSource, error) {
	if mounted.seenImages != nil {
		mounted.seenImages[name] = struct{}{}
	}
	if image, exists := mounted.images[name]; exists {
		return image, nil
	}
	if source, exists := mounted.bundle.Files[name]; exists && strings.HasSuffix(strings.ToLower(name), ".svg") {
		image, err := ui.ParseSVG([]byte(source))
		if err == nil {
			mounted.images[name] = image
		}
		return image, err
	}
	encoded, exists := mounted.bundle.Images[name]
	if !exists {
		return nil, fmt.Errorf("plugin image %q is not a declared resource", name)
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	dimensions, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if dimensions.Width > 2048 || dimensions.Height > 2048 || uint64(dimensions.Width)*uint64(dimensions.Height)*4 > 16*1024*1024 {
		return nil, errors.New("plugin image exceeds its decoded size limit")
	}
	image, err := ui.DecodeImage(data)
	if err == nil {
		mounted.images[name] = image
	}
	return image, err
}

func runtimeString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func runtimeFloat(value any) float32 {
	switch number := value.(type) {
	case float64:
		return float32(number)
	case float32:
		return number
	case int:
		return float32(number)
	}
	return 0
}

func runtimeBool(value any) bool {
	boolean, _ := value.(bool)
	return boolean
}

func runtimeTheme(palette *theme.Palette) map[string]any {
	result := map[string]any{}
	_ = json.Unmarshal(ThemeSnapshot(palette), &result)
	result["dark"] = palette.Dark
	result["spacing"] = map[string]any{"base": 4}
	result["radius"] = map[string]any{"default": palette.Radius, "large": palette.RadiusLg, "sm": float32(4), "md": palette.Radius, "lg": palette.RadiusLg, "xl": float32(12)}
	// Package layouts use the bridge's 16 DIP base and Kit's standard mono text.
	result["typography"] = map[string]any{
		"mono": "monospace", "md": map[string]any{"size": 16}, "mono_md": map[string]any{"size": kit.RowFont},
	}
	return result
}
