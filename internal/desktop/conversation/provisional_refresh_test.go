package conversation

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOpeningHistoryRetainsPlainRowsWithoutFeedVersions(t *testing.T) {
	for _, tc := range []struct {
		name       string
		connection Connection
		feed       Actions
	}{
		{"opening", Connected, &movingFeed{}},
		{"offline", Offline, &movingFeed{}},
		{"unversioned", Connected, still{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, session := New(), &Session{Connection: tc.connection}
			turns := []Turn{reviewTurn()}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				View(c, s, "chat", turns, session, tc.feed)
			}, 1080, 800, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			update := func() { s.UpdateSession("chat", turns, session, tc.feed) }
			for range 6 {
				turns[0].Reply.Blocks = slices.Clone(turns[0].Reply.Blocks)
				checkRowRefresh(t, tt, false, update)
				checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
			}
			turns[0].Reply.Blocks[1].Text = "Changed report"
			checkRowRefresh(t, tt, true, update)
			if !tt.HasText("Changed report") || tt.HasText("Initial report") {
				t.Fatalf("stale provisional text: %q", tt.Texts())
			}
			turns[0].Reply.Blocks[1].Text = "[report](report.html)"
			checkRowRefresh(t, tt, true, update)
			// Plain links use the slot's current click handler. They do not
			// require rebuilding an unrelated table on each notification.
			for range 6 {
				checkRowRefresh(t, tt, false, update)
				checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
			}
			link, ok := tt.AccessByRole(ui.RoleLink, "report")
			if !ok {
				t.Fatal("missing report link")
			}
			var dest string
			next := *session
			next.OpenTurnLink = func(_ *ui.Context, _, _, path string) bool { dest = path; return true }
			session = &next
			checkRowRefresh(t, tt, false, update)
			tt.ClickAt(link.Bounds.Center())
			tt.Frame()
			if dest != "report.html" {
				t.Fatalf("stale handler: %q", dest)
			}
			if a, ok := tc.feed.(*movingFeed); ok {
				a.generation, a.revision = 1, 1
				checkRowRefresh(t, tt, false, update)
				session.Embed = func(_, _, _, _ string, _ bool) (Embed, bool) { return Embed{}, false }
				a.revision++
				checkRowRefresh(t, tt, true, update)
				checkRowRefresh(t, tt, false, update)
			}
		})
	}
}

type previewFeed struct {
	movingFeed
	preview uint64
}

func (a *previewFeed) TranscriptPreviewRevision() uint64 { return a.preview }

func TestPreviewResourceBindingsBeforeLiveFeed(t *testing.T) {
	s, session, feed := New(), &Session{}, &previewFeed{preview: 1}
	turns := []Turn{reviewTurn()}
	turns[0].Reply.Blocks[1].Text = "[report](report.html)"
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, feed)
	}, 1080, 800, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	update := func() { s.UpdateSession("chat", turns, session, feed) }
	notify := func() { s.NotifySession("chat") }
	checkRowRefresh(t, tt, false, update)
	checkRowRefresh(t, tt, false, notify)
	turns[0].Reply.Blocks[1].Text = "[updated](updated.html)"
	checkRowRefresh(t, tt, true, notify)
	feed.preview++
	checkRowRefresh(t, tt, true, update)
	feed = &previewFeed{preview: feed.preview}
	checkRowRefresh(t, tt, true, update)
	// A live revision can have the same number as the last preview.
	feed.generation, feed.revision, feed.preview = 1, feed.preview, 0
	checkRowRefresh(t, tt, true, update)
	checkRowRefresh(t, tt, false, notify)
}

func TestDirectHistoryDuringLongStream(t *testing.T) {
	t.Run("session", func(t *testing.T) { directHistoryDuringLongStream(t, &Session{}) })
	t.Run("standalone", func(t *testing.T) { directHistoryDuringLongStream(t, nil) })
}

