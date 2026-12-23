package conversation

import (
	"fmt"
	"strings"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestFinishFrameReleasesOnlyUnmountedTranscripts(t *testing.T) {
	s := New()
	left := []Turn{{ID: "left-old", User: "Left transcript", InputOnly: true}}
	right := []Turn{{ID: "right", User: "Right transcript", InputOnly: true}}
	leftSession, rightSession := &Session{}, &Session{}
	leftActions, rightActions := &still{}, &still{}
	showLeft, showRightRail := ui.NewSignal(true), ui.NewSignal(true)
	tt := ui.NewTester(func() {
		c := ui.Current()
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(st.Size(st.Fill)).Children(func() {
			ui.Column().Key("right-pane").Style(st.Width(300), st.Height(st.Fill)).Children(func() {
				View(c, s, "right", right, rightSession, rightActions)
				ui.Show(showRightRail, func() { Navigation(c, s) })
			})
			ui.Show(showLeft, func() {
				ui.Column().Key("left-pane").Style(st.Grow(1), st.Height(st.Fill)).Children(func() {
					Docked(c, s, "left", left, leftSession, leftActions, func() { ui.Box().Style(st.Height(32)) })
					Navigation(c, s)
				})
			})
		})
	}, 1260, 360)
	tt.SetLocale("en")
	leftLayout, rightLayout := s.List("left"), s.List("right")
	oldKey := leftLayout.Key
	leftList, rightList := s.lists["left"], s.lists["right"]
	leftRail, rightRail := leftList.nav, rightList.nav
	if oldKey(0) != "left-old" || leftRail == nil || leftRail.transcript != leftList || rightRail == nil || rightRail.transcript != rightList {
		t.Fatal("both transcripts and rails must be bound before hiding one")
	}
	assertDetached := func() {
		t.Helper()
		f := leftList.frame
		if f.turns != nil || f.session != nil || f.actions != nil || f.state != nil || f.c != nil {
			t.Error("the unmounted list still owns its render payload")
		}
		if leftRail.transcript != nil || leftRail.c != nil || oldKey(0) != 0 {
			t.Error("the old rail or key can still reach the unmounted transcript")
		}
		if s.lists["left"] != nil || s.docks["left"] != nil || s.views["left"] != nil ||
			s.area["left"] != (ui.Rect{}) || s.built["left"] || s.finds["left"] != nil || leftLayout.Key != nil {
			t.Error("unmounting retained transcript UI state")
		}
	}
	assertRightMounted := func() {
		t.Helper()
		if s.List("right") != rightLayout || rightLayout.Key(0) != "right" || !rightLayout.AtEnd() ||
			rightList.frame.actions != rightActions || !tt.HasText(right[0].User) {
			t.Error("a sibling still mounted in this frame lost its content or layout state")
		}
		if rightRail.transcript != nil || rightRail.c != nil {
			t.Error("the right rail keeps a binding even though it was not built")
		}
	}

	s.Split = true
	showRightRail.Set(false)
	cancelled := 0
	s.finds = map[string]*search{"left": {cancel: func() { cancelled++ }, reveal: func() { cancelled++ }}}
	showLeft.Set(false)
	tt.Frame()
	assertDetached()
	assertRightMounted()
	if cancelled != 2 {
		t.Errorf("unmount canceled %d search requests, want 2", cancelled)
	}

	s.Split = false
	left = []Turn{{ID: "left-new", User: "Reopened transcript", InputOnly: true}}
	leftActions = &still{}
	showLeft.Set(true)
	tt.Frame()
	newList := s.lists["left"]
	if newList == nil || newList == leftList || newList.layout.Key(0) != "left-new" || newList.frame.actions != leftActions ||
		newList.nav == nil || newList.nav == leftRail || newList.nav.transcript != newList || !tt.HasText(left[0].User) || !newList.layout.AtEnd() {
		t.Fatal("a fresh list and rail must bind the reopened conversation at its end")
	}
	assertRightMounted()
	leftList, leftRail, leftLayout, oldKey = newList, newList.nav, &newList.layout, newList.layout.Key

	// The right transcript leaves a pending rail; the loading pane must not
	// mount it as its own rail or keep the left list's previous payload.
	leftSession.Loading = true
	s.NotifySession("left")
	tt.Frame()
	if tt.HasText(left[0].User) || !tt.HasText(i18n.In("en", "chat_history_loading")) {
		t.Fatal("the loading pane must show only its loader, not the previous transcript")
	}
	assertDetached()
	assertRightMounted()
}

func TestTranscriptPrebuildIsBoundedAndPreservesTheme(t *testing.T) {
	s := New()
	turns := make([]Turn, 100)
	for i := range turns {
		id := fmt.Sprintf("Turn %d", i)
		turns[i] = Turn{ID: id, User: id, InputOnly: true}
	}
	seen := make(map[string]bool)
	var outer *ui.Theme
	height := float32(260)
	sess := &Session{RenderTurnResult: func(c *ui.Context, id string) {
		if c.Theme() != outer {
			t.Fatal("list estimate leaked into a message")
		}
		seen[id] = true
		ui.Box().Style(st.Height(height), st.Width(st.Fill))
	}}
	active := "tail"
	mounted := ui.NewSignal(active)
	tt := ui.NewTester(func() {
		c := ui.Current()
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Light)
		outer = ui.Untrack(c.Theme)
		ui.DynamicOn(mounted.Get, func(key string) { View(c, s, key, turns, sess, still{}) })
		if ui.Untrack(c.Theme) != outer {
			t.Fatal("list estimate leaked outside the transcript")
		}
	}, 1024, 760)
	tt.Frame()
	if len(seen) > 10 || !tt.HasText("Turn 99") {
		t.Fatalf("tail built %d distinct rows or failed to paint the end", len(seen))
	}
	clear(seen)
	active = "middle"
	s.List(active).ScrollTo(50, st.Start)
	mounted.Set(active)
	tt.Frame()
	if len(seen) > 14 || !tt.HasText("Turn 50") {
		t.Fatalf("jump built %d distinct rows or failed to paint target", len(seen))
	}
	clear(seen)
	active, height = "short", 1
	mounted.Set(active)
	tt.Frame()
	first, last := s.List(active).Visible()
	if last != 99 || last-first < 4 || !tt.HasText("Turn 99") {
		t.Fatalf("short rows did not fill the viewport: %d..%d", first, last)
	}
}

