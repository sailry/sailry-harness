package sidebar

import (
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestSidebarTitleInk(t *testing.T) {
	s := New(&viewmodel.Data{Projects: []*viewmodel.Project{
		{ID: "p", Name: "Project", Conversations: []*viewmodel.Conversation{{ID: "p1", Title: "Project session"}, {ID: "p2", Title: "Selected session"}}},
	}}, "p2")
	s.Sections = func(*ui.Context) []Section {
		return []Section{{Key: "bots", Title: "Bot group", Rows: []SectionRow{
			{Key: "assistant", Title: "Assistant", Collapsible: true, DefaultOpen: true, Children: []SectionRow{
				{Key: "child", Title: "Bot session", Running: true},
				{Key: "active", Title: "Selected bot", Selected: true},
			}},
		}}}
	}
	var p *theme.Palette
	const scale = 2
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(st.Width(st.Fill), st.Height(st.Fill), st.Background(func() st.Color { p = theme.Of(c); return p.Background })).Children(func() { View(c, s) })
	}, 340, 450, scale, "en", uitest.Quiet)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	// A solid stroke in the dark theme has the brightest blue channel.
	// Inspect the first half only, excluding trailing actions and indicators.
	check := func(label string, want st.Color) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q in %v", label, tt.Texts())
		}
		img := tt.Image()
		var peak uint8
		for y := int(r.Y * scale); y < int((r.Y+r.H)*scale); y++ {
			for x := int(r.X * scale); x < int((r.X+r.W/2)*scale); x++ {
				peak = max(peak, img.RGBAAt(x, y).B)
			}
		}
		if d := int(peak) - int(want.B); d < -4 || d > 4 {
			t.Errorf("%q peak blue = %d, want %d", label, peak, want.B)
		}
		return r
	}
	check("Assistant", p.BodyInk())
	check("Project", p.BodyInk())
	check("Bot session", p.SecondaryInk())
	check("Project session", p.SecondaryInk())
	check("Selected bot", p.SidebarAccentForeground)
	check("Selected session", p.SidebarAccentForeground)
	const group = "Bot group"
	r := check(group, p.HeadingInk())
	y := r.Y + r.H/2
	before := tt.Image().RGBAAt(170*scale, int(y*scale))
	tt.MoveTo(ui.Point{X: r.X + 8, Y: y})
	tt.Frame()
	check(group, p.BodyInk())
	if got := tt.Image().RGBAAt(170*scale, int(y*scale)); got != before {
		t.Errorf("group hover changed background from %v to %v", before, got)
	}
	tt.MoveTo(ui.Point{X: 331, Y: 415})
	tt.Frame()
	check(group, p.HeadingInk())
	for range 14 {
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if tt.Focused(group) {
			check(group, p.BodyInk())
			return
		}
	}
	t.Fatal("could not focus group")
}
