package conversation

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type reviewFeed struct {
	feedActions
	checks       int
	review, undo [2]string
}

func (a *reviewFeed) TranscriptGeneration() uint64 {
	a.checks++
	return a.generation
}

func (a *reviewFeed) Review(turn, path string) { a.review = [2]string{turn, path} }
func (a *reviewFeed) Undo(turn, path string)   { a.undo = [2]string{turn, path} }

func reviewTurn() Turn {
	return Turn{ID: "review", User: "Check changes", Reply: Reply{Status: Completed,
		Blocks: []Block{
			{Kind: ToolsBlock, Calls: []Call{{ID: "inspect", Label: "Inspect sources", Detail: "main.go", Standalone: true, Output: &Output{Text: "ok"}}}},
			{Text: "Initial report"},
			{Text: "| Check | Result | Limit |\n| --- | --- | --- |\n| Build | Passed | < 2s |\n| Test | Passed | < 3s |"},
		},
		Changes: &Changes{Files: []ChangedFile{
			{Path: "one.go", Added: 7}, {Path: "two.go", Removed: 2}, {Path: "three.go", Added: 3}, {Path: "four.go", Added: 4},
		}, Undone: map[string]bool{}},
	}}
}

func checkRowRefresh(t *testing.T, tt *ui.Tester, want bool, update func()) {
	t.Helper()
	before := len(tt.Remakes())
	update()
	tt.Frame()
	remade := false
	for _, rec := range tt.Remakes()[before:] {
		if strings.Contains(rec.At, "transcript_list.go:") && rec.Remade() {
			remade = true
		}
	}
	if remade != want {
		t.Fatalf("row rebuilt=%v, want %v: %v", remade, want, tt.Remakes()[before:])
	}
}

func TestCompletedReviewLongHistory(t *testing.T) {
	for _, n := range []int{1000, 10000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			turns := transcriptHistory(n)
			turns[n-1] = reviewTurn()
			s, a := New(), &reviewFeed{feedActions: feedActions{generation: 7}}
			session := &Session{}
			tt := ui.NewTesterWith(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Light)
				View(c, s, "chat", turns, session, a)
			}, 960, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			defer tt.Close()
			tt.Frame()
			if !tt.HasText("Initial report") || len(rowButtons(tt, "one.go")) == 0 {
				t.Fatalf("missing complex tail: %q", tt.Texts())
			}
			for j := range 4 {
				a.checks = 0
				session = &Session{Usage: &Usage{Tokens: j + 1}}
				checkRowRefresh(t, tt, false, func() { s.UpdateSession("chat", turns, session, a) })
				if a.checks == 0 || a.checks > 32 {
					t.Fatalf("%d turns: checked %d projections on refresh", n, a.checks)
				}
			}
			// Exercise thousands of independent memo checks without making the
			// regression depend on frame timing or repeatedly copying all list keys.
			m := s.lists["chat"].mount
			first := m.completedText(n-1, nil)
			if first == nil {
				t.Fatal("complex tail not eligible")
			}
			for j := range n {
				session.Usage.Tokens = j
				if m.completedText(n-1, first) != first {
					t.Fatalf("unrelated update replaced projection at iteration %d", j)
				}
			}
			turns[n-1].Reply.Blocks[1].Text = "Revised report"
			checkRowRefresh(t, tt, true, func() { s.UpdateSession("chat", turns, session, a) })
			if !tt.HasText("Revised report") || tt.HasText("Initial report") {
				t.Fatal("same-length edit did not reach the mounted answer")
			}
		})
	}
}