func TestFinishFramePreservesPixelAnchorAndRailKeys(t *testing.T) {
	s := New()
	sess := &Session{}
	shown := ui.NewSignal(true)
	const anchor = 12
	label := fmt.Sprintf("Message %02d", anchor+1)
	var paints []float32
	sess.RenderTurnResult = func(c *ui.Context, turnID string) {
		if turnID == label {
			ui.Box().Style(st.Height(1), st.Width(st.Fill)).Draw(func(_ *ui.Painter, rect ui.Rect) {
				paints = append(paints, rect.Y)
			})
		}
	}
	turns := make([]Turn, 36)
	for i := range turns {
		id := fmt.Sprintf("Message %02d", i)
		turns[i] = Turn{ID: id, User: id, InputOnly: true, Controls: Controls{ReadOnly: true}}
	}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() {
			ui.Box().Style(st.Height(kit.PanelHeaderHeight))
			ui.Show(shown, func() {
				Docked(c, s, "conversation", turns, sess, still{}, func() { ui.Box().Style(st.Height(40)) })
				Navigation(c, s)
			})
		})
	}, 1100, 440, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.SetLocale("en")
	layout := s.List("conversation")
	layout.ScrollTo(anchor, st.Start)
	tt.Frame()
	yOfLabel := func() float32 {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("the row after the anchor (%q) is not visible", label)
		}
		return r.Y
	}
	alignedY := yOfLabel()
	tt.Scroll(ui.Point{X: 550, Y: 200}, 0, 17)
	tt.Frame()
	first, _ := layout.Visible()
	y := yOfLabel()
	if first != anchor || alignedY-y < 1 || layout.AtEnd() {
		t.Fatalf("expected a partially scrolled first row %d, got row %d at Y %.1f (from %.1f)", anchor, first, y, alignedY)
	}
	key := layout.Key(first)
	if len(paints) == 0 {
		t.Fatal("missing reference position")
	}
	wantPaint := paints[len(paints)-1]

	shown.Set(false)
	tt.Frame()
	old := layout
	if s.lists["conversation"] != nil || s.anchors["conversation"].turn != key {
		t.Fatal("the list must be replaced by a lightweight bookmark")
	}
	full := append([]Turn{
		{ID: "older-1", User: "First older message", InputOnly: true},
		{ID: "older-2", User: "Second older message", InputOnly: true},
	}, turns...)
	sess.Older = len(full) - 8
	turns = full[sess.Older:]
	shown.Set(true)
	tt.Frame()
	if s.anchors["conversation"].turn != key {
		t.Fatal("the newest page discarded the bookmark before its history arrived")
	}
	if tt.HasText(turns[len(turns)-1].User) {
		t.Error("the newest page flashed before the saved turn arrived")
	}
	sess.LoadingOlder = true
	shown.Set(false)
	tt.Frame()
	if s.lists["conversation"] != nil || s.anchors["conversation"].turn != key {
		t.Fatal("closing during history recovery must release the list and keep the bookmark")
	}
	sess.LoadingOlder = false
	turns, sess.Older = full, 0
	paints = nil
	shown.Set(true)
	tt.Frame()
	if len(paints) == 0 {
		t.Fatal("missing restored row")
	}
	for _, pos := range paints {
		if pos < wantPaint-0.5 || pos > wantPaint+0.5 {
			t.Fatalf("restored paint positions %v, want %.1f from first frame", paints, wantPaint)
		}
	}
	layout = s.List("conversation")
	first, _ = layout.Visible()
	if layout == old || first != anchor+2 || layout.Key(first) != key || layout.AtEnd() {
		t.Fatalf("reopening did not keep the same anchored row: row %d key %v, want row %d key %v", first, layout.Key(first), anchor+2, key)
	}
	if diff := yOfLabel() - y; diff < -0.5 || diff > 0.5 {
		t.Errorf("reopening kept the row but moved its pixel position by %.1f DIPs", diff)
	}

	rail, ok := tt.AccessByRole(ui.RoleSlider, i18n.In("en", "chat_navigation"))
	if !ok {
		t.Fatal("the navigation rail did not return")
	}
	r := rail.Bounds
	tt.ClickAt(ui.Point{X: r.X + trackPad + tickInset + 2, Y: r.Y + tickY(r.H, len(turns), first) + tickHeight/2})
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	if first, _ := layout.Visible(); first != 0 || !tt.HasText(turns[0].User) {
		t.Errorf("Home on the rail should build and show the prepended first row, got row %d", first)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	if _, last := layout.Visible(); last != len(turns)-1 || !tt.HasText(turns[len(turns)-1].User) {
		t.Errorf("End on the rail should build and show the last row, got row %d", last)
	}
}

