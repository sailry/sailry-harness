package rows

import (
	"slices"
	"testing"
)

func TestSelection(t *testing.T) {
	var s Selection[int]
	s.Remove(0)
	s.Clear()
	if s.Len() != 0 || s.Has(0) || len(slices.Collect(s.All())) != 0 {
		t.Fatal("zero selection is not empty")
	}
	for _, key := range []int{2, 0, 1, 2} {
		s.Add(key)
	}
	if got := slices.Sorted(s.All()); s.Len() != 3 || !slices.Equal(got, []int{0, 1, 2}) {
		t.Fatalf("selected keys = %v", got)
	}
	// The file picker prunes hidden keys during iteration.
	for key := range s.All() {
		if key != 1 {
			s.Remove(key)
		}
	}
	if s.Len() != 1 || !s.Has(1) {
		t.Fatalf("visible keys = %v", slices.Collect(s.All()))
	}
	s.Clear()
	s.Add(0)
	if s.Len() != 1 || !s.Has(0) {
		t.Fatal("cleared selection did not accept row zero")
	}
}