func directHistoryDuringLongStream(t *testing.T, session *Session) {
	turns := transcriptHistory(2000)
	fail, cited, tail := &turns[len(turns)-3], &turns[len(turns)-2], &turns[len(turns)-1]
	fail.Reply = Reply{Status: Failed, Blocks: []Block{
		{Kind: RetryBlock, Retry: &Retry{Attempt: 2, Limit: 3, Exhausted: true}},
		{Kind: ErrorBlock, Text: "Connection closed"},
	}}
	cited.Reply = Reply{Blocks: []Block{{Kind: SearchBlock, Sources: []Citation{{URI: "https://example.test/"}}},
		{Text: "Prior result"}}, Citations: []Citation{{URI: "https://example.test/", Title: "Source"}}}
	tail.Reply = Reply{Status: Running, Phase: Generating, Blocks: []Block{{Kind: ToolsBlock,
		Calls: []Call{{ID: "check", Label: "Read"}}}, {Text: "Streaming"}}}
	s := New()
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		View(c, s, "chat", turns, session, still{})
	}, 1100, 1400, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Prior result") || !tt.HasText("Connection closed") {
		t.Fatal("both historical rows must be visible")
	}
	notify := func() { s.NotifySession("chat") }
	update := func() { s.UpdateSession("chat", turns, session, still{}) }
	for range 15 {
		tail.Reply.Blocks[1].Text += "!"
		checkRowRefresh(t, tt, false, notify)
		checkRowRefresh(t, tt, false, update)
	}
	fail.Reply.Blocks[0].Retry.Attempt++
	checkRowRefresh(t, tt, true, update)
	cited.Reply.Citations[0].Title = "Corrected source"
	checkRowRefresh(t, tt, true, notify)
	cited.Reply.Blocks[1].Text = "Corrected result"
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Corrected result") {
		t.Fatal("missed an in-place history edit")
	}
	checkRowRefresh(t, tt, false, notify)
}

func TestPendingInputBeforeFirstFeedPublication(t *testing.T) {
	s, session, feed := New(), &Session{}, &movingFeed{}
	turns := []Turn{{ID: "pending", User: "Send this", InputOnly: true, Arriving: true, Delivery: Sending}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, feed)
	}, 960, 600, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	update := func() { s.UpdateSession("chat", turns, session, feed) }
	for range 6 {
		checkRowRefresh(t, tt, false, update)
		checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
	}
	turns[0].User = "Changed draft"
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Changed draft") {
		t.Fatal("draft change missing")
	}
	turns[0].InputOnly, turns[0].Arriving, turns[0].Delivery = false, false, NoDelivery
	turns[0].Reply = Reply{Status: Completed, Blocks: []Block{{Text: "Admitted"}}}
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Admitted") {
		t.Fatal("reply missing after admission")
	}
}

// An opening preview can include both the original task and consumed
// guidance before the feed gets its first generation. Do not replace the
// table on each session notification while the subscription is pending.
func TestOpeningGuidanceKeepsPlainHistoryUntilPublication(t *testing.T) {
	s, session, feed := New(), &Session{ReadOnly: true}, &movingFeed{}
	table := "| Item | Task |\n| --- | --- |\n" + strings.Repeat("| Reviewed | Done |\n", 22)
	turns := []Turn{{ID: "task", User: "Recent message\n\nWhat next?", Segments: []Segment{
		{Inputs: []Input{{ID: "task", User: "Recent message"}}},
		{From: 1, Inputs: []Input{{ID: "guide", User: "What next?"}}},
	}, Reply: Reply{Status: Completed, Blocks: []Block{{Text: "Accepted answer"}, {Text: table}}}}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, feed) }, 920, 1200, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("What next?") || !tt.HasText("Reviewed") {
		t.Fatal(tt.Texts())
	}
	update := func() { s.UpdateSession("chat", turns, session, feed) }
	for range 5 {
		checkRowRefresh(t, tt, false, update)
		checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
	}
	turns[0].Segments[1].Inputs[0].User = "Corrected guidance"
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Corrected guidance") || tt.HasText("What next?") {
		t.Fatal(tt.Texts())
	}
	feed.generation, feed.revision = 1, 1
	checkRowRefresh(t, tt, false, update)
	turns[0].Reply.Blocks[1].Text = "Received latest answer"
	feed.generation++
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("Received latest answer") || tt.HasText("Reviewed") {
		t.Fatal(tt.Texts())
	}
}