func TestTranscriptBookmarksAreBounded(t *testing.T) {
	s := New()
	for i := range transcriptBookmarks + 1 {
		s.rememberTranscript(fmt.Sprint(i), transcriptAnchor{turn: "turn"})
	}
	if len(s.anchors) != transcriptBookmarks || s.anchors["0"].turn != "" || s.anchors["1"].turn != "turn" {
		t.Fatal("bookmarks must keep the newest positions within their limit")
	}
}

func TestHasTranscriptAnchorReportsSavedPositionWithoutConsumingIt(t *testing.T) {
	s := New()
	if s.HasTranscriptAnchor("session") {
		t.Fatal("a session never left away from its end has no saved position")
	}
	s.rememberTranscript("session", transcriptAnchor{turn: "turn"})
	if !s.HasTranscriptAnchor("session") || !s.HasTranscriptAnchor("session") || s.anchors["session"].turn != "turn" {
		t.Fatal("reading the bookmark must report it and keep it for the next mount")
	}
	if s.HasTranscriptAnchor("other") {
		t.Fatal("another session's bookmark was reported")
	}
	s.List("session")
	if s.HasTranscriptAnchor("session") {
		t.Fatal("an explicit scroll request replaces the saved position")
	}
}

func TestFailedHistoryLoadDiscardsPendingTranscriptBookmark(t *testing.T) {
	s := New()
	sess := &Session{Older: 12}
	l := &transcriptList{frame: transcriptFrame{id: "session", turns: []Turn{{ID: "latest"}}, session: sess}}
	s.rememberTranscript("session", transcriptAnchor{turn: "older"})
	s.restoreTranscript(l)
	if s.anchors["session"].turn != "older" {
		t.Fatal("the bookmark should survive while earlier history can be loaded")
	}
	sess.OlderFailed = true
	s.restoreTranscript(l)
	if _, pending := s.anchors["session"]; pending {
		t.Fatal("a failed history load left a stale bookmark")
	}
}

