package shell

import (
	"strconv"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/panes"
)

func TestSplitHistoryLifetime(t *testing.T) {
	a, _ := newMultiKindSplitTestApp()
	first := session(a.Sidebar.Selected)
	if !a.panes.Drop(first, session("background"), panes.Right) {
		t.Fatal("could not create background split")
	}
	a.MountPanel()
	key := a.panels.splitGroupKey
	group := a.panels.splitGroups[key]
	if group == nil {
		t.Fatal("missing split state")
	}
	for i := range 200 {
		sibling := session(strconv.Itoa(i))
		if !a.panes.Drop(session("main"), sibling, panes.Right) {
			t.Fatal("could not split")
		}
		a.MountPanel()
		if !a.panes.Detach(sibling) {
			t.Fatal("could not detach")
		}
		a.MountPanel()
	}
	if n := len(a.panels.splitGroups); n != 1 || a.panels.splitGroups[key] != group {
		t.Fatalf("got %d split histories, want only the original background split", n)
	}
	a.panes.Active = first
	a.MountPanel()
	a.panes.Follow(func(target panes.Target) bool { return target == first })
	a.MountPanel()
	if a.panels.splitGroups[key] != group {
		t.Fatal("temporarily offline split lost its history")
	}
	a.panes.Follow(func(panes.Target) bool { return true })
	a.MountPanel()
	a.panes.Dissolve(0)
	a.MountPanel()
	if len(a.panels.splitGroups) != 0 {
		t.Fatal("dissolved split retained its history")
	}
}
