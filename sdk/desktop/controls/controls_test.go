package controls_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop/controls"
)

func TestControlsSDKExports(t *testing.T) {
	t.Parallel()

	var _ func(*ui.Context, ...string) ui.Element = controls.Tags
	var _ func(*ui.Context, controls.MetaProps) ui.Element = controls.Meta
	var _ func(*ui.Context, string, []string, func(), func()) ui.Element = controls.MediaTagRow
	var _ func(*ui.Context, string, ...string) = controls.TagRecord
	var _ func(*ui.Context, any, func(), string, []string, string, func()) ui.Element = controls.LeadTagRow
	var _ func(*ui.Context, string, string, bool, bool, func(), func(), func()) = controls.SidebarIconEntryTrailing
	var _ func(*ui.Context, string, string, int, func()) ui.Element = controls.InspectorSection
	var _ func(*ui.Context, func()) ui.Element = controls.InspectorSections
	var _ func(*ui.Context, any, controls.ListRowProps) ui.Element = controls.ListRow
	var _ func(*ui.Context, any, func()) ui.Element = controls.ListGroup
	var _ func(*ui.Context, string) ui.Element = controls.ListHeading
	var _ func(*ui.Context, float32, func()) = controls.ReplyingRing
	var _ func(*ui.Context, any, string, string, *bool, bool) bool = controls.FormSwitch
	var _ func(*ui.Context, any, string) ui.Element = controls.EmptyBox
	var _ func(*ui.Context, any, string, []controls.TimelineItem) ui.Element = controls.Timeline
	var _ = controls.ListRowProps{Actions: []controls.ListRowAction{{Label: "Archive"}}}

	if controls.TitleGap != 5 {
		t.Fatalf("TitleGap = %d, want 5", controls.TitleGap)
	}
	if controls.InspectorSpace != 24 {
		t.Fatalf("InspectorSpace = %d, want 24", controls.InspectorSpace)
	}
	if controls.PageTitleFont != 18 {
		t.Fatalf("PageTitleFont = %d, want 18", controls.PageTitleFont)
	}
	if controls.DialogTitleFont != 16 {
		t.Fatalf("DialogTitleFont = %d, want 16", controls.DialogTitleFont)
	}
	if controls.RowFont != 14 {
		t.Fatalf("RowFont = %d, want 14", controls.RowFont)
	}
	if controls.IconFont != 14 {
		t.Fatalf("IconFont = %d, want 14", controls.IconFont)
	}
}

func TestFormSwitchTogglesAndRespectsDisabled(t *testing.T) {
	on := false
	disabledOn := true
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() {
			controls.FormSwitch(c, "enabled", "Enable channel", "Receive external messages", &on, false)
			controls.FormSwitch(c, "locked", "Locked toggle", "", &disabledOn, true)
		})
	}, 420, 240)
	tt.Frame()
	if !tt.HasText("Enable channel") || !tt.HasText("Receive external messages") || !tt.HasText("Locked toggle") {
		t.Fatalf("missing FormSwitch text: %q", tt.Texts())
	}
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "Enable channel")
	if !ok {
		t.Fatal("missing switch accessibility node for Enable channel")
	}
	tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	tt.Frame()
	if !on {
		t.Fatal("FormSwitch did not toggle enabled switch to true")
	}
	if locked, ok := tt.AccessByRole(ui.RoleSwitch, "Locked toggle"); ok {
		tt.ClickAt(locked.Bounds.X+locked.Bounds.W/2, locked.Bounds.Y+locked.Bounds.H/2)
		tt.Frame()
	}
	if !disabledOn {
		t.Fatal("disabled FormSwitch changed state on click")
	}
}