func TestCompletedReviewRefreshAndInteraction(t *testing.T) {
	s, session := New(), &Session{}
	a := &reviewFeed{feedActions: feedActions{generation: 1}}
	turns := []Turn{reviewTurn()}
	var ctx *ui.Context
	tt := ui.NewTesterWith(func() {
		ctx = ui.Current()
		theme.Apply(ctx, "", theme.Light)
		kit.SetPreferences(ctx, kit.Preferences{MessageTextSize: 14})
		View(ctx, s, "chat", turns, session, a)
	}, 960, 1050, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	refresh := func(want bool) {
		t.Helper()
		checkRowRefresh(t, tt, want, func() { s.UpdateSession("chat", turns, session, a) })
	}
	click := func(label string) {
		t.Helper()
		buttons := rowButtons(tt, label)
		if len(buttons) == 0 {
			t.Fatalf("missing button %q: %q", label, tt.Texts())
		}
		tt.ClickAt(buttons[0].Bounds.Center())
		tt.Frame()
	}
	r := &turns[0].Reply
	old := r.Changes
	r.Changes = &Changes{Files: slices.Clone(old.Files), Undone: map[string]bool{}}
	refresh(false)
	old.Files[3].Path = "recycled.go"
	click(i18n.In("en", "turn_changes_more", "count", 1))
	click("four.go")
	if a.review != [2]string{"review", "four.go"} {
		t.Fatalf("disclosure retained a recycled file: %v", a.review)
	}
	refresh(false)
	r.Changes.Files[3].Path = "five.go"
	refresh(false)
	click("five.go")
	if a.review[1] != "five.go" {
		t.Fatalf("review targeted %q", a.review[1])
	}
	r.Changes.Files[0].Added++
	refresh(false)
	r.Changes.Undone["five.go"] = true
	refresh(false)
	r.Changes.Undone[""] = true
	refresh(false)
	if b, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "turn_changes_undone")); !ok || !b.Disabled {
		t.Fatal("undo-all state not reflected in the card")
	}
	delete(r.Changes.Undone, "")
	refresh(false)
	before := a
	a = &reviewFeed{feedActions: feedActions{generation: before.generation}}
	refresh(true)
	click(i18n.In("en", "turn_changes_undo"))
	if a.undo != [2]string{"review", ""} || before.undo != [2]string{} {
		t.Fatal("undo retained the old action target")
	}
	r.Blocks[0].Calls[0].Label = "Latest inspection"
	refresh(false)
	click(i18n.In("en", "turn_completed"))
	if len(rowButtons(tt, "Latest inspection")) == 0 {
		t.Fatalf("opening work did not load the current tool: %q", tt.Texts())
	}
	r.Blocks[0].Calls[0].Label = "Changed inspection"
	refresh(true)
	if len(rowButtons(tt, "Changed inspection")) == 0 {
		t.Fatal("expanded tools must not be memoized")
	}
	click(i18n.In("en", "turn_completed"))
	refresh(false)
	a.generation++
	refresh(true)
	refresh(false)
	checkRowRefresh(t, tt, true, func() { kit.SetPreferences(ctx, kit.Preferences{MessageTextSize: 18}) })
	checkRowRefresh(t, tt, true, func() { theme.Apply(ctx, "", theme.Dark) })
	tt.SetLocale("zh-CN")
	tt.Frame()
	if len(rowButtons(tt, i18n.In("zh-CN", "turn_completed"))) == 0 {
		t.Fatal("locale change did not reach retained work header")
	}
	s.OpenSearch("chat")
	tt.Frame()
	refresh(false)
}

