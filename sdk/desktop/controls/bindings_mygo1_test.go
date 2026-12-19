//go:build mygo1

package controls_test

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/sdk/desktop/controls"
)

var _ func(*ui.Context, any, string, string, *ui.Signal[bool], bool) ui.Element = controls.FormSwitch

func TestFormSwitchTogglesAndRespectsDisabled(t *testing.T) {
	on := ui.NewSignal(false)
	disabledOn := ui.NewSignal(true)
	tt := uitest.Fast(func(c *ui.Context) {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
			controls.FormSwitch(c, "enabled", "Enable channel", "Receive external messages", on, false)
			controls.FormSwitch(c, "locked", "Locked toggle", "", disabledOn, true)
		})
	}, 420, 240, "en")
	t.Cleanup(tt.Close)
	if !tt.HasExactText("Enable channel") || !tt.HasExactText("Receive external messages") || !tt.HasExactText("Locked toggle") {
		t.Fatalf("missing FormSwitch text: %q", tt.Texts())
	}
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "Enable channel")
	if !ok {
		t.Fatal("missing switch accessibility node for Enable channel")
	}
	tt.ClickAt(sw.Bounds.Center())
	tt.Frame()
	if !on.Peek() {
		t.Fatal("FormSwitch did not toggle enabled switch to true")
	}
	locked, ok := tt.AccessByRole(ui.RoleSwitch, "Locked toggle")
	if !ok || !locked.Disabled {
		t.Fatalf("missing disabled switch: %+v", locked)
	}
	tt.ClickAt(locked.Bounds.Center())
	tt.Frame()
	if !disabledOn.Peek() {
		t.Fatal("disabled FormSwitch changed state on click")
	}
}

func TestBreadcrumbsDispatchAndDialogLifetime(t *testing.T) {
	open := ui.NewSignal(false)
	selected := -1
	tt := uitest.Fast(func(c *ui.Context) {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			controls.Breadcrumbs(c, "path", []string{"/", "src", "main"}, false, func(i int) {
				selected = i
				open.Set(true)
			})
			controls.Breadcrumbs(c, "locked", []string{"locked"}, true, func(int) { selected = -2 })
			controls.FormDialog(c, open, "Folder", func() { ui.Text("Contents") }, func() {
				controls.Secondary(c, "Done").OnClick(func() { open.Set(false) })
			})
		})
	}, 520, 320, "en")
	t.Cleanup(tt.Close)
	locked, ok := tt.AccessByRole(ui.RoleButton, "locked")
	if !ok || !locked.Disabled {
		t.Fatalf("disabled breadcrumb: %+v", locked)
	}
	tt.ClickAt(locked.Bounds.Center())
	tt.Frame()
	if selected != -1 || tt.HasExactText("Contents") {
		t.Fatal("disabled breadcrumb fired or dialog started open")
	}
	for i, label := range []string{"/", "src"} {
		if err := tt.Click(label); err != nil || selected != i || !open.Peek() || !tt.HasExactText("Contents") {
			t.Fatalf("open %q: %v, selected %d, texts %q", label, err, selected, tt.Texts())
		}
		if err := tt.Click("Done"); err != nil || open.Peek() {
			t.Fatalf("dismiss: %v, open %t", err, open.Peek())
		}
	}
	if len(tt.OwnedWrites()) != 0 || len(tt.Untracked()) != 0 {
		t.Fatalf("owned writes %v, untracked %v", tt.OwnedWrites(), tt.Untracked())
	}
}