func TestSplitTranscriptImagesUseTheirOwningSession(t *testing.T) {
	s := New()
	reads := map[string]int{}
	makeSession := func(owner string) *Session {
		return &Session{ResolveImage: func(session string, image Image) Image {
			if session != owner || image.ID != "same-image" {
				t.Fatalf("%s resolver received %s/%s", owner, session, image.ID)
			}
			reads[owner]++
			return image
		}}
	}
	left, right := makeSession("parent"), makeSession("child")
	turns := []Turn{{ID: "turn", InputOnly: true, User: "image", Images: []Image{{ID: "same-image", Name: "source.png"}}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(st.Size(st.Fill)).Children(func() {
			ui.Column().Key("left").Style(st.Grow(1), st.Height(st.Fill)).Children(func() { View(c, s, "parent", turns, left, &still{}) })
			ui.Column().Key("right").Style(st.Grow(1), st.Height(st.Fill)).Children(func() { View(c, s, "child", turns, right, &still{}) })
		})
	}, 1200, 600)
	tt.Frame()
	if reads["parent"] == 0 || reads["child"] == 0 {
		t.Fatalf("resolved images = %v", reads)
	}
}

func TestConcurrentPanesShowingSameSessionDoNotCollideListState(t *testing.T) {
	s := New()
	turns := []Turn{{ID: "turn-1", User: "Shared session turn", InputOnly: true}}
	sess := &Session{}
	showSecondary := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		c := ui.Current()
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(st.Size(st.Fill)).Children(func() {
			ui.Column().Key("main").Style(st.Grow(1), st.Height(st.Fill)).Children(func() {
				Docked(c, s, "same-session", turns, sess, &still{}, func() { ui.Box().Style(st.Height(32)) })
			})
			ui.Show(showSecondary, func() {
				ui.Column().Key("panel").Style(st.Width(360), st.Height(st.Fill)).Children(func() {
					DockedSlot(c, s, "docked/panel/same-session", "same-session", turns, sess, &still{}, func() { ui.Box().Style(st.Height(32)) })
				})
			})
		})
	}, 1200, 500)
	tt.SetLocale("en")
	tt.Frame()
	if len(s.lists) != 2 {
		t.Fatalf("expected 2 distinct list slots for concurrent panes of same session, got %d", len(s.lists))
	}
	primary := s.lists["same-session"]
	if primary == nil {
		t.Fatal("missing primary list slot")
	}
	s.SetToolCard("same-session", "call-1", func(*ui.Context) {})
	showSecondary.Set(false)
	tt.Frame()
	if len(s.lists) != 1 || s.lists["same-session"] != primary {
		t.Fatalf("closing secondary pane must preserve primary list slot, got %d lists", len(s.lists))
	}
	if s.toolCards["same-session"]["call-1"] == nil {
		t.Fatal("closing secondary pane must not wipe session-level tool cards while primary is mounted")
	}
}

type slotActions struct {
	still
	edited string
}

func (a *slotActions) Edit(turn string) { a.edited = turn }

type feedActions struct {
	slotActions
	generation uint64
}

func (a *feedActions) TranscriptGeneration() uint64 { return a.generation }

func TestCompletedTextRetainsOnlyUnchangedRows(t *testing.T) {
	const id = "feed"
	s, sess := New(), &Session{}
	a := &feedActions{generation: 1}
	turns := []Turn{{ID: "turn", User: "question", Reply: Reply{Blocks: []Block{{Text: "first answer"}}}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		View(c, s, id, turns, sess, a)
	}, 720, 520)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	refresh := func(changed bool) {
		t.Helper()
		before := len(tt.Remakes())
		s.UpdateSession(id, turns, sess, a)
		tt.Frame()
		remade := false
		for _, r := range tt.Remakes()[before:] {
			if strings.Contains(r.At, "transcript_list.go:") && r.Remade() {
				remade = true
			}
		}
		if remade != changed {
			t.Fatalf("row rebuilt=%v, want %v: %v", remade, changed, tt.Remakes()[before:])
		}
	}
	for range 8 {
		refresh(false)
	}
	turns[0].Reply.Blocks[0].Text = "other answer"
	refresh(true)
	if !tt.HasText("other answer") || tt.HasText("first answer") {
		t.Fatal("same-length reply edit lost")
	}
	for _, disabled := range []bool{true, false} {
		turns[0].Controls.NoEdit = disabled
		refresh(false)
		if b, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "message_edit")); !ok || b.Disabled != disabled {
			t.Fatalf("Edit did not follow controls: found %v disabled %v", ok, b.Disabled)
		}
	}
	sess.Connection = Offline
	refresh(false)
	if !tt.HasText(i18n.In("en", "plugins_view_offline")) {
		t.Fatal("offline banner missing")
	}
	sess.Connection = Connected
	refresh(false)
	if tt.HasText(i18n.In("en", "plugins_view_offline")) {
		t.Fatal("offline banner survived reconnect")
	}
	a.generation++
	refresh(true)
	reading := false
	s.ReaderActive = func(string) bool { return reading }
	refresh(false)
	reading = true
	refresh(false)
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "reader_stop")); !ok {
		t.Fatal("reader action did not follow playback")
	}
	refresh(false)
	old := a
	a = &feedActions{generation: old.generation}
	refresh(true)
	buttons := rowButtons(tt, i18n.In("en", "message_edit"))
	if len(buttons) == 0 {
		t.Fatal("missing edit button")
	}
	tt.ClickAt(buttons[0].Bounds.Center())
	if old.edited != "" || a.edited != "turn" {
		t.Fatal("retained the previous action target")
	}
	s.OpenSearch(id)
	tt.Frame()
	refresh(false)
}