func TestCompletedReviewStreamAndSwitch(t *testing.T) {
	s, session := New(), &Session{}
	a := &reviewFeed{feedActions: feedActions{generation: 1}}
	turns := []Turn{reviewTurn(), {ID: "tail", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Streaming"}}}}}
	active := ui.NewSignal("first")
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.DynamicOn(active.Get, func(id string) { View(c, s, id, turns, session, a) })
	}, 960, 1050, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("Initial report") || !tt.HasText("Streaming") {
		t.Fatal("both history and stream must be mounted")
	}
	turns[1].Reply.Blocks[0].Text += " delta"
	checkRowRefresh(t, tt, false, func() { s.UpdateSession("first", turns, session, a) })
	if !tt.HasText("Streaming delta") {
		t.Fatal("stream append lost")
	}
	turns[1].Reply.Status, turns[1].Reply.Phase = Completed, PhaseNone
	checkRowRefresh(t, tt, true, func() { s.UpdateSession("first", turns, session, a) })
	checkRowRefresh(t, tt, false, func() { s.UpdateSession("first", turns, session, a) })
	old := turns
	turns = []Turn{reviewTurn()}
	turns[0].Reply.Blocks[1].Text = "Another session"
	active.Set("second")
	tt.Frame()
	s.UpdateSession("first", old, session, a)
	tt.Frame()
	if s.lists["first"] != nil || !tt.HasText("Another session") || tt.HasText("Initial report") {
		t.Fatal("a reused turn ID or late update crossed transcript owners")
	}
}

func TestCompletedReviewFallbacks(t *testing.T) {
	a := &reviewFeed{feedActions: feedActions{generation: 1}}
	m := &sessionMount{slot: "chat", transcriptFrame: transcriptFrame{id: "chat", state: New(), actions: a, session: &Session{}, turns: []Turn{reviewTurn()}}}
	prev := m.completedText(0, nil)
	if prev == nil {
		t.Fatal("missing initial projection")
	}
	for name, change := range map[string]func(*Turn){
		"streaming": func(t *Turn) { t.Reply.Status = Running },
		"editing":   func(t *Turn) { t.Editing = &Editing{} },
		"image":     func(t *Turn) { t.Reply.Blocks[1] = Block{Kind: ImagesBlock, Images: []Image{{ID: "photo"}}} },
		"terminal":  func(t *Turn) { t.Reply.Blocks[0].Calls[0].Terminal = true },
		"embed":     func(t *Turn) { t.Reply.Blocks[1].Text = "![image](photo.png)" },
		"custom":    func(t *Turn) { t.Reply.Blocks[1].Text = "```card\n{}\n```" },
		"large":     func(t *Turn) { t.Reply.Blocks = make([]Block, maxProjectedItems+1) },
	} {
		m.turns[0] = reviewTurn()
		change(&m.turns[0])
		if m.completedText(0, prev) != nil {
			t.Errorf("%s was retained", name)
		}
	}
	m.turns[0] = reviewTurn()
	m.state.SetReferences("chat", map[string][]Reference{"other": {{}}})
	if m.completedText(0, prev) != prev {
		t.Fatal("unrelated references invalidated the row")
	}
	m.state.SetReferences("chat", map[string][]Reference{"review": {{}}})
	if m.completedText(0, prev) != nil {
		t.Fatal("mutable reference bindings retained")
	}
	m.state.SetReferences("chat", nil)
	a.generation = 0
	if m.completedText(0, prev) != nil {
		t.Fatal("zero generation retained")
	}
}

// The two input bubbles and their completed work disclosures share one
// virtual row when the second input was consumed as guidance.
func TestGuidedReviewKeepsSelectionAcrossDeliveries(t *testing.T) {
	s, session := New(), &Session{}
	a := &resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}
	row := reviewTurn()
	row.User = ""
	row.Segments = []Segment{
		{Inputs: []Input{{ID: row.ID, User: "First request"}}},
		{From: 1, Inputs: []Input{{ID: "second", User: "Second request"}}},
	}
	row.Reply.Blocks = slices.Insert(row.Reply.Blocks, 1, Block{Kind: ToolsBlock, Calls: []Call{{ID: "later", Label: "Later tool", Standalone: true, Detail: "other.go", Output: &Output{Text: "ok"}}}})
	turns := []Turn{row}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		View(c, s, "chat", turns, session, a)
	}, 1080, 1000)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	line, ok := tt.Find("Initial report")
	if !ok || !tt.HasText("Second request") {
		t.Fatalf("missing segmented answer: %q", tt.Texts())
	}
	tt.Press(ui.Point{X: line.X + 1, Y: line.Center().Y}, 0)
	tt.MoveTo(line.Center())
	refresh := func(changed bool) {
		t.Helper()
		checkRowRefresh(t, tt, changed, func() { s.UpdateSession("chat", turns, session, a) })
	}
	for i := range 12 {
		session = &Session{Usage: &Usage{Tokens: i}}
		a.generation++
		turns[0].Segments = slices.Clone(turns[0].Segments)
		turns[0].Reply.Blocks = slices.Clone(turns[0].Reply.Blocks)
		refresh(false)
	}
	end := ui.Point{X: line.X + 88, Y: line.Center().Y}
	tt.MoveTo(end)
	tt.Release(end)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "message_quote")); !ok {
		t.Fatal("selection was lost during deliveries")
	}
	turns[0].Segments[1].Inputs[0].User = "Corrected request"
	refresh(true)
	if !tt.HasText("Corrected request") {
		t.Fatal("guidance edit was lost")
	}
	turns[0].Segments[1].From = 0
	refresh(true)
	turns[0].Segments[1].From = 1
	refresh(true)
	s.setWork("chat", "work-review-segment-1", true)
	tt.Frame()
	turns[0].Reply.Blocks[1].Calls[0].Label = "Changed tool"
	refresh(true)
	if len(rowButtons(tt, "Changed tool")) == 0 {
		t.Fatalf("expanded details retained a stale tool: %q", tt.Texts())
	}
	s.setWork("chat", "work-review-segment-1", false)
	tt.Frame()
	refresh(false)
}

