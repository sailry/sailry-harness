//go:build mygo1

package shell

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// The strip groups sessions by lane, folds a full group into +N and opens
// a hidden session from its popover.
func TestHeaderStrip(t *testing.T) {
	a, tt := newTester(t)
	// Four finished unread: two show, then +2.
	a.Data.Find("sailry/release").Status = preview.Unread
	a.Notify()
	tt.Frame()
	for _, name := range []string{
		"Tester coverage for the composer · Needs attention",
		"Invoice PDF rendering · Running",
		"Port the neutral theme tokens · Completed",
		"Windows release lint fixes · Completed",
	} {
		if _, ok := tt.AccessByRole(ui.RoleButton, name); !ok {
			t.Errorf("no strip button %q", name)
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Stabilize MCP warm-up tests · Completed"); ok {
		t.Error("a third finished session shows instead of +N")
	}
	snapshot(t, tt, "strip")
	clickButton(t, tt, "Completed · +2")
	tt.Frame()
	snapshot(t, tt, "strip-more")
	clickButton(t, tt, "Translate release notes · Completed")
	tt.Frame()
	if a.Sidebar.Selected != "chat/translate" || a.Page != ConversationPage {
		t.Fatalf("selected %q on %v", a.Sidebar.Selected, a.Page)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Stabilize MCP warm-up tests · Completed"); ok {
		t.Error("the popover stays open after a row opens its session")
	}
	t.Run("precedes preview and the panel toggle", testStripPlace)
	t.Run("folds between navigation and preview", testStripFolds)
	t.Run("asks for no frame at rest", testStripAtRest)
}

// stripButtons are the band's activity strip: its sessions' buttons and its
// groups' +N, with the box from the first to the last of them.
func stripButtons(tt *ui.Tester) (sessions, more int, box ui.Rect) {
	for _, info := range tt.AccessAll() {
		b := info.Bounds
		if info.Role != ui.RoleButton || b.W == 0 || b.Y+b.H > HeaderHeight {
			continue
		}
		for _, lane := range []string{"activity_waiting", "activity_running", "activity_completed"} {
			label := i18n.In("en", lane)
			switch {
			case strings.HasSuffix(info.Name, " · "+label):
				sessions++
			case strings.HasPrefix(info.Name, label+" · +"):
				more++
			default:
				continue
			}
			if box.W == 0 {
				box = b
			}
			end := max(box.X+box.W, b.X+b.W)
			box.X = min(box.X, b.X)
			box.W = end - box.X
		}
	}
	return sessions, more, box
}

// The shared activity strip ends at the main column's trailing controls.
func testStripPlace(t *testing.T) {
	a, tt := newTester(t)
	end := func(r ui.Rect) float32 { return r.X + r.W }
	checkBand := func() {
		t.Helper()
		_, _, box := stripButtons(tt)
		tag, present := tt.Find(i18n.In("en", "preview"))
		boundary := 1280 - HeaderInsets(ui.TitleBar{}) - HeaderButton
		if a.PanelOpen {
			boundary = 1280 - cardGap*1.5 - a.PanelWidth
		}
		if !present || tag.Y+tag.H > HeaderHeight || box.W == 0 || end(box) != tag.X-ButtonGap || end(tag) != boundary-ButtonGap {
			t.Errorf("misplaced strip %v and preview %v", box, tag)
		}
		for _, key := range []string{"chat_search", "chat_assets_title"} {
			if _, ok := headerButton(tt, i18n.In("en", key)); ok {
				t.Errorf("%q appears in the window header", key)
			}
		}
	}
	for _, open := range []bool{false, true} {
		a.PanelOpen = open
		a.Notify()
		still(tt)
		checkBand()
	}
	a.PanelOpen = false
	a.Sidebar.NewChat()
	a.Notify()
	still(tt)
	checkBand()
	for _, key := range []string{"chat_search", "chat_assets_title"} {
		if buttons(tt, i18n.In("en", key)) != 0 {
			t.Errorf("an empty conversation shows %q", key)
		}
	}
	if _, ok := headerButton(tt, i18n.In("en", "details")); !ok {
		t.Fatal("an empty conversation lost its details toggle")
	}
}

// In a narrow window, the groups fold and leave the card title its own row.
func testStripFolds(t *testing.T) {
	a, tt := newTester(t)
	a.Data.Find("sailry/release").Status = preview.Unread
	a.Notify()
	still(tt)
	wide, _, _ := stripButtons(tt)
	a.PanelOpen = true
	a.Notify()
	still(tt)
	if count, _, _ := stripButtons(tt); count != wide {
		t.Fatalf("opening the right card changed the strip from %d sessions to %d", wide, count)
	}
	tt.Resize(630, 820)
	still(tt)
	sessions, more, box := stripButtons(tt)
	if sessions >= wide || more == 0 {
		t.Fatalf("in the narrow header the strip shows %d sessions (%d before) and %d +N", sessions, wide, more)
	}
	// Four finished unread fold into their +N alone.
	if _, ok := headerButton(tt, i18n.In("en", "activity_completed")+" · +4"); !ok {
		t.Fatalf("the finished sessions did not fold into +4: %d sessions, %d +N", sessions, more)
	}
	tag, ok := tt.Find(i18n.In("en", "preview"))
	if !ok || box.X+box.W != tag.X-ButtonGap || tag.X+tag.W != 630-HeaderInsets(ui.TitleBar{})-HeaderButton-ButtonGap {
		t.Errorf("the folded strip %v does not end one gap before preview %v", box, tag)
	}
	toggle, ok := headerButton(tt, i18n.In("en", "sidebar_toggle"))
	if !ok || toggle.Bounds.X+toggle.Bounds.W+ButtonGap > box.X {
		t.Errorf("the strip %v overlaps navigation %v", box, toggle.Bounds)
	}
	shown := a.Data.Find(a.Sidebar.Selected)
	if shown == nil || shown.Title == "" {
		t.Fatalf("no titled conversation is shown: %q", a.Sidebar.Selected)
	}
	title, titled := mainHeaderTitle(tt, shown.Title, toggle.Bounds.X)
	find, found := mainHeaderButton(tt, i18n.In("en", "chat_search"))
	if !titled || !found || title.X+title.W > find.Bounds.X {
		t.Errorf("the title %v should stay in the main card before Find %v", title, find.Bounds)
	}
	// A +N still opens its group.
	clickButton(t, tt, i18n.In("en", "activity_completed")+" · +4")
	tt.Frame()
	clickButton(t, tt, "Translate release notes · Completed")
	tt.Frame()
	if a.Sidebar.Selected != "chat/translate" {
		t.Errorf("a folded group's row selected %q", a.Sidebar.Selected)
	}
}

// The strip's room is measured from the last frame's layout: a header at
// rest asks for no frame, alone and over a split. The preview shell animates
// on its own, so the header is built alone, with no session running.
func testStripAtRest(t *testing.T) {
	a := New(preview.Load())
	rest := func(list []*preview.Conversation) {
		for _, cv := range list {
			if cv.Status == preview.Running {
				cv.Status = preview.Unread
			}
		}
	}
	for _, pr := range a.Data.Projects {
		rest(pr.Conversations)
	}
	rest(a.Data.Unassigned)
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		a.context = c
		a.changes = ui.NewSignal(uint64(0))
		a.requests = a.changes
		a.followPanes()
		a.bindLayout(c)
		ui.Column().Key("frame").Style(style.Size(style.Fill)).Children(func() {
			a.header(c, a.geometry.Peek())
			ui.Box().Style(style.Height(1))
			ui.DynamicOn(func() *panes.Node { a.Observe(); return a.panes.Displayed() }, func(tree *panes.Node) {
				if tree == nil {
					a.mainHeader(c)
					return
				}
				for _, pane := range a.panes.Members(a.panes.Active) {
					ui.Column().Key(pane).Style(style.Width(style.Fill)).Children(func() { a.paneHeader(c, pane) })
				}
			})
		})
	}, 1280, 820, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	check := func(state string) {
		t.Helper()
		tt.Frame()
		tt.Advance(time.Second)
		if tt.FrameRequested() {
			t.Fatalf("%s: the header at rest keeps redrawing", state)
		}
		if _, _, box := stripButtons(tt); box.W == 0 {
			t.Fatalf("%s: the header has no strip", state)
		}
	}
	check("alone")
	if _, ok := mainHeaderButton(tt, i18n.In("en", "chat_search")); !ok {
		t.Fatal("the header alone has no Find")
	}
	if !a.panes.Drop(session(preview.Big), session(themeChat), panes.Right) {
		t.Fatal("drop")
	}
	a.followPanes()
	a.Notify()
	check("split")
	if _, ok := headerButton(tt, i18n.In("en", "chat_search")); ok {
		t.Fatal("the band keeps Find over a split")
	}
	if n := buttons(tt, i18n.In("en", "chat_search")); n != 2 {
		t.Fatalf("the split's pane headers have %d Find buttons, want 2", n)
	}
}