type dockedFeedActions struct {
	feedActions
	catalog uint64
}

func (a *dockedFeedActions) DockedTextGeneration() (uint64, uint64) {
	return a.generation, a.catalog
}

func TestDockedCompletedTextRefresh(t *testing.T) {
	const id, slot = "feed", "embedded/feed"
	s := New()
	a := &dockedFeedActions{feedActions: feedActions{generation: 1}}
	sess := Session{DefaultSpeaker: "Sender", HideTurnMenus: true, HideTurnChanges: true}
	turns := []Turn{{ID: "turn", Reply: Reply{Blocks: []Block{{Label: "Sender", Text: "See [report](app://42) for details."}}}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		DockedSlot(c, s, slot, id, turns, &sess, a, nil)
	}, 720, 520)
	defer tt.Close()
	tt.Frame()
	refresh := func(changed bool) {
		t.Helper()
		before := len(tt.Remakes())
		copy := sess
		s.UpdateSlot(slot, id, turns, &copy, a)
		tt.Frame()
		remade := false
		for _, r := range tt.Remakes()[before:] {
			if strings.Contains(r.At, "transcript_list.go:") && r.Remade() {
				remade = true
			}
		}
		if remade != changed {
			t.Fatalf("docked row rebuilt=%v, want %v: %v", remade, changed, tt.Remakes()[before:])
		}
	}
	var opened string
	sess.OpenTurnLink = func(_ *ui.Context, _, _, dest string) bool { opened = dest; return true }
	for range 8 {
		refresh(false)
	}
	link, ok := tt.AccessByRole(ui.RoleLink, "report")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(link.Bounds.Center())
	if opened != "app://42" {
		t.Fatalf("retained link did not use the latest session: %q", opened)
	}
	a.catalog++
	refresh(true)
	turns[0].Reply.Blocks[0].Label = "Other"
	refresh(true)
	if !tt.HasText("Other") {
		t.Fatal("speaker did not change")
	}
	turns[0].Reply.Blocks[0].Text = "See [report](app://43) for details."
	refresh(true)
	refresh(false)
	turns[0].Reply.Blocks[0].Text = "[report](app://43) is ready.\n\n| Metric | Limit |\n| --- | --- |\n| Latency | < 2s |"
	refresh(true)
	refresh(false)
	for _, embed := range []string{"[document](file:///report)", "![image](file:///image)", "```card\n{}\n```"} {
		turns[0].Reply.Blocks[0].Text = embed
		refresh(true)
		refresh(true)
	}
	turns[0].Reply.Blocks[0].Text = "Complete"
	refresh(true)
	refresh(false)
	sess.ReplyFooter = func(*ui.Context, string, bool) { ui.Text("Custom footer") }
	refresh(true)
	refresh(true)
}

