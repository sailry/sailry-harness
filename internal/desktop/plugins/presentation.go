package plugins

import (
	"bytes"

	nodeplugins "github.com/sailry/sailry-harness/internal/node/plugins"
)

// The bridge issues fresh IDs for every render, even for a notification
// without a visual change. Compare only passive layouts, text and simple
// buttons. Native controls may own drafts, focus, measurement or timers.
// Use the script data budget for comparisons, not an element count. If
// exceeded the snapshot still renders normally, without a second encoding.
func (mounted *Mounted) retainPresentation(previous, next *NativeElement) bool {
	if previous == nil || next == nil || mounted.closed || mounted.suspended {
		return false
	}
	check := presentationCheck{mounted: mounted, remaining: nodeplugins.ScriptMaxDataBytes}
	if !check.equal(previous, next) {
		return false
	}
	// Update handlers only after the whole branch matched. The script's
	// public Snapshot and retired callback references stay immutable.
	for _, pair := range check.clicks {
		cell := pair[0].cached().click
		if cell == nil {
			cell = new(CallbackRef)
			pair[0].cache.click = cell
		}
		*cell = pair[1].Callbacks["on_click"]
		pair[1].cached().click = cell
	}
	return true
}

type presentationCheck struct {
	mounted   *Mounted
	remaining int
	clicks    [][2]*NativeElement
}

func (p *presentationCheck) equal(a, b *NativeElement) bool {
	if a == nil || b == nil {
		return false
	}
	p.remaining -= len(a.Text) + len(a.Props) + len(a.Module) + len(a.Export)
	if p.remaining < 0 || a.Module != b.Module || a.Export != b.Export ||
		a.Text != b.Text || !bytes.Equal(a.Props, b.Props) || len(a.Children) != len(b.Children) ||
		len(a.Styles) != len(b.Styles) || len(a.Slots)+len(b.Slots) != 0 || len(a.Callbacks) != len(b.Callbacks) {
		return false
	}
	kind := a.Module + "/" + a.Export
	switch kind {
	case "gpui-kit/Div", "gpui-kit/Text", "gpui-component/Button", "gpui-component/Label", "gpui-component/Text":
		if _, custom := p.mounted.runtime.components[kind]; custom {
			return false
		}
	case "sailry/ui/Workspace":
		if p.mounted.runtime.components["sailry/ui/Workspace"].workspace == nil {
			return false
		}
	default:
		return false
	}
	if len(a.Callbacks) != 0 {
		if len(a.Callbacks) != 1 || a.Callbacks["on_click"].ID == 0 || b.Callbacks["on_click"].ID == 0 {
			return false
		}
		p.clicks = append(p.clicks, [2]*NativeElement{a, b})
	}
	for i, style := range a.Styles {
		other := b.Styles[i]
		p.remaining -= len(style.Name) + 1
		if p.remaining < 0 || style.Name != other.Name || len(style.Arguments) != len(other.Arguments) {
			return false
		}
		switch style.Name {
		case "track_focus", "transition", "overflow_scroll", "overflow_scrollbar", "overflow_x_scroll", "overflow_x_scrollbar", "overflow_y_scroll", "overflow_y_scrollbar":
			return false
		}
		for j, arg := range style.Arguments {
			p.remaining -= len(arg) + 1
			if p.remaining < 0 || !bytes.Equal(arg, other.Arguments[j]) {
				return false
			}
		}
	}
	for i, child := range a.Children {
		if !p.equal(child, b.Children[i]) {
			return false
		}
	}
	return true
}
