package plugins

import (
	"testing"
)

// A script can return many simple rows while staying well within the
// data budget. Callbacks must only advance after every child matches.
func TestRetainScriptPresentation(t *testing.T) {
	mounted := &Mounted{runtime: &Runtime{}}
	create := func(id uint64) *NativeElement {
		root := &NativeElement{Module: "gpui-kit", Export: "Div", Callbacks: map[string]CallbackRef{"on_click": {Generation: id, ID: id}}}
		for range 1024 {
			root.Children = append(root.Children, &NativeElement{Module: "gpui-kit", Export: "Text", Text: "Row"})
		}
		return root
	}
	prev, next := create(1), create(2)
	if !mounted.retainPresentation(prev, next) || prev.cached().click.ID != 2 || prev.Callbacks["on_click"].ID != 1 {
		t.Fatal("presentation or public callback references changed unexpectedly")
	}
	other := create(3)
	end := len(other.Children) - 1
	other.Children[end].Text = "Updated"
	if mounted.retainPresentation(prev, other) || prev.cached().click.ID != 2 {
		t.Fatal("a changed final row must invalidate the presentation atomically")
	}
	for _, child := range []*NativeElement{nil, {Module: "gpui-component", Export: "Editor"}, {Module: "gpui-kit", Export: "Div", Styles: []ElementStyle{{Name: "track_focus"}}}} {
		prev.Children[end], other.Children[end] = child, child
		if mounted.retainPresentation(prev, other) {
			t.Fatal("missing or stateful child was treated as passive")
		}
	}
}

func TestNativeSlotRetentionRequiresStableControlIdentity(t *testing.T) {
	const key = "sailry/ui/ResourceTree"
	runtime := &Runtime{components: map[string]NativeComponent{key: {stableSlot: true}}}
	mounted := &Mounted{runtime: runtime}
	tree := func(id uint64, props string) *NativeElement {
		return &NativeElement{ID: id, Module: "sailry/ui", Export: "ResourceTree", Props: []byte(props)}
	}
	const props = `{"id":"files","items":"[]"}`
	prev, next := tree(10, props), tree(11, props)
	if !mounted.retainSlot(prev, next) || mounted.retainPresentation(prev, next) {
		t.Fatal("stable native controls should only be retained in workspace slots")
	}
	if mounted.retainSlot(tree(10, "{}"), tree(11, "{}")) {
		t.Fatal("a missing native ID would target the previous node")
	}
	runtime.components[key] = NativeComponent{}
	if mounted.retainSlot(prev, next) {
		t.Fatal("a custom renderer inherited native retention")
	}
}
