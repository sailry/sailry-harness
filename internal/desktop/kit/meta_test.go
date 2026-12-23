package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestMetaFitsTextAroundLeadingAndInlineContent(t *testing.T) {
	uitest.Parallel(t)
	const title = "Review changes across all shared workspaces"
	const description = "Compare the project settings across all connected workspaces. Include the shared configuration, pending invitations and recent changes in the review."
	lines, leading, edits := ui.NewSignal(1), ui.NewSignal(true), 0
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Size(s.Fill), s.Padding(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Children(func() {
				ui.Dynamic(func() {
					label := MetaProps{Title: title, Description: description, DescriptionLines: lines.Get(),
						BeforeTitle: func() { Tag(c, "Kind").Style(s.Shrink(0)) },
						AfterTitle:  func() { Tag(c, "New").Style(s.Shrink(0)) },
					}
					if leading.Get() {
						label.Leading = func() { ui.Text("JD").Style(s.Size(28)) }
					}
					Meta(c, label).Style(s.Grow(1))
				})
				ui.Button("Edit").Style(s.Shrink(0)).OnClick(func() { edits++ })
			})
		})
	}, 320, 360, "")
	t.Cleanup(tt.Close)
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
	lines.Set(2)
	tt.Frame()
	double := rect(description)
	lines.Set(0)
	tt.Frame()
	full := rect(description)
	if single.H >= double.H || double.H >= full.H {
		t.Fatalf("description height with one, two and unlimited lines: %g, %g, %g", single.H, double.H, full.H)
	}
	leading.Set(false)
	tt.Frame()
	if tt.HasText("JD") || rect("Kind").X >= prefix.X || rect(description).X != rect("Kind").X {
		t.Fatal("an absent avatar retained its slot")
	}
}

func TestRowTextTracksDescriptionInk(t *testing.T) {
	mounts := 0
	tt := uitest.Fast(func(c *ui.Context) {
		mounts++
		RowText(c, "Name", "Description")
	}, 360, 180, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.SetDark(true)
	tt.Frame()
	if mounts != 1 || !tt.HasText("Description") {
		t.Fatalf("row mounts %d, texts %q", mounts, tt.Texts())
	}
}
