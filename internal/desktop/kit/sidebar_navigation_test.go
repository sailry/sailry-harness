package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestSidebarConnectionStatusBindings(t *testing.T) {
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, nil)
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Width(240)).Children(func() {
			SidebarListRow{Key: "active", Title: "Local", Active: true}.DrawConnection(c)
			SidebarListRow{Key: "idle", Title: "Remote"}.DrawConnection(c)
		})
	}, 260, 160, 1, "en", uitest.Quiet)
	defer tt.Close()
	for _, locale := range []string{"en", "zh-CN", "en"} {
		tt.SetLocale(locale)
		tt.Frame()
		for _, key := range []string{"connector_connected", "connector_not_connected"} {
			if _, ok := tt.Find(i18n.In(locale, key)); !ok {
				t.Fatalf("missing %s status for %s", key, locale)
			}
		}
	}
	if len(tt.Untracked())+len(tt.OwnedWrites())+len(tt.StoreWrites())+len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v owned=%v store=%v static=%v", tt.Untracked(), tt.OwnedWrites(), tt.StoreWrites(), tt.StaticEffects())
	}
}

func TestSidebarIconEntryTrailing(t *testing.T) {
	uitest.Parallel(t)

	activated := ""
	const longTitle = "Very long project title that should truncate without clipping trailing"
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Width(240), s.Padding(8), s.Gap(4)).Children(func() {
			SidebarIconEntryTrailing(
				c, "top", "Inbox", false, false,
				func() { ui.Text("L1").Style(s.FontSize(12), s.Shrink(0)) },
				func() { Badge(c, "7", Info).Style(s.Shrink(0)) },
				func() { activated = "top" },
			)
			SidebarIconEntryTrailing(
				c, "nested", "Alpha", true, true,
				func() { ui.Text("L2").Style(s.FontSize(12), s.Shrink(0)) },
				func() {
					StatusDot(c, Caution, "Attention")
					ui.Text("3").Style(s.FontSize(12), s.Shrink(0))
				},
				func() { activated = "nested" },
			)
			SidebarIconEntryTrailing(
				c, "long", longTitle, false, false,
				nil,
				func() { Badge(c, "99", Neutral).Style(s.Shrink(0)) },
				func() { activated = "long" },
			)
			SidebarIconEntryTrailing(
				c, "plain", "Overview", false, false,
				nil, nil,
				func() { activated = "plain" },
			)
			SidebarIconEntry(
				c, "legacy", "Board", false, false,
				nil,
				func() { activated = "legacy" },
			)
		})
	}, 260, 220, 1, "", uitest.Quiet)
	t.Cleanup(tt.Close)
	tt.Frame()

	access := func(name string) ui.AccessInfo {
		t.Helper()
		a, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("missing accessible element %q in %q", name, tt.Texts())
		}
		return a
	}

	topRow := access("Inbox")
	nestedRow := access("Alpha")
	longRow := access(longTitle)
	plainRow := access("Overview")
	legacyRow := access("Board")

	topLeading, ok := tt.Find("L1")
	if !ok {
		t.Fatalf("missing top leading slot in %q", tt.Texts())
	}
	topTrailing, ok := tt.Find("7")
	if !ok {
		t.Fatalf("missing top trailing slot in %q", tt.Texts())
	}
	if topLeading.X != topRow.Bounds.X+8 {
		t.Errorf("top leading x=%v, want row.X+8 (%v)", topLeading.X, topRow.Bounds.X+8)
	}
	if topTrailing.X <= topLeading.X+topLeading.W {
		t.Errorf("top trailing x=%v should be right of leading (%+v)", topTrailing.X, topLeading)
	}
	if topTrailing.X+topTrailing.W > topRow.Bounds.X+topRow.Bounds.W {
		t.Errorf("top trailing (%+v) exceeds row bounds (%+v)", topTrailing, topRow.Bounds)
	}

	// Nested row uses inset 30 instead of 8 (22 DIPs further right).
	nestedLeading, ok := tt.Find("L2")
	if !ok {
		t.Fatalf("missing nested leading slot in %q", tt.Texts())
	}
	nestedDot, ok := tt.Find("Attention")
	if !ok {
		t.Fatalf("missing nested trailing status dot in %q", tt.Texts())
	}
	nestedCount, ok := tt.Find("3")
	if !ok {
		t.Fatalf("missing nested trailing count in %q", tt.Texts())
	}
	if nestedLeading.X != nestedRow.Bounds.X+30 {
		t.Errorf("nested leading x=%v, want row.X+30 (%v)", nestedLeading.X, nestedRow.Bounds.X+30)
	}
	if nestedLeading.X-topLeading.X != 22 {
		t.Errorf("nested inset delta = %v, want 22", nestedLeading.X-topLeading.X)
	}
	if nestedDot.X <= nestedLeading.X+nestedLeading.W || nestedCount.X <= nestedDot.X+nestedDot.W {
		t.Errorf("nested trailing order invalid: leading=%+v dot=%+v count=%+v", nestedLeading, nestedDot, nestedCount)
	}

	// Long title must keep the trailing badge inside the row's bounds.
	longTrailing, ok := tt.Find("99")
	if !ok {
		t.Fatalf("missing long-row trailing badge in %q", tt.Texts())
	}
	if longTrailing.X+longTrailing.W > longRow.Bounds.X+longRow.Bounds.W {
		t.Errorf("long-row trailing (%+v) overflowed row bounds (%+v)", longTrailing, longRow.Bounds)
	}

	// Nil trailing matches SidebarIconEntry geometry.
	if plainRow.Bounds.X != legacyRow.Bounds.X || plainRow.Bounds.W != legacyRow.Bounds.W || plainRow.Bounds.H != legacyRow.Bounds.H {
		t.Errorf("nil-trailing bounds %+v differ from SidebarIconEntry bounds %+v", plainRow.Bounds, legacyRow.Bounds)
	}

	// Selected state sets accessible selection and paints a distinct background fill.
	if !(nestedRow.Selected || nestedRow.Checked) {
		t.Errorf("selected nested row access state = %+v, want selected/checked", nestedRow)
	}
	if topRow.Selected || topRow.Checked {
		t.Errorf("unselected top row access state = %+v, want unselected", topRow)
	}
	at := func(x, y float32) s.Color {
		px := tt.Image().RGBAAt(int(x), int(y))
		return s.RGBA(px.R, px.G, px.B, 1)
	}
	if at(nestedRow.Bounds.X+4, nestedRow.Bounds.Y+nestedRow.Bounds.H/2) == at(plainRow.Bounds.X+4, plainRow.Bounds.Y+plainRow.Bounds.H/2) {
		t.Errorf("selected nested row did not paint distinct selection background from unselected row")
	}

	// Activation via click fires activate for each row.
	if err := tt.Click("Inbox"); err != nil {
		t.Fatalf("click top row: %v", err)
	}
	if activated != "top" {
		t.Fatalf("top activation = %q, want %q", activated, "top")
	}
	if err := tt.Click("Alpha"); err != nil {
		t.Fatalf("click nested row: %v", err)
	}
	if activated != "nested" {
		t.Fatalf("nested activation = %q, want %q", activated, "nested")
	}
	if err := tt.Click("Overview"); err != nil {
		t.Fatalf("click plain row: %v", err)
	}
	if activated != "plain" {
		t.Fatalf("plain activation = %q, want %q", activated, "plain")
	}
}

