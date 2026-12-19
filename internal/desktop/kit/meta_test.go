//go:build !mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestMetaFitsTextAroundLeadingAndInlineContent(t *testing.T) {
	uitest.Parallel(t)
	const title = "Review changes across all shared workspaces"
	const description = "Compare the project settings across all connected workspaces. Include the shared configuration, pending invitations and recent changes in the review."
	lines, leading, edits := 1, true, 0
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column(c).Fill().Padding(8).Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
				label := MetaProps{Title: title, Description: description, DescriptionLines: lines,
					BeforeTitle: func() { Tag(c, "Kind").Shrink(0) },
					AfterTitle:  func() { Tag(c, "New").Shrink(0) },
				}
				if leading {
					label.Leading = func() { ui.Text(c, "JD").Size(28, 28) }
				}
				Meta(c, label).Grow(1)
				ui.Button(c, "Edit").Shrink(0).OnClick(func() { edits++ })
			})
		})
	}, 320, 360, "")
	rect := func(text string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(text)
		if !ok || r.W <= 0 || r.H <= 0 {
			t.Fatalf("missing %q in %q", text, tt.Texts())
		}
		return r
	}
	avatar, prefix, name, suffix, action := rect("JD"), rect("Kind"), rect(title), rect("New"), rect("Edit")
	single := rect(description)
	if prefix.X < avatar.X+avatar.W || name.X < prefix.X+prefix.W-1 || suffix.X < name.X+name.W-1 || action.X < suffix.X+suffix.W-1 {
		t.Fatalf("overlapping record: avatar %v, prefix %v, title %v, suffix %v, action %v", avatar, prefix, name, suffix, action)
	}
	if single.X != prefix.X || single.X+single.W > action.X+1 || single.Y < name.Y+name.H-1 {
		t.Fatalf("description %v is outside the text column below %v", single, name)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Edit"); !ok {
		t.Fatal("the trailing action lost its accessible name")
	}
	if err := tt.Click("Edit"); err != nil || edits != 1 {
		t.Fatalf("trailing action: clicks %d, error %v", edits, err)
	}
	lines = 2
	tt.Frame()
	double := rect(description)
	lines = 0
	tt.Frame()
	full := rect(description)
	if single.H >= double.H || double.H >= full.H {
		t.Fatalf("description height with one, two and unlimited lines: %g, %g, %g", single.H, double.H, full.H)
	}
	leading = false
	tt.Frame()
	if tt.HasText("JD") || rect("Kind").X >= prefix.X || rect(description).X != rect("Kind").X {
		t.Fatal("an absent avatar retained its slot")
	}
}