func TestUpdateSlotIsolatesSameSessionProjections(t *testing.T) {
	const id, panel = "shared", "docked/panel/shared"
	s := New()
	var builds [2]int
	projection := func(i int, label string) ([]Turn, *Session) {
		turns := make([]Turn, 36)
		for j := range turns {
			turns[j] = Turn{ID: fmt.Sprint(j), User: fmt.Sprintf("%s message %d", label, j), InputOnly: true}
		}
		return turns, &Session{RenderTurnResult: func(_ *ui.Context, turn string) {
			builds[i]++
			ui.Text(label + " result " + turn)
		}}
	}
	mainTurns, mainSession := projection(0, "primary")
	panelTurns, panelSession := projection(1, "secondary")
	mainActions, panelActions := &slotActions{}, &slotActions{}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(st.Size(st.Fill)).Children(func() {
			ui.Column().Style(st.Width(600), st.Height(st.Fill)).Children(func() {
				Docked(c, s, id, mainTurns, mainSession, mainActions, nil)
			})
			ui.Column().Style(st.Width(600), st.Height(st.Fill)).Children(func() {
				DockedSlot(c, s, panel, id, panelTurns, panelSession, panelActions, nil)
			})
		})
	}, 1200, 480, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	left, right := s.lists[id], s.lists[panel]
	left.layout.ScrollTo(5, st.Start)
	right.layout.ScrollTo(19, st.Start)
	tt.Frame()
	tt.Frame()
	check := func(main, dock string) {
		t.Helper()
		if left != s.lists[id] || right != s.lists[panel] || left.frame.actions != mainActions || right.frame.actions != panelActions || left.frame.session != mainSession || right.frame.session != panelSession {
			t.Fatal("update replaced a list or crossed slot bindings")
		}
		first, _ := left.layout.Visible()
		other, _ := right.layout.Visible()
		if first != 5 || other != 19 || !tt.HasText(main+" message 5") || !tt.HasText(main+" result 5") || !tt.HasText(dock+" message 19") || !tt.HasText(dock+" result 19") {
			t.Fatalf("wrong slot positions %d/%d or projections: %q", first, other, tt.Texts())
		}
		mainActions.edited, panelActions.edited = "", ""
		for _, button := range rowButtons(tt, i18n.In("en", "message_edit")) {
			if button.Bounds.X < 600 && mainActions.edited == "" || button.Bounds.X >= 600 && panelActions.edited == "" {
				tt.ClickAt(button.Bounds.Center())
			}
		}
		if mainActions.edited != "5" || panelActions.edited != "19" {
			t.Fatalf("wrong Edit callbacks: primary=%q panel=%q", mainActions.edited, panelActions.edited)
		}
	}
	check("primary", "secondary")
	before := builds
	mainTurns, mainSession = projection(0, "changed main")
	mainActions = &slotActions{}
	s.UpdateSession(id, mainTurns, mainSession, mainActions)
	tt.Frame()
	check("changed main", "secondary")
	if builds[1] != before[1] {
		t.Fatal("ordinary update rebuilt the panel")
	}
	before = builds
	panelTurns, panelSession = projection(1, "changed panel")
	panelActions = &slotActions{}
	s.UpdateSlot(panel, id, panelTurns, panelSession, panelActions)
	tt.Frame()
	check("changed main", "changed panel")
	if builds[0] != before[0] {
		t.Fatal("panel update rebuilt the ordinary slot")
	}
	before = builds
	s.UpdateSlot(panel, "previous", nil, nil, nil)
	s.UpdateSlot("closed", id, nil, nil, nil)
	tt.Frame()
	check("changed main", "changed panel")
	if builds != before {
		t.Fatal("late update reached another projection")
	}
	s.NotifySession(id)
	tt.Frame()
	check("changed main", "changed panel")
	if builds[0] <= before[0] || builds[1] <= before[1] {
		t.Fatal("shared notification did not reach both slots")
	}
}

func TestDockedSlotReplyLinkClicksDeliverCanonicalSession(t *testing.T) {
	s := New()
	var turnCalls [][3]string
	var openCalls [][2]string
	s.OpenLink = func(_ *ui.Context, session, link string) bool {
		openCalls = append(openCalls, [2]string{session, link})
		return true
	}
	sess := &Session{
		OpenTurnLink: func(_ *ui.Context, session, turn, link string) bool {
			turnCalls = append(turnCalls, [3]string{session, turn, link})
			return true
		},
	}
	turns := []Turn{{
		ID:   "turn-1",
		User: "review aula",
		Reply: Reply{
			Status: Completed,
			Blocks: []Block{{
				Kind:       TextBlock,
				SourceTurn: "turn-1",
				Text:       "Assigned [Dev Squad](sample-contact://team:squad-1) to [Task #T-16](sample-work://16).",
			}},
		},
	}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Light)
		DockedSlot(c, s, "docked/0x1/sess-1", "sess-1", turns, sess, &still{}, func() { ui.Box().Style(st.Height(24)) })
	}, 900, 480)
	tt.SetLocale("en")
	tt.Frame()
	if err := tt.Click("Dev Squad"); err != nil {
		t.Fatalf("click bot link: %v", err)
	}
	if err := tt.Click("Task #T-16"); err != nil {
		t.Fatalf("click task link: %v", err)
	}
	if len(turnCalls) != 2 {
		t.Fatalf("OpenTurnLink calls = %+v, want 2", turnCalls)
	}
	if turnCalls[0] != [3]string{"sess-1", "turn-1", "sample-contact://team:squad-1"} {
		t.Fatalf("first link call = %+v", turnCalls[0])
	}
	if turnCalls[1] != [3]string{"sess-1", "turn-1", "sample-work://16"} {
		t.Fatalf("second link call = %+v", turnCalls[1])
	}

	// Verify fallback to State.OpenLink when OpenTurnLink is nil.
	sess.OpenTurnLink = nil
	tt.Frame()
	if err := tt.Click("Task #T-16"); err != nil {
		t.Fatalf("click task link without OpenTurnLink: %v", err)
	}
	if len(openCalls) != 1 || openCalls[0] != [2]string{"sess-1", "sample-work://16"} {
		t.Fatalf("OpenLink calls = %+v, want single canonical session call", openCalls)
	}
}