type publishedFeed struct{ resourceFeed }

func (a *publishedFeed) TranscriptPageRevision() uint64 { return 1 }

func TestPublishedCompactionRetainsItsClock(t *testing.T) {
	s, session := New(), &Session{}
	a := &publishedFeed{}
	a.generation, a.revision = 1, 1
	k := &Compaction{State: CompactionRunning}
	turns := []Turn{{ID: "compact", Compaction: k, Reply: Reply{Status: Running}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, a)
	}, 960, 720)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	refresh := func() {
		a.generation++
		s.UpdateSession("chat", turns, session, a)
	}
	for j := 1; j <= 40; j++ {
		k.Elapsed = time.Duration(j) * 50 * time.Millisecond
		turns[0].Reply.Elapsed = k.Elapsed
		checkRowRefresh(t, tt, false, refresh)
	}
	if !tt.HasText(i18n.In("en", "chat_compacting") + " 2s") {
		t.Fatalf("clock was not updated: %q", tt.Texts())
	}
	k.State, k.Cause = CompactionFailed, "Check this cause"
	turns[0].Reply.Status = Failed
	checkRowRefresh(t, tt, true, refresh)
	buttons := rowButtons(tt, i18n.In("en", "chat_compact_failed")+" 2s")
	if len(buttons) == 0 {
		t.Fatalf("missing failure: %q", tt.Texts())
	}
	tt.ClickAt(buttons[0].Bounds.Center())
	tt.Frame()
	checkRowRefresh(t, tt, false, refresh)
	if !tt.HasText(k.Cause) {
		t.Fatal("lost expanded cause")
	}
	turns[0] = Turn{ID: "compact", Reply: Reply{Status: Completed, Blocks: []Block{{Text: "Replacement"}}}}
	checkRowRefresh(t, tt, true, refresh)
	if !tt.HasText("Replacement") {
		t.Fatal("compaction survived replacement")
	}
}

