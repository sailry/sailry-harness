package conversation

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type movingFeed struct {
	publishedFeed
	clockRow int
}

func (a *movingFeed) TranscriptPageRevision() uint64 { return a.generation }
func (a *movingFeed) TranscriptClock(row int) (time.Time, time.Time) {
	a.clockRow = row
	return time.Time{}, time.Time{}
}

func TestBoundToolStreamFollowsTurnAcrossHistoryPages(t *testing.T) {
	s, session, a := New(), &Session{}, &movingFeed{}
	a.generation, a.revision = 1, 1
	var blocks []Block
	for i := range 18 {
		blocks = append(blocks, Block{Text: fmt.Sprintf("Step %d", i)}, Block{Kind: ToolsBlock, Calls: []Call{{ID: fmt.Sprint(i), Name: "run_command", Label: "Run"}}})
	}
	turns := []Turn{{ID: "live", User: "Go", Reply: Reply{Status: Running, Phase: ExecutingTool, Blocks: blocks}}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		Docked(c, s, "chat", turns, session, a, func() {})
	}, 1020, 3000, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for i := range 8 {
		if i < 4 {
			turns = append([]Turn{{ID: fmt.Sprintf("history-%d", i), Reply: Reply{Blocks: []Block{{Text: "Older"}}}}}, turns...)
		} else {
			turns = turns[1:]
		}
		r := &turns[len(turns)-1].Reply
		r.Elapsed = time.Duration(i+1) * time.Second
		text := fmt.Sprintf("Update %d", i)
		if i%2 == 0 {
			r.Phase = Generating
			r.Blocks = append(r.Blocks, Block{Text: text})
		} else {
			r.Phase = ExecutingTool
			r.Blocks = append(r.Blocks, Block{Kind: ToolsBlock, Calls: []Call{{ID: "more-" + text, Name: "read_file", Label: text, Running: true}}})
		}
		a.generation++
		checkRowRefresh(t, tt, false, func() { s.UpdateSession("chat", turns, session, a) })
		tt.Advance(time.Second)
		if a.clockRow != len(turns)-1 || !tt.HasText(text) || !tt.HasText(Elapsed(r.Elapsed)) || !tt.HasText("Step 0") {
			t.Fatalf("lost active row after page %d: clock row=%d texts=%q", i, a.clockRow, tt.Texts())
		}
	}
}