type olderRecorder struct {
	still
	older int
}

func (r *olderRecorder) LoadOlder() { r.older++ }

func TestSwitchPaintsTailWhileFillingHistory(t *testing.T) {
	for _, slot := range []string{"chat", "docked/panel/chat"} {
		t.Run(slot, func(t *testing.T) { checkSwitchPaintsTailWhileFillingHistory(t, slot) })
	}
}

func checkSwitchPaintsTailWhileFillingHistory(t *testing.T, slot string) {
	s, rec := New(), &olderRecorder{}
	if slot != "chat" {
		s.rememberTranscript("chat", transcriptAnchor{turn: "middle"})
	}
	var painted []float32
	sess := &Session{Older: 20, FillOnOpen: true, LoadingOlder: true, RenderTurnResult: func(c *ui.Context, id string) {
		if id == "latest" {
			ui.Box().Style(st.Height(20), st.Width(st.Fill)).Draw(func(_ *ui.Painter, r ui.Rect) { painted = append(painted, r.Y) })
		}
	}}
	turns := []Turn{{ID: "latest", User: "Last command", InputOnly: true}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(st.Size(st.Fill)).Children(func() {
			DockedSlot(c, s, slot, "chat", turns, sess, rec, func() { ui.Box().Style(st.Height(140)) })
		})
	}, 1240, 1080)
	tt.Frame()
	if len(painted) == 0 || rec.older != 0 {
		t.Fatalf("first frame hid the tail or requested twice: y=%v reads=%d", painted, rec.older)
	}
	painted = nil
	turns = append([]Turn{{ID: "middle", User: "Previous command", InputOnly: true}}, turns...)
	sess.LoadingOlder = false
	s.UpdateSlot(slot, "chat", turns, sess, rec)
	tt.Frame()
	tt.Frame()
	tt.Frame() // Do not request again before the loading notification arrives.
	if len(painted) == 0 || rec.older != 1 {
		t.Fatalf("short page lost the tail or requested incorrectly: y=%v reads=%d", painted, rec.older)
	}
	sess.LoadingOlder = true
	s.UpdateSlot(slot, "chat", turns, sess, rec)
	tt.Frame()
	painted = nil
	for i := range 16 {
		turns = append([]Turn{{ID: fmt.Sprint(i), User: "Earlier context", InputOnly: true}}, turns...)
	}
	sess.LoadingOlder = false
	s.UpdateSlot(slot, "chat", turns, sess, rec)
	tt.Frame()
	tt.Frame()
	if slot != "chat" && !s.HasTranscriptAnchor("chat") {
		t.Fatal("embedded conversation consumed the main pane's bookmark")
	}
	if len(painted) == 0 || !s.lists[slot].layout.AtEnd() || rec.older != 1 {
		t.Fatal("filled transcript did not open at the end")
	}
	for _, y := range painted {
		if y != painted[len(painted)-1] || y < 800 || y >= 940 {
			t.Fatalf("last command moved after filling the viewport: %v", painted)
		}
	}
}

