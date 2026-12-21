package kit

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// A section shows its title and its count as a tag only when there is one.
func TestInspectorSection(t *testing.T) {
	uitest.Parallel(t)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
			InspectorSections(c, func() {
				InspectorSection(c, "members", "Members", 3, func() { ui.Text("Ada") })
				InspectorSection(c, "files", "Files", 0, func() { ui.Text("None yet") })
			})
		})
	}, 400, 300, "")
	t.Cleanup(tt.Close)
	for _, s := range []string{"Members", "3", "Ada", "Files", "None yet"} {
		if !tt.HasText(s) {
			t.Errorf("no %q: %q", s, tt.Texts())
		}
	}
	if tt.HasText("0") {
		t.Error("a zero count shows")
	}
	ada, _ := tt.Find("Ada")
	files, _ := tt.Find("Files")
	if gap := files.Y - (ada.Y + ada.H); gap < InspectorSpace-1 || gap > InspectorSpace+1 {
		t.Errorf("sections are %v apart, want %d", gap, InspectorSpace)
	}
}

// A list row opens on a click anywhere outside its own buttons; its
// actions show on hover without moving the row, run alone, and show for
// the keyboard focus too.
func TestListRow(t *testing.T) {
	uitest.Parallel(t)
	opened, archived, answered := 0, 0, 0
	var p *theme.Palette
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		p = ui.Untrack(func() *theme.Palette { return theme.Of(c) })
		ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
			ui.Button("Before")
			ListHeading(c, "Today")
			ListGroup(c, "list", func() {
				ListRow(c, "a", ListRowProps{
					Leading:     func() { ui.Box().Style(s.Size(24), s.Background(p.Muted)) },
					Title:       "Review the plan",
					Tags:        []string{"Bot"},
					Meta:        "2m",
					Description: "Maya asks which option to take.",
					Below: func() {
						ui.Button("Yes").OnClick(func() { answered++ })
					},
					Actions: []ListRowAction{{Icon: icons.Archive, Label: "Archive", Run: func() { archived++ }}},
					Open:    func() { opened++ },
				})
				ListRow(c, "b", ListRowProps{Title: "Second", Meta: "1h", Selected: true, Open: func() {}})
			})
		})
	}, 500, 400, 1, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	for _, s := range []string{"Today", "Review the plan", "Bot", "2m", "Maya asks which option to take."} {
		if !tt.HasText(s) {
			t.Errorf("no %q: %q", s, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Archive"); ok {
		t.Error("the action shows at rest")
	}
	meta, _ := tt.Find("2m")
	desc, _ := tt.Find("Maya asks which option to take.")
	tt.MoveTo(ui.Point{X: desc.X + 4, Y: desc.Y + desc.H/2})
	tt.Advance(200 * time.Millisecond)
	action, ok := tt.AccessByRole(ui.RoleButton, "Archive")
	archive := action.Bounds
	if !ok {
		t.Fatal("the action does not show on hover")
	}
	if now, _ := tt.Find("2m"); now != meta {
		t.Errorf("the meta moved from %v to %v on hover", meta, now)
	}
	if archive.W != 28 || archive.H != 28 {
		t.Errorf("the action is %vx%v, want 28", archive.W, archive.H)
	}
	tt.ClickAt(ui.Point{X: archive.X + archive.W/2, Y: archive.Y + archive.H/2})
	tt.Frame()
	if archived != 1 || opened != 0 {
		t.Errorf("the action ran %d times, the row opened %d times", archived, opened)
	}
	if err := tt.Click("Yes"); err != nil {
		t.Fatal(err)
	}
	if answered != 1 || opened != 0 {
		t.Errorf("the option ran %d times, the row opened %d times", answered, opened)
	}
	tt.ClickAt(ui.Point{X: desc.X + 4, Y: desc.Y + desc.H/2})
	tt.Frame()
	title, _ := tt.Find("Review the plan")
	tt.ClickAt(ui.Point{X: title.X + 4, Y: title.Y + title.H/2})
	tt.Frame()
	tt.ClickAt(ui.Point{X: title.X - 20, Y: title.Y + title.H/2}) // the leading mark
	tt.Frame()
	if opened != 3 {
		t.Errorf("clicks on the texts and the leading mark opened the row %d times, want 3", opened)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Review the plan"); !ok {
		t.Fatal("the row is no button named by its title")
	}
	// The selected row has the selected fill at rest.
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.Advance(200 * time.Millisecond)
	second, _ := tt.Find("Second")
	px := func(x, y float32) s.Color {
		c := tt.Image().RGBAAt(int(x), int(y))
		return s.RGBA(c.R, c.G, c.B, 1)
	}
	rest, got := px(second.X-14, desc.Y+desc.H/2), px(second.X-14, second.Y+second.H/2)
	sel := p.Selected()
	a := float32(sel.A) / 255
	mix := func(o, u uint8) int { return int(float32(o)*a + float32(u)*(1-a) + 0.5) }
	near := func(x uint8, y int) bool { return int(x)-y <= 4 && y-int(x) <= 4 }
	if !near(got.R, mix(sel.R, rest.R)) || !near(got.G, mix(sel.G, rest.G)) || !near(got.B, mix(sel.B, rest.B)) {
		t.Errorf("the selected row is %v beside %v, want the selected fill", got, rest)
	}
	// A click's focus left on the row does not keep its actions out; the
	// keyboard's focus does.
	if _, ok := tt.AccessByRole(ui.RoleButton, "Archive"); ok {
		t.Error("the action stays after the pointer left")
	}
	if err := tt.Click("Before"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if tt.Focused("Review the plan") {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if !tt.Focused("Review the plan") {
		t.Fatal("Tab does not reach the row")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Archive"); !ok {
		t.Error("the action does not show for the keyboard focus")
	}
	for range 2 { // the option under the texts, then the action
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if !tt.Focused("Archive") {
		t.Error("Tab does not move from the row to its action")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Archive"); !ok {
		t.Error("the focused action hides")
	}
}
