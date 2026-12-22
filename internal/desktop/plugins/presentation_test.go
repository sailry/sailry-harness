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