func TestPublishedComplexRowsIgnoreIdleDeliveries(t *testing.T) {
	s, session := New(), &Session{}
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	row := reviewTurn()
	row.Reply.Blocks = append(make([]Block, maxProjectedItems+1), row.Reply.Blocks...)
	turns := []Turn{row}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, a)
	}, 1100, 900)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	update := func() { s.UpdateSession("chat", turns, session, a) }
	for i := range 10 {
		session.Usage = &Usage{Tokens: i}
		checkRowRefresh(t, tt, false, update)
	}
	turns[0].Reply.Changes.Files[0].Path = "changed.go"
	checkRowRefresh(t, tt, false, update)
	if len(rowButtons(tt, "changed.go")) == 0 {
		t.Fatal("new checkpoint missing")
	}
	edit := i18n.In("en", "message_edit")
	if b, ok := tt.AccessByRole(ui.RoleButton, edit); !ok || b.Disabled {
		t.Fatal("missing enabled Edit")
	}
	turns[0].Controls.NoEdit = true
	checkRowRefresh(t, tt, false, update)
	if b, ok := tt.AccessByRole(ui.RoleButton, edit); !ok || !b.Disabled {
		t.Fatal("Edit was not disabled")
	}
	turns[0].Controls.ReadOnly = true
	checkRowRefresh(t, tt, false, update)
	if _, ok := tt.AccessByRole(ui.RoleButton, edit); ok {
		t.Fatal("read-only message kept Edit")
	}
	turns[0].Controls.ReadOnly = false
	checkRowRefresh(t, tt, false, update)
	s.setWork("chat", "work-review", true)
	tt.Frame()
	checkRowRefresh(t, tt, false, update)
	turns[0].Reply.Status = Running
	turns[0].Reply.Phase = Generating
	a.generation++
	checkRowRefresh(t, tt, true, update)
	for i := 1; i <= 5; i++ {
		turns[0].Reply.Elapsed = time.Duration(i) * time.Second
		checkRowRefresh(t, tt, false, update)
		if !tt.HasText(Elapsed(turns[0].Reply.Elapsed)) {
			t.Fatal("clock stopped")
		}
	}
	a.generation++
	turns[0].Reply.Blocks[len(row.Reply.Blocks)-1].Text = "Updated answer"
	checkRowRefresh(t, tt, false, update)
	tt.Advance(time.Second)
	if !tt.HasText("Updated answer") {
		t.Fatalf("lost update: %q", tt.Texts())
	}
}

func TestPublishedSessionStatusLeavesTranscriptMounted(t *testing.T) {
	s, session := New(), &Session{}
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := []Turn{reviewTurn(), {ID: "last", User: "Next", Reply: Reply{Status: Completed, Blocks: []Block{{Text: "Done"}}}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, a)
	}, 1040, 1080)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("en")
	tt.Frame()
	refresh := func() {
		a.generation++
		s.UpdateSession("chat", turns, session, a)
	}
	edit := i18n.In("en", "message_edit")
	for _, status := range []Connection{Offline, Reconnecting, Connected} {
		session.Connection, session.ReadOnly = status, status != Connected
		for i := range turns {
			turns[i].Controls.ReadOnly = session.ReadOnly
		}
		checkRowRefresh(t, tt, false, refresh)
		if tt.HasText(i18n.In("en", "plugins_view_offline")) != (status == Offline) ||
			tt.HasText(i18n.In("en", "chat_reconnecting")) != (status == Reconnecting) {
			t.Fatalf("connection %v: %q", status, tt.Texts())
		}
		if _, shown := tt.AccessByRole(ui.RoleButton, edit); shown == session.ReadOnly {
			t.Fatalf("stale edit action on connection %v", status)
		}
	}
	session.Diagnostic = &Diagnostic{Title: "Observation failed", Fields: [][2]string{{"code", "busy"}}}
	checkRowRefresh(t, tt, false, refresh)
	if !tt.HasText("busy") || !tt.HasText("Observation failed") {
		t.Fatal("diagnostic did not mount")
	}
	session.Diagnostic.Fields[0][1] = "unavailable"
	checkRowRefresh(t, tt, false, refresh)
	if tt.HasText("busy") || !tt.HasText("unavailable") {
		t.Fatal("stale diagnostic after in-place update")
	}
	session.Diagnostic = nil
	checkRowRefresh(t, tt, false, refresh)
	if tt.HasText("Observation failed") {
		t.Fatal("diagnostic survived recovery")
	}
}
