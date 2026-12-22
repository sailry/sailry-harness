package shell

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestWorkspaceTabSurvivesSiblingRename(t *testing.T) {
	a, tt := workspaceGroupsFixture(t, 1280, Assembly{})
	a.OpenConversation("e")
	a.Data.Unassigned = append(a.Data.Unassigned, &viewmodel.Conversation{ID: "f", Title: "Conversation f"})
	a.OpenConversation("f")
	a.Notify()
	settle(tt)
	defer uitest.CheckSignals(t, tt)
	b, ok := headerButton(tt, "Conversation e")
	if !ok {
		t.Fatal("missing target tab")
	}
	p := b.Bounds.Center()
	tt.Press(p, 0)
	tt.Frame()
	a.Data.Find("f").Title = "Renamed longer active tab"
	a.Notify()
	settle(tt)
	if _, ok := headerButton(tt, "Renamed longer active tab"); !ok {
		t.Fatal("stale neighboring tab")
	}
	tt.Release(p)
	tt.Frame()
	if a.panes.Active != session("e") {
		t.Fatalf("lost tab press: %v", a.panes.Active)
	}
}