func TestConnectionRowsShareTreeGuideAndStatusColumn(t *testing.T) {
	uitest.Parallel(t)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			SidebarTree(c, func() {
				SidebarListRow{Key: "local", Title: "Local", Active: true}.DrawConnection(c)
				SidebarFolderRow{Key: "lab", Title: "Lab"}.Draw(c, func() {
					SidebarListRow{Key: "staging", Title: "Staging", Detail: "Read only", Selected: true}.DrawConnection(c)
				})
			})
		})
	}, 240, 150, "en")
	t.Cleanup(tt.Close)
	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q in %v", label, tt.Texts())
		}
		return r
	}
	local, staging := bounds("Local"), bounds("Staging")
	online, offline := bounds("Connected"), bounds("Not connected")
	if staging.X <= local.X || online.X != offline.X {
		t.Fatalf("unexpected tree or status positions: %v / %v, %v / %v", local, online, staging, offline)
	}
	for row, dot := range map[ui.Rect]ui.Rect{local: online, staging: offline} {
		if row.H != SidebarChildHeight || dot.X+dot.W != row.X+row.W-8 || dot.Y+dot.H/2 != row.Y+row.H/2 {
			t.Fatalf("unexpected row height or trailing status position: row %v, dot %v", row, dot)
		}
	}
}

func TestSidebarSearchInsetAction(t *testing.T) {
	uitest.Parallel(t)
	open, query := ui.NewSignal(true), ui.NewSignal("long connection name beyond the visible field")
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			ui.Show(open, func() {
				SidebarSearch(c, query, open, "Search", "Filter", "Close")
			})
		})
	}, 188, 80, "en")
	t.Cleanup(tt.Close)
	field, ok := tt.AccessByRole(ui.RoleTextField, "Search")
	button, found := tt.AccessByRole(ui.RoleButton, "Close")
	f, b := field.Bounds, button.Bounds
	if !ok || !found || b.X <= f.X+f.W/2 || b.X+b.W > f.X+f.W || b.Y < f.Y || b.Y+b.H > f.Y+f.H {
		t.Fatalf("close control %v outside field %v", b, f)
	}
	tt.ClickAt(ui.Point{X: f.X + 10, Y: f.Y + f.H/2})
	tt.Frame()
	click := func() { tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}); tt.Frame() }
	click()
	if query.Peek() != "" || !open.Peek() {
		t.Fatal("clearing text closed the search")
	}
	tt.Type("again")
	tt.Frame()
	if query.Peek() != "again" {
		t.Fatal("clearing lost input focus")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if open.Peek() || query.Peek() != "" {
		t.Fatal("Escape kept the search open or filtered")
	}
	open.Set(true)
	tt.Frame()
	click()
	if open.Peek() {
		t.Fatal("empty search did not close")
	}
}
