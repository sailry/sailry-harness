package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestActivityOverflowSurvivesSessionPublications(t *testing.T) {
	a, tt := newFastTester(t)
	a.Data.Find("sailry/release").Status = preview.Unread
	a.Notify()
	settle(tt)
	defer uitest.CheckSignals(t, tt)
	clickButton(t, tt, "Completed · +2")
	tt.Frame()
	const item = "Translate release notes · Completed"
	point := func() ui.Point {
		t.Helper()
		row, ok := tt.AccessByRole(ui.RoleButton, item)
		if !ok {
			t.Fatal("lost open activity list")
		}
		return row.Bounds.Center()
	}
	p := point()
	tt.Press(p, 0)
	tt.Frame()
	for _, project := range a.Data.Projects {
		for i, source := range project.Conversations {
			replacement := *source
			project.Conversations[i] = &replacement
		}
	}
	a.Notify()
	tt.Frame()
	point()
	a.Data.Find("sailry/release").Title = "Revised release"
	a.Notify()
	tt.Frame()
	point()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Revised release · Completed"); !ok {
		t.Fatal("stale title in open activity list")
	}
	tt.Release(p)
	tt.Frame()
	if a.Sidebar.Selected != "chat/translate" {
		t.Fatalf("activity press lost: %s", a.Sidebar.Selected)
	}
}
