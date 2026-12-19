package kit

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRowSelection(t *testing.T) {
	var s RowSelection[string]
	order := []string{"a", "b", "c", "d"}
	s.Click("d", order, 0)
	s.Click("b", order, ui.Shift)
	if got := s.Context("c", []string{"c", "b", "c"}); !slices.Equal(got, []string{"c", "b"}) || !s.Has("d") {
		t.Fatalf("context = %v, want unique visible rows without discarding hidden choices", got)
	}
	s.Click("c", order, ui.Cmd)
	if s.Has("c") || s.Len() != 2 {
		t.Fatal("toggle did not remove only c")
	}
	s.Click("a", order, ui.Ctrl|ui.Shift)
	if got := s.Context("a", order); !slices.Equal(got, order) {
		t.Fatalf("additive range = %v", got)
	}
	s.Reset()
	s.Click("a", order, ui.Shift)
	if s.Len() != 1 || !s.Has("a") {
		t.Fatal("reset retained a range anchor")
	}
	if got := s.Context("b", order); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("context on an unselected row = %v", got)
	}
}
