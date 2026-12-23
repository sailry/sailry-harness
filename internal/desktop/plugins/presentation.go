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
	return mounted.tryRetain(previous, next, true)
}

func (mounted *Mounted) retainSlot(previous, next *NativeElement) bool {
	// A slot is published during the native build, outside the script
	// watch. Never write text signals from inside that build.
	return mounted.tryRetain(previous, next, false)
}

func (mounted *Mounted) tryRetain(previous, next *NativeElement, updateText bool) bool {
	if previous == nil || next == nil || mounted.closed || mounted.suspended {
		return false
	}
	check := presentationCheck{mounted: mounted, remaining: nodeplugins.ScriptMaxDataBytes, updateText: updateText}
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
	for _, pair := range check.texts {
		if updateText {
			pair[0].cache.text.Set(pair[1].Text)
		} else {
			// Replacing the body publishes a fresh snapshot of the same
			// sidebar. Future text updates must reach its original binding.
			pair[1].cached().text = pair[0].cache.text
		}
	}
	return true
}

type presentationCheck struct {
	mounted    *Mounted
	remaining  int
	clicks     [][2]*NativeElement
	updateText bool
	texts      [][2]*NativeElement
}

func (p *presentationCheck) equal(a, b *NativeElement) bool {
	if a == nil || b == nil {
		return false
	}
	p.remaining -= max(len(a.Text), len(b.Text)) + len(a.Props) + len(a.Module) + len(a.Export)
	if p.remaining < 0 || a.Module != b.Module || a.Export != b.Export ||
		!bytes.Equal(a.Props, b.Props) || len(a.Children) != len(b.Children) ||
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
		// Changes in a document or dialog must not republish its unchanged
		// file sidebar. Without an explicit ID, native events target the
		// generation-specific node, so even identical props need a redraw.
		if p.updateText || len(a.Callbacks) != 0 || !p.mounted.runtime.components[kind].stableSlot {
			return false
		}
		_, props, err := nativeElementProps(a)
		if err != nil || nativeProp(props, "id", "") == "" {
			return false
		}
	}
	if a.cache != nil && a.cache.text != nil {
		changed := a.cache.text.Peek() != b.Text
		if changed && !p.updateText {
			return false
		}
		if changed || !p.updateText {
			p.texts = append(p.texts, [2]*NativeElement{a, b})
		}
	} else if a.Text != b.Text {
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