func TestBoundToolStreamRefreshesWithoutANewPublication(t *testing.T) {
	for _, mode := range []string{"notify", "opening", "offline", "resources"} {
		t.Run(mode, func(t *testing.T) {
			s, session, a := New(), &Session{}, &movingFeed{}
			status := Running
			if mode == "notify" || mode == "resources" {
				a.generation, a.revision = 1, 1
			}
			if mode == "offline" {
				status = Unsynced
			}
			load := func(version int) func(func(*Output)) func() {
				return func(apply func(*Output)) func() {
					apply(&Output{Text: fmt.Sprintf("Detail %d", version)})
					return nil
				}
			}
			turns := []Turn{{ID: "live", User: "Go", Reply: Reply{Status: status, Phase: AwaitingResponse, Blocks: []Block{
				{Kind: ToolsBlock, Calls: []Call{{ID: "command", Label: "Command", Output: &Output{}, Load: load(0)}}},
				{Text: "Previous answer"},
				{Kind: ToolsBlock, Calls: []Call{{ID: "later", Label: "Starting"}}},
				{Text: "First"},
			}}}}
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 980, 820, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			r := &turns[0].Reply
			update := func() {
				if mode == "notify" {
					s.NotifySession("chat")
				} else {
					s.UpdateSession("chat", turns, session, a)
				}
			}
			for i := 1; i <= 4; i++ {
				if mode == "resources" {
					a.revision++
				}
				if mode != "notify" {
					r.Blocks[0].Calls[0].Load = load(i)
				}
				call := &r.Blocks[2].Calls[0]
				call.Label = fmt.Sprintf("Action %d", i)
				r.Blocks[3].Text = fmt.Sprintf("Result %d", i)
				checkRowRefresh(t, tt, false, update)
				tt.Advance(time.Second)
				if !tt.HasText(call.Label) || !tt.HasText(r.Blocks[3].Text) || !tt.HasText("Previous answer") {
					t.Fatalf("stale content: %q", tt.Texts())
				}
			}
			if mode != "notify" {
				if err := tt.Click("Command"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !tt.HasText("Detail 4") {
					t.Fatalf("retained an obsolete loader: %q", tt.Texts())
				}
			}
			if status == Unsynced {
				label := i18n.In("en", "turn_waiting_controller")
				r.Phase = WaitingController
				checkRowRefresh(t, tt, false, update)
				if tt.HasText(label) {
					t.Fatal("offline snapshot advertised a live phase")
				}
				a.generation, a.revision, r.Status = 1, 1, Running
				checkRowRefresh(t, tt, true, update)
				if !tt.HasText(label) {
					t.Fatalf("live phase missing after reconnect: %q", tt.Texts())
				}
			}
			turns[0].User = "Edited input"
			checkRowRefresh(t, tt, true, update)
			if !tt.HasText("Edited input") {
				t.Fatal("input correction was missed")
			}
		})
	}
}

func TestPagingKeepsInputAndCompactionBesideStreamingTail(t *testing.T) {
	for _, row := range []Turn{
		{ID: "note", InputOnly: true, User: "Input only"},
		{ID: "compact", Compaction: &Compaction{State: Compacted, Summary: "Summary"}},
		{ID: "pending", User: "Sending files", InputOnly: true, Delivery: Sending, Arriving: true},
	} {
		t.Run(row.ID, func(t *testing.T) {
			s, session, a := New(), &Session{}, &movingFeed{}
			a.generation, a.revision = 1, 1
			if row.InputOnly {
				for i := range 12 {
					row.Files = append(row.Files, File{ID: fmt.Sprint(i), Path: fmt.Sprintf("project-%d.go", i)})
				}
			}
			turns := []Turn{row, {ID: "tail", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Writing"}}}}}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				View(c, s, "chat", turns, session, a)
			}, 1060, 2200, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			label := row.User
			if row.Compaction != nil {
				label = i18n.In("en", "chat_compacted")
			}
			for i := range 6 {
				if i < 3 {
					turns = append([]Turn{{ID: fmt.Sprintf("prior-%d", i), User: "Earlier"}}, turns...)
				} else {
					turns = turns[1:]
				}
				line := fmt.Sprintf("Writing %d", i)
				turns[len(turns)-1].Reply.Blocks[0].Text = line
				a.generation++
				checkRowRefresh(t, tt, false, func() { s.UpdateSession("chat", turns, session, a) })
				if !tt.HasText(label) || !tt.HasText(line) {
					t.Fatalf("missing row or stream after move %d: %q", i, tt.Texts())
				}
			}
			want := "Edited after paging"
			if row.Compaction != nil {
				turns[0].Compaction.State = CompactionFailed
				want = i18n.In("en", "chat_compact_failed")
			} else {
				turns[0].User = want
			}
			a.generation++
			s.UpdateSession("chat", turns, session, a)
			tt.Frame()
			if tt.HasText(label) || !tt.HasText(want) {
				t.Fatalf("stale row after paging: %q", tt.Texts())
			}
		})
	}
}

func TestUnversionedStreamKeepsAttachmentsAcrossPageMoves(t *testing.T) {
	s, session, feed := New(), &Session{Older: 3, LoadingOlder: true}, &olderRecorder{}
	tail := Turn{ID: "active", User: "Review files", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Writing"}}}}
	for i := range 12 {
		tail.Files = append(tail.Files, File{ID: fmt.Sprint(i), Path: fmt.Sprintf("report-%d.go", i)})
	}
	turns := []Turn{tail}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, feed)
	}, 1060, 2200, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	update := func() { s.UpdateSession("chat", turns, session, feed) }
	for i := range 6 {
		if i < 3 {
			turns = append([]Turn{{ID: fmt.Sprint(i), User: fmt.Sprintf("Earlier %d", i)}}, turns...)
		} else {
			turns = turns[1:]
		}
		session.Older = 4 - len(turns)
		session.LoadingOlder = i < 2
		tail.Reply.Blocks[0].Text += " more"
		checkRowRefresh(t, tt, false, update)
		if !tt.HasText(tail.Reply.Blocks[0].Text) || tt.HasText("Earlier 0") != (i < 5) {
			t.Fatalf("missing page or tail at %d: %q", i, tt.Texts())
		}
	}
	turns = []Turn{{ID: "left", User: "Previous page"}, tail}
	tail.Reply.Blocks[0].Text += " left"
	checkRowRefresh(t, tt, false, update)
	turns[0] = Turn{ID: "right", User: "Replacement page"}
	tail.Reply.Blocks[0].Text += " right"
	checkRowRefresh(t, tt, false, update)
	if !tt.HasText("Replacement page") || tt.HasText("Previous page") {
		t.Fatal("same-size page was not published")
	}
	tail.Files[0].Path = "corrected.go"
	tail.Reply.Blocks[0].Text += " after"
	checkRowRefresh(t, tt, true, update)
	if !tt.HasText("corrected.go") || tt.HasText("report-0.go") {
		t.Fatalf("stale input: %q", tt.Texts())
	}
}

type historyReader struct {
	movingFeed
	spoken string
}

func (a *historyReader) Read(_ string, text string) { a.spoken = text }

func TestPrependingPicturesKeepsReadersAndUpdatesReadAloud(t *testing.T) {
	s, feed := New(), &historyReader{}
	feed.generation, feed.revision = 1, 1
	mounted, retired := 0, 0
	session := &Session{ResolveImage: func(_ string, im Image) Image {
		if im.ID == "tail" && !im.ThumbnailFactsOnly() {
			mounted++
			ui.OnCleanup(func() { retired++ })
		}
		return im
	}}
	picture := func(id string) Block {
		return Block{Kind: ImagesBlock, Images: []Image{{ID: id, Name: id, Width: 120, Height: 80}}}
	}
	turns := []Turn{{ID: "done", Reply: Reply{Status: Completed, Blocks: []Block{{Text: "End"}, picture("tail")}}}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Dark); View(c, s, "chat", turns, session, feed) }, 1024, 1450, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	loaded, closed := mounted, retired
	if loaded <= closed {
		t.Fatal("tail image did not mount")
	}
	expected := "End"
	for i := range 4 {
		text := fmt.Sprintf("Earlier %d", i)
		expected = text + "\n\n" + expected
		turns[0].Reply.Blocks = append([]Block{{Text: text}, picture(text + ".png")}, turns[0].Reply.Blocks...)
		feed.generation++
		checkRowRefresh(t, tt, false, func() { s.UpdateSession("chat", turns, session, feed) })
		tt.Frame()
		if !tt.HasText(text) || !tt.HasText("End") || mounted != loaded || retired != closed {
			t.Fatalf("page %d lost the suffix: readers %d/%d initially %d/%d, %v", i, mounted, retired, loaded, closed, tt.Texts())
		}
	}
	if err := tt.Click(i18n.In("en", "reader_read")); err != nil {
		t.Fatal(err)
	}
	if feed.spoken != expected {
		t.Fatalf("read %q, want %q", feed.spoken, expected)
	}
	turns[0].Reply.Blocks[len(turns[0].Reply.Blocks)-2].Text = "Corrected"
	feed.generation++
	checkRowRefresh(t, tt, true, func() { s.UpdateSession("chat", turns, session, feed) })
	if !tt.HasText("Corrected") || tt.HasText("End") {
		t.Fatal("changed suffix was retained")
	}
}