func TestOpeningLinksObserveHostBindings(t *testing.T) {
	s, session, feed := New(), &Session{}, &movingFeed{}
	turns := []Turn{reviewTurn()}
	turns[0].Reply.Blocks[1].Text = "[report](report.html)"
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, feed)
	}, 1080, 800, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	update := func() { s.UpdateSession("chat", turns, session, feed) }
	checkRowRefresh(t, tt, false, update)
	var observed string
	for _, key := range []string{"one", "two"} {
		session.Embed = func(_, _, dest, _ string, _ bool) (Embed, bool) { observed = key + dest; return Embed{}, false }
		checkRowRefresh(t, tt, true, update)
		if observed != key+"report.html" {
			t.Fatalf("stale embed owner: %q", observed)
		}
	}
	session.Embed = nil
	checkRowRefresh(t, tt, true, update)
	checkRowRefresh(t, tt, false, update)
	s.SessionLink = func(string) bool { return true }
	checkRowRefresh(t, tt, true, update)
}

func TestOpeningRowsBeforeFirstPublication(t *testing.T) {
	table := "| Item | Result |\n| --- | --- |\n" + strings.Repeat("| Check | Done |\n", 22)
	for _, tc := range []struct {
		name string
		feed Actions
	}{
		{"opening", &movingFeed{}},
		{"offline", &previewFeed{}},
		{"standalone", still{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, row := range []Turn{
				{ID: "compact", Compaction: &Compaction{State: Compacted, Summary: "Notes"}},
				{ID: "input", User: "Follow up", InputOnly: true},
				{ID: "failed", Reply: Reply{Status: Failed, Blocks: []Block{{Text: "Partial reply"}, {Kind: ErrorBlock, Text: "Failed"}}}},
				{ID: "stopped", Reply: Reply{Status: Cancelled, Blocks: []Block{{Text: table}}}},
				{ID: "retry", Reply: Reply{Status: Interrupted, Blocks: []Block{{Kind: RetryBlock, Retry: &Retry{Attempt: 1, Limit: 3, Stopped: true}}, {Text: "Partial reply"}}}},
			} {
				t.Run(row.ID, func(t *testing.T) {
					s, session := New(), &Session{}
					if tc.name != "standalone" {
						// The desktop host installs link resolvers even for rows
						// containing no links or attachments.
						session.Embed = func(_, _, _, _ string, _ bool) (Embed, bool) { return Embed{}, false }
						session.OpenTurnLink = func(*ui.Context, string, string, string) bool { return false }
					}
					if tc.name == "offline" {
						session.Connection = Offline
					}
					turns := []Turn{row, {ID: "tail", User: "Current", Reply: Reply{Status: Running, Blocks: []Block{{Text: "Streaming"}}}}}
					tt := uitest.Fast(func(c *ui.Context) {
						theme.Apply(c, "", theme.Light)
						View(c, s, "chat", turns, session, tc.feed)
					}, 960, 800, "en")
					defer tt.Close()
					defer uitest.CheckSignals(t, tt)
					tt.Frame()
					tt.Frame()
					update := func() { s.UpdateSession("chat", turns, session, tc.feed) }
					for range 5 {
						turns[1].Reply.Blocks[0].Text += "."
						checkRowRefresh(t, tt, false, update)
						checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
					}
					if !tt.HasText("Streaming.....") {
						t.Fatal("stale tail")
					}
					if row.Compaction != nil {
						row.Compaction.State = CompactionFailed
						checkRowRefresh(t, tt, true, update)
					} else {
						if row.InputOnly {
							turns[0].User = "Correction"
						} else {
							blocks := turns[0].Reply.Blocks
							blocks[len(blocks)-1] = Block{Text: "Correction"}
						}
						checkRowRefresh(t, tt, true, update)
						if !tt.HasText("Correction") {
							t.Fatalf("stale content: %q", tt.Texts())
						}
					}
					checkRowRefresh(t, tt, false, update)
					if row.ID == "stopped" {
						// A later edit may make an independent row depend on the
						// resolver. A new owner must then see the same image.
						turns[0].Reply.Blocks[0].Text = "![report](report.png)"
						for _, owner := range []string{"old", "new"} {
							var observed string
							session.Embed = func(_, _, dest, _ string, _ bool) (Embed, bool) {
								observed = owner + dest
								return Embed{}, false
							}
							checkRowRefresh(t, tt, true, update)
							if observed != owner+"report.png" {
								t.Fatalf("stale resolver: %q", observed)
							}
						}
					}
				})
			}
		})
	}
}
