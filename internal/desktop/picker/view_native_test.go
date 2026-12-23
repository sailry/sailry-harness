package picker

import (
	"slices"
	"testing"
	"testing/fstest"
	"time"

	format "github.com/egoist/mygo/i18n"
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// bench is a picker in a window of its own, and the host it browses.
type bench struct {
	t  *testing.T
	s  *State
	tt *ui.Tester
	// ctx owns the demo flag and the window palette.
	ctx     *ui.Context
	palette *theme.Palette
}

func newBench(t *testing.T, o Options) *bench {
	t.Helper()
	b := &bench{t: t, s: &State{}}
	b.tt = ui.NewTesterWith(func() {
		c := ui.Current()
		b.ctx = c
		i18n.Bind(c, i18n.New())
		theme.Apply(c, theme.BuiltinID, theme.Light)
		kit.SetDemo(c, false)
		ui.Effect(func() { b.palette = theme.Of(c) })
		b.s.View(c)
		kit.ToastHost(c)
	}, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(b.tt.Close)
	b.tt.SetLocale("en")
	if o.Title == "" {
		o.Title, o.Confirm = "directory_title", "directory_title"
	}
	b.s.Open(o)
	b.tt.Frame()
	b.settle()
	return b
}

func TestModifiedHourCycle(t *testing.T) {
	b := newBench(t, Options{Mode: Directory, Source: NewCatalog(false).Source(), Preview: true})
	defer uitest.CheckSignals(t, b.tt)
	list := b.s.list
	at := CatalogNow.Add(-3 * time.Hour)
	for _, cycle := range []int{12, 24} {
		b.tt.SetRegion(format.Region{HourCycle: cycle})
		b.settle()
		clock := format.FormatDate("en", at, format.DateOptions{Skeleton: "jm", HourCycle: cycle})
		short := en("directory_modified_today", "time", clock)
		b.has(short)
		if list == nil || b.s.list != list {
			t.Fatal("hour cycle replaced the file list")
		}
		b.tt.MoveTo(b.text(short).Center())
		b.settle()
		b.has(format.FormatDate("en", at, format.DateOptions{Date: format.LongStyle, Time: format.MediumStyle, HourCycle: cycle}))
		b.hover(0, 0)
		b.settle()
	}
}

// control is the topmost control of a role named name.
func (b *bench) control(name string, roles ...ui.AccessRole) (ui.AccessInfo, bool) {
	all := b.tt.AccessAll()
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Name == name && slices.Contains(roles, all[i].Role) {
			return all[i], true
		}
	}
	return ui.AccessInfo{}, false
}

type testInk = st.Color

func (b *bench) idle() bool              { return !b.tt.FrameRequested() }
func (b *bench) windowSize(w, h int)     { b.tt.Resize(float32(w), float32(h)); b.settle() }
func (b *bench) scrollDown(r ui.Rect)    { b.tt.Wheel(r.Center(), 0, 4000, false, 0); b.settle() }
func (b *bench) scrollToRow(i int)       { b.s.list.ScrollTo(i, st.Start); b.settle() }
func (b *bench) enterFilter(text string) { b.s.filterText.Set(text); b.tt.Frame() }
func (b *bench) toggleHidden()           { b.s.setHidden(!b.s.Hidden); b.tt.Frame() }
func (b *bench) markDemo()               { kit.SetDemo(b.ctx, true); b.settle() }
func (b *bench) addRow(name string) {
	b.t.Helper()
	point := b.row(name).Bounds.Center()
	b.tt.Press(point, ui.Cmd)
	b.tt.Release(point)
}
func (b *bench) hover(x, y float32) { b.tt.MoveTo(ui.Point{X: x, Y: y}) }
func (b *bench) tap(x, y float32)   { b.tt.ClickAt(ui.Point{X: x, Y: y}) }
func (b *bench) doubleTap(x, y float32) {
	p := ui.Point{X: x, Y: y}
	b.tt.ClickAt(p)
	b.tt.ClickCount(p, 2)
	b.settle()
}
func (b *bench) dragTitle(x, y, dx, dy float32) {
	b.tt.Press(ui.Point{X: x, Y: y}, 0)
	end := ui.Point{X: x + dx, Y: y + dy}
	b.tt.MoveTo(end)
	b.tt.Frame()
	b.tt.Release(end)
	b.settle()
}

func TestFilteredCursorDoesNotWriteDuringRender(t *testing.T) {
	b := newBench(t, Options{Source: NewCatalog(false).Source()})
	b.click("scratch")
	if b.s.current != "scratch" {
		t.Fatal("missing initial folder selection")
	}
	b.enterFilter("Desktop")
	if reads := b.tt.Untracked(); len(reads) > 0 {
		t.Fatalf("filter read outside binding: %v", reads)
	}
	if b.s.current != "" || b.s.cursorKey.Peek() != "" || len(b.tt.OwnedWrites()) != 0 {
		t.Fatalf("filtered selection=%q cursor=%q writes=%v", b.s.current, b.s.cursorKey.Peek(), b.tt.OwnedWrites())
	}
}

func TestDeferredCrumbMenu(t *testing.T) {
	host := newRemote()
	b := newBench(t, Options{Source: host.source(), Initial: "/Users/alex/scratch/new-project"})
	host.hold = true
	b.press("/Users/alex ›")
	if !b.item(en("plugins_loading")).Disabled || len(host.held) != 1 {
		t.Fatal("missing pending read")
	}
	host.held[0]()
	b.settle()
	b.lacks(en("plugins_loading"))
	b.item("sailry")
	host.hold = false
	b.click("sailry")
	if b.s.listing.Path != "/Users/alex/sailry" {
		t.Fatalf("menu led to %q", b.s.listing.Path)
	}
}

func TestCallerStateKeepsPickerMounted(t *testing.T) {
	valid, pending := ui.NewSignal(true), ui.NewSignal(false)
	b := newBench(t, Options{Source: NewCatalog(false).Source(), Valid: valid.Get, Pending: pending.Get, Choose: func([]string) bool { pending.Set(true); return false }})
	list := b.s.list
	b.click("scratch")
	b.press(en("directory_title"))
	if !b.s.Showing() || !b.button(en("directory_title")).Disabled || b.s.list != list {
		t.Fatal("pending choice replaced the list or left Confirm enabled")
	}
	pending.Set(false)
	valid.Set(false)
	b.settle()
	b.has(en("directory_stale"))
	if !b.button(en("directory_title")).Disabled || b.s.current != "scratch" || b.s.list != list {
		t.Fatal("stale picker lost its state or allowed confirmation")
	}
	valid.Set(true)
	b.settle()
	if b.button(en("directory_title")).Disabled || b.s.list != list {
		t.Fatal("recovering the caller replaced the list or left Confirm disabled")
	}
}

func TestPickerTracksTableAndDialogLabels(t *testing.T) {
	b := newBench(t, Options{Mode: Directory, Source: NewCatalog(false).Source(), Preview: true})
	defer uitest.CheckSignals(t, b.tt)
	for _, key := range []string{"files_entry_name", "directory_size", "directory_modified", "directory_kind"} {
		b.has(en(key))
	}
	b.s.tiles.Set(true)
	b.settle()
	if b.s.grid == nil {
		t.Fatal("missing grid")
	}
	b.s.tiles.Set(false)
	b.settle()
	b.tt.SetLocale("zh-CN")
	b.settle()
	for _, key := range []string{"files_entry_name", "directory_size", "directory_modified", "directory_kind"} {
		b.has(i18n.In("zh-CN", key))
	}
	b.tt.SetLocale("en")
	b.settle()
	list := b.s.list
	for _, tc := range []struct{ from, title string }{{"", "directory_create"}, {"scratch", "files_rename"}} {
		b.s.name(tc.from)
		b.settle()
		b.has(en(tc.title))
		b.tt.Type("draft")
		value := b.s.nameText.Peek()
		if value == tc.from {
			t.Fatal("name field did not accept input")
		}
		// A replacement catalog with identical translations should preserve
		// both the current listing and the text being edited.
		i18n.Bind(b.ctx, i18n.New(fstest.MapFS{"locales/en.yml": {Data: []byte("{}")}}))
		b.s.notify()
		b.settle()
		field, ok := b.tt.AccessByRole(ui.RoleTextField, en("directory_name"))
		if !ok || !field.Focused || b.s.nameText.Peek() != value || b.s.list != list {
			t.Fatalf("lost %s draft, focus or listing", tc.title)
		}
		b.s.createOpen.Set(false)
		b.settle()
	}
	b.s.trashing.label = "scratch"
	b.s.trashOpen.Set(true)
	b.settle()
	b.has(en("directory_trash_confirm", "name", "scratch"))
	b.s.trashOpen.Set(false)
	b.settle()
	b.s.ask()
	b.settle()
	if input, ok := b.tt.AccessByRole(ui.RoleTextField, en("directory_address")); !ok || !input.Focused {
		t.Fatal("missing jump dialog")
	}
}
