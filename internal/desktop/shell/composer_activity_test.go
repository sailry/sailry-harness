package shell

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

// The working conversation's activity strip shows every capsule, their
// popovers open, and actions reaching the host only say so; an idle one
// shows only the Git badge, and a strip without capsules keeps its row.
func TestActivityStrip(t *testing.T) {
	a, tt := newFastTester(t)
	defer checkShellSignals(t, tt)
	added, removed := 0, 0
	for _, f := range a.Data.Workspace.Changes {
		added += f.Added
		removed += f.Removed
	}
	git := []string{fmt.Sprintf("+%d", added), fmt.Sprintf("-%d", removed)}
	running := ": " + i18n.In("en", "chat_running")
	terminals := i18n.In("en", "background_count", "count", 2)
	want := append([]string{"Running", i18n.In("en", "composer_todo_count", "completed", 1, "total", 3),
		terminals, "5173", i18n.In("en", "composer_subagent_one")}, git...)
	for _, s := range want {
		if !tt.HasText(s) {
			t.Fatalf("the strip does not show %q: %q", s, tt.Texts())
		}
	}
	snapshot(t, tt, "composer-activity")

	open := func(name, shows, shot string) {
		t.Helper()
		// The popover before is closed first: where the strip wraps, as
		// with wider fonts, it lies over the capsules of the row above.
		tt.Key(0, ui.KeyEscape)
		tt.Advance(time.Second)
		tt.Frame()
		trigger, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("no capsule %q: %q", name, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: trigger.Bounds.X + trigger.Bounds.W/2, Y: trigger.Bounds.Y + trigger.Bounds.H/2})
		tt.Advance(time.Second) // the popover's entrance
		tt.Frame()
		if !tt.HasText(shows) {
			t.Fatalf("the %q popover does not show %q: %q", name, shows, tt.Texts())
		}
		snapshot(t, tt, shot)
		tt.Frame()
	}
	open(terminals+running, "npx vite --port 5173", "composer-activity-commands")
	clickButton(t, tt, "npx vite --port 5173") // its output opens
	tt.Frame()
	if !tt.HasText("➜  Local:   http://localhost:5173/") {
		t.Errorf("the command's output does not show: %q", tt.Texts())
	}
	tt.Advance(2 * time.Second) // the toast before is gone
	// The row's Stop, not the composer's of the same name.
	row, _ := tt.AccessByRole(ui.RoleButton, "npx vite --port 5173")
	stopped := false
	for _, e := range tt.AccessAll() {
		b := e.Bounds
		if e.Role == ui.RoleButton && e.Name == i18n.In("en", "background_end") && b.Y < row.Bounds.Y+row.Bounds.H && b.Y+b.H > row.Bounds.Y {
			tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			stopped = true
		}
	}
	if !stopped {
		t.Fatalf("the command row has no Stop")
	}
	tt.Frame()
	if !tt.HasText(i18n.In("en", "preview_notice")) {
		t.Errorf("stopping a command does not say it is a preview: %q", tt.Texts())
	}
	if _, found := tt.AccessByRole(ui.RoleButton, "Goal"); found {
		t.Fatal("the preview still offers the retired Goals plugin")
	}
	open(i18n.In("en", "composer_subagent_one")+running, "Measure scroll frames", "composer-activity-subagents")
	open(i18n.In("en", "task_progress"), "Run the benchmarks", "composer-activity-progress")

	// A port is a capsule of its own: one press opens its service (here the
	// preview's notice), with no list or command text between.
	tt.Key(0, ui.KeyEscape)
	tt.Advance(2 * time.Second) // the toast before is gone
	tt.Frame()
	clickButton(t, tt, i18n.In("en", "port_mappings")+": 5173")
	tt.Frame()
	if !tt.HasText(i18n.In("en", "preview_notice")) {
		t.Errorf("pressing a port does not open its service: %q", tt.Texts())
	}
	if tt.HasText("npx vite --port 5173") {
		t.Errorf("pressing a port shows its command: %q", tt.Texts())
	}
	snapshot(t, tt, "composer-activity-services")

	// An idle conversation in a repository shows +added/-removed beside the
	// header Overview button (no floating Git capsule in the activity strip).
	click(t, tt, "Port the neutral theme tokens")
	tt.Frame()
	if !tt.HasText(git[0]) || tt.HasText("12m") || tt.HasText(terminals) {
		t.Fatalf("the idle conversation's header diff: %q", tt.Texts())
	}
	if _, hasOldChip := tt.AccessByRole(ui.RoleButton, fmt.Sprintf("Git +%d -%d", added, removed)); hasOldChip {
		t.Fatalf("floating Git capsule must not be shown in the activity strip")
	}
	badge, _ := tt.Find(git[0])
	// Clicking the header Overview button with +added -removed toggles the
	// overview card/popover showing changed files; clicking a file opens its diff.
	first := a.Data.Workspace.Changes[0].Path
	if !tt.HasText(first) {
		tt.ClickAt(ui.Point{X: badge.X + badge.W/2, Y: badge.Y + badge.H/2})
		tt.Advance(time.Second)
		tt.Frame()
	}
	if a.PanelOpen && a.Panel.Active.Kind == "git" {
		t.Errorf("toggling the overview button must not open the Git panel directly")
	}
	snapshot(t, tt, "composer-activity-git")
	clickButton(t, tt, first)
	if !a.PanelOpen || a.Panel.Active.Kind != "git" || a.Panel.Active.ID != first {
		t.Errorf("a changed file opens %+v, not its diff", a.Panel.Active)
	}
	// Compare activity rows at the same width. The file opened a detail
	// panel, whose compact context bar has a different height.
	a.PanelOpen = false
	a.Notify()
	tt.Advance(time.Second)
	tt.Frame()
	tt.Frame()
	draft, _ := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
	// Switching to a project conversation without git changes keeps the composer row height steady.
	a.Data.Workspace.Changes = nil
	a.Notify()
	clickSidebarRow(t, tt, "Outline for the trip report")
	tt.Frame()
	if tt.HasText(git[0]) {
		t.Fatalf("a conversation without changes shows Git changes")
	}
	if empty, _ := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer")); empty.Bounds.Y != draft.Bounds.Y {
		t.Errorf("the empty strip moves the composer: %v then %v", draft.Bounds.Y, empty.Bounds.Y)
	}
}