func TestSwitchKeepsShortHistoryVisible(t *testing.T) {
	for _, reason := range []string{"start", "failure", "stalled", "filled"} {
		t.Run(reason, func(t *testing.T) {
			s, rec := New(), &olderRecorder{}
			sess := &Session{Older: 20, FillOnOpen: true, LoadingOlder: true}
			turns := []Turn{{ID: "last", User: "Last command", InputOnly: true}}
			painted := false
			sess.RenderTurnResult = func(c *ui.Context, _ string) {
				ui.Box().Style(st.Height(8), st.Width(st.Fill)).Draw(func(_ *ui.Painter, _ ui.Rect) { painted = true })
			}
			tt := ui.NewTester(func() {
				c := ui.Current()
				defer s.FinishFrame()
				theme.Apply(c, "", theme.Dark)
				View(c, s, "chat", turns, sess, rec)
			}, 900, 600)
			tt.Frame()
			if !painted || rec.older != 0 {
				t.Fatal("first frame did not show the partial history while paging")
			}
			painted = false
			switch reason {
			case "start":
				sess.LoadingOlder, sess.Older = false, 0
			case "failure":
				sess.LoadingOlder, sess.OlderFailed = false, true
			case "stalled":
				tt.Advance(180 * time.Millisecond)
			case "filled":
				sess.LoadingOlder = false
				turns[0].InputOnly = false
				turns[0].Reply = Reply{Status: Completed, Blocks: []Block{{Kind: TextBlock, Text: strings.Repeat("Earlier message\n\n", 45) + "Last command"}}}
			}
			s.NotifySession("chat")
			tt.Frame()
			tt.Frame() // Settling after a failure must not count as scrolling back to the marker.
			if !painted || rec.older != 0 {
				t.Fatalf("did not reveal available history cleanly: painted=%v reads=%d", painted, rec.older)
			}
		})
	}
}

func TestDockedSlotOlderMarkerTriggersLoadOlder(t *testing.T) {
	s := New()
	rec := &olderRecorder{}
	sess := &Session{Older: 5}
	turns := []Turn{{ID: "turn-1", User: "Latest turn", InputOnly: true}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Light)
		DockedSlot(c, s, "docked/panel/sess-1", "sess-1", turns, sess, rec, func() { ui.Box().Style(st.Height(24)) })
	}, 420, 500)
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	if rec.older == 0 {
		t.Fatalf("expected LoadOlder to fire for visible older marker in DockedSlot, got %d", rec.older)
	}
}

// The native list, scroll binding and marker must be released, not just
// hidden, when the slot changes. Only the current slot stays mounted.
func TestTranscriptBindingsBoundedAcrossSessions(t *testing.T) {
	s := New()
	id := ui.NewSignal("first")
	turns := []Turn{{ID: "turn", User: "Read history", InputOnly: true}}
	sess := &Session{Older: 1, OlderFailed: true}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.DynamicOn(id.Get, func(key string) { View(c, s, key, turns, sess, &still{}) })
	}, 600, 400)
	defer tt.Close()
	for i := range 64 {
		old := s.lists[id.Peek()]
		list, marker := old.layout.list, old.olderMarker
		id.Set(fmt.Sprint("session-", i))
		tt.Frame()
		l := s.lists[id.Peek()]
		if l == nil || l.layout.list == nil || !l.layout.list.Valid() || l.scroll == nil || !l.olderMarker.Valid() {
			t.Fatal("incomplete mounted transcript")
		}
		if list.Valid() || marker.Valid() || old.scroll != nil || len(s.lists) != 1 || len(s.mounts) != 1 {
			t.Fatalf("retained old bindings at switch %d", i)
		}
	}
}

func TestReplacedTableKeepsBottomAnchoredHistoryStable(t *testing.T) {
	const body = "Before the table\n\n| Part | Requirements |\n| --- | --- |\n| Body | The shoulder and jacket measurements must match the original example. |\n| Fit | Keep the existing pattern and colours exactly as they are. |\n\nAfter the table"
	turns := transcriptHistory(24)
	turns[23] = reviewTurn()
	turns[23].Reply.Blocks[2].Text = body
	state, session := New(), &Session{}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		View(c, state, "chat", turns, session, still{})
	}, 1120, 800, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	table, ok := tt.AccessByRole(ui.RoleTable, "")
	before, found := tt.Find("Before the table")
	if !ok || !found || table.Bounds.W < 600 {
		t.Fatalf("missing full-width table: %v, %v", table.Bounds, tt.Texts())
	}
	for range 4 {
		state.NotifySession("chat")
		tt.Frame()
		now, ok := tt.AccessByRole(ui.RoleTable, "")
		line, found := tt.Find("Before the table")
		if !found || !ok || now.Bounds != table.Bounds || line != before {
			t.Fatalf("first frame after remount: table %v -> %v, preceding text %v -> %v", table.Bounds, now.Bounds, before, line)
		}
		tt.Frame()
	}
}
