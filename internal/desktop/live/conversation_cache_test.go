package live

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func cacheTestPage(session protocol.SessionID, number byte, text string) protocol.ConversationPage {
	page := protocol.DefaultConversationPage()
	page.Session, page.Revision = session, 7
	turn := protocol.TurnID{number}
	started, finished := int64(number)*1000, int64(number)*1000+500
	page.Runs = []protocol.ConversationRun{{Session: session, Turn: turn, Sequence: uint64(number), Revision: 1, Kind: protocol.ConversationRunKindTask,
		Status: protocol.ConversationStatusCompleted, StartedMs: &started, FinishedMs: &finished}}
	page.Entries = []protocol.ConversationEntry{
		{ID: turn.String() + "/user", Turn: turn, Sequence: uint64(number)*2 - 1, Author: "user", Parts: []protocol.ConversationPart{{Kind: "text", Data: text}}},
		{ID: turn.String() + "/reply", Turn: turn, Sequence: uint64(number) * 2, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Accepted reply"}}},
	}
	return page
}

func cacheTestRuntime(t *testing.T) (*Runtime, *liveWorkspaceBenchmarkTransport, *viewmodel.Conversation, protocol.SessionID) {
	t.Helper()
	id := protocol.SessionID{1}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	session := protocol.DefaultSession()
	session.ID, session.Revision = id, 1
	snapshot.Sessions = []protocol.Session{session}
	accepted := protocol.DefaultConversationSnapshot()
	accepted.Node, accepted.Sequence, accepted.Page = snapshot.Node, 10, cacheTestPage(id, 2, "Latest input")
	before := accepted.Page.Runs[0].Turn
	accepted.Page.NextBefore = &before
	source := &liveWorkspaceBenchmarkTransport{conversationTestTransport: conversationTestTransport{snapshot: snapshot},
		conversations: map[protocol.SessionID]protocol.ConversationSnapshot{id: accepted}}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	cv := &viewmodel.Conversation{ID: id.String(), Node: snapshot.Node.String()}
	r := &Runtime{controller: controller, ctx: t.Context(), conversationEdits: map[string]conversationEdit{},
		composerOutgoing: map[string]*conversationOutgoing{}, App: shell.NewLive(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{cv}, Workspace: &viewmodel.Workspace{}})}
	release, err := controller.WatchConversation(t.Context(), id, func() { r.conversationChanged(id) })
	if err != nil {
		_ = controller.Close()
		t.Fatal(err)
	}
	r.conversationWatches = map[protocol.SessionID]func(){id: release}
	t.Cleanup(func() { release(); _ = controller.Close() })
	synctest.Wait()
	return r, source, cv, id
}

func cacheTestFrame(t *testing.T, r *Runtime, cv *viewmodel.Conversation, id protocol.SessionID) client.ConversationState {
	t.Helper()
	r.beginConversationFrame()
	r.conversationSeen[id] = true
	state, ok := r.conversationState(id)
	if !ok || !state.Connected {
		t.Fatal("fixture conversation was not observed")
	}
	r.projectConversation(cv, id, state, time.Unix(20, 0), "en")
	r.finishConversationFrame()
	return state
}

// A long tool-heavy turn can fill the entry budget while compacting to
// only a few rows. Show that tail immediately and keep the latest plan
// when earlier entries arrive.
func TestConversationFeedSwitchPartialTurnFirstFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		r.conversationWatches[id]()
		synctest.Wait()
		snapshot := source.conversations[id]
		run := snapshot.Page.Runs[0]
		snapshot.Missing = []protocol.TurnID{run.Turn}
		progress := func(text string) protocol.ConversationPart {
			return protocol.ConversationPart{Kind: "tool_call", Data: protocol.ConversationPartToolCallPayload{Name: "update_plan", Summary: &protocol.ToolDetailSummary{Progress: &protocol.ConversationProgress{Steps: []protocol.ConversationProgressStep{{Description: text, State: "in_progress"}}}}}}
		}
		prefix := []protocol.ConversationEntry{snapshot.Page.Entries[0], {ID: "early-plan", Turn: run.Turn, Author: "assistant", Sequence: 4, Parts: []protocol.ConversationPart{
			progress("Earlier plan"), {Kind: "text", Data: "Earlier context"},
		}}}
		snapshot.Page.Entries = snapshot.Page.Entries[1:]
		snapshot.Page.Entries[0].Sequence = 5
		snapshot.Page.Entries[0].Parts = append(snapshot.Page.Entries[0].Parts, progress("Current plan"))
		joined := cacheTestPage(id, 3, "More guidance").Runs[0]
		joined.Joined = &run.Turn
		snapshot.Page.Runs = append(snapshot.Page.Runs, joined)
		source.conversations[id] = snapshot
		reads := 0
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "read_turn" {
				return link.Response{}, false
			}
			reads++
			query, ok := detail[protocol.CommandReadTurnPayload](request.Command.Data)
			if !ok || query.Turn != run.Turn || query.Before == nil || *query.Before != snapshot.Page.Entries[0].Sequence {
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest}}, true
			}
			return link.Response{Output: protocol.Output{Kind: "turn_history", Data: protocol.ConversationTurnHistory{
				Sequence: snapshot.Sequence, Revision: snapshot.Page.Revision, Run: run, Entries: prefix,
				Approvals: []protocol.ConversationApproval{}, Questions: []protocol.ConversationQuestion{}, Children: []protocol.ConversationChild{},
			}}}, true
		}
		for visit := 1; visit <= 2; visit++ {
			r.startConversationFeed(id, "en")
			synctest.Wait()
			first := cacheTestFrame(t, r, cv, id)
			if reads != visit || len(first.Snapshot.Missing) != 1 || len(cv.Turns) != 1 || !cv.Session.LoadingOlder {
				t.Fatalf("visit %d did not publish the pending tail: reads=%d missing=%v", visit, reads, first.Snapshot.Missing)
			}
			resources := r.conversationFeeds[id].resourceRevision
			synctest.Wait()
			merged := cacheTestFrame(t, r, cv, id)
			if resources == 0 || r.conversationFeeds[id].resourceRevision != resources {
				t.Fatalf("partial turn history replaced unrelated resources on visit %d", visit)
			}
			if len(merged.Snapshot.Missing) != 0 || len(cv.Turns) != 1 || cv.Turns[0].User != "Latest input" || cv.Session.LoadingOlder {
				t.Fatalf("visit %d did not merge the prefix: missing=%v", visit, merged.Snapshot.Missing)
			}
			blocks := cv.Turns[0].Reply.Blocks
			if len(blocks) < 2 || blocks[0].Kind != conversation.ProgressBlock || len(blocks[0].Steps) != 1 || blocks[0].Steps[0].Text != "Current plan" || !strings.Contains(blocks[1].Text, "Earlier context") {
				t.Fatalf("prefix merge misplaced the latest plan: %+v", blocks)
			}
			synctest.Wait()
			settled := cacheTestFrame(t, r, cv, id)
			if !settled.SameViewTranscript(merged) || reads != visit {
				t.Fatal("a later frame changed the initial transcript or paged again")
			}
			r.conversationWatches[id]()
			r.beginConversationFrame()
			r.finishConversationFrame()
			synctest.Wait()
		}
	})
}

func TestConversationFeedSlowOpeningHistory(t *testing.T) {
	var turns []conversation.Turn
	var session conversation.Session
	var turnID string
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		r.conversationWatches[id]()
		synctest.Wait()
		snapshot := source.conversations[id]
		snapshot.Missing = []protocol.TurnID{snapshot.Page.Runs[0].Turn}
		snapshot.Page.Entries = snapshot.Page.Entries[1:]
		source.conversations[id] = snapshot
		proceed := make(chan struct{})
		reads := 0
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "read_turn" {
				return link.Response{}, false
			}
			reads++
			<-proceed
			return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable}}, true
		}
		r.startConversationFeed(id, "en")
		defer r.conversationWatches[id]()
		synctest.Wait()
		if len(r.conversationLane) != 0 || r.conversationFeeds[id].latest.Load() == nil || reads != 1 {
			t.Fatal("opening history blocked the first publication or held the shared lane")
		}
		state := cacheTestFrame(t, r, cv, id)
		if !state.LoadingOlder || len(cv.Turns) == 0 || len(cv.Turns[0].Reply.Blocks) == 0 {
			t.Fatal("slow paging hid the available tail")
		}
		// Capture the blocked frame before releasing read_turn. MyGo's raster
		// workers are process-wide and must run outside the synctest bubble.
		turns, session, turnID = slices.Clone(cv.Turns), cv.Session, snapshot.Page.Runs[0].Turn.String()
		synctest.Wait()
		cacheTestFrame(t, r, cv, id)
		close(proceed)
		synctest.Wait()
		if last := cacheTestFrame(t, r, cv, id); last.OlderErr == nil || reads != 1 {
			t.Fatalf("failed initial read was dropped or repeated: reads=%d err=%v", reads, last.OlderErr)
		}
	})
	painted := false
	session.RenderTurnResult = func(c *ui.Context, turn string) {
		if turn == turnID {
			ui.Box().Style(style.Height(8), style.Width(style.Fill)).Draw(func(_ *ui.Painter, _ ui.Rect) { painted = true })
		}
	}
	view := conversation.New()
	tt := uitest.New(func(c *ui.Context) {
		defer view.FinishFrame()
		theme.Apply(c, "", theme.Dark)
		conversation.View(c, view, "chat", turns, &session, referenceViewActions{})
	}, 900, 600, 1, "", ui.TesterOptions{})
	defer tt.Close()
	tt.Frame()
	if !painted {
		t.Fatal("the first frame did not paint the available reply during read_turn")
	}
}

func TestConversationFeedUnmountDuringOpeningHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, _, id := cacheTestRuntime(t)
		r.conversationWatches[id]()
		synctest.Wait()
		snapshot := source.conversations[id]
		snapshot.Missing = []protocol.TurnID{snapshot.Page.Runs[0].Turn}
		snapshot.Page.Entries = snapshot.Page.Entries[1:]
		source.conversations[id] = snapshot
		proceed := make(chan struct{})
		reads := 0
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "read_turn" {
				return link.Response{}, false
			}
			reads++
			<-proceed
			return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable}}, true
		}
		r.startConversationFeed(id, "en")
		synctest.Wait()
		feed := r.conversationFeeds[id]
		r.conversationWatches[id]()
		synctest.Wait()
		close(proceed)
		synctest.Wait()
		if _, ok := r.conversationCache[id]; ok || r.conversationFeeds[id] != nil || reads != 1 {
			t.Fatal("late history response restored a detached feed or repeated the read")
		}
		if p := feed.latest.Load(); p == nil || p.state.OlderErr != nil {
			t.Fatal("late history response replaced the detached tail")
		}
	})
}

func TestConversationFrameCachePagination(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		first := cacheTestFrame(t, r, cv, id)
		retained := &cv.Turns[0]
		facts := r.conversationCache[id].controls
		second := cacheTestFrame(t, r, cv, id)
		if facts == nil || facts != r.conversationCache[id].controls || len(facts.turns) != 1 {
			t.Fatal("unchanged frame lost its control facts")
		}
		if &first.Snapshot.Page.Runs[0] != &second.Snapshot.Page.Runs[0] || retained != &cv.Turns[0] {
			t.Fatal("an unchanged frame recopied or reprojected completed history")
		}
		started, proceed := make(chan struct{}), make(chan struct{})
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "read_conversation" {
				return link.Response{}, false
			}
			close(started)
			<-proceed
			return link.Response{Output: protocol.Output{Kind: "conversation", Data: protocol.ConversationHistory{
				Sequence: first.Snapshot.Sequence, Page: cacheTestPage(id, 1, "Older input"),
			}}}, true
		}
		loaded := make(chan error, 1)
		go func() { loaded <- r.controller.LoadOlderConversation(t.Context(), id) }()
		<-started
		loading := cacheTestFrame(t, r, cv, id)
		if retained != &cv.Turns[0] || !loading.SameViewSnapshot(first) || &loading.Snapshot.Page.Entries[0] != &first.Snapshot.Page.Entries[0] {
			t.Fatal("a pending history read recopied unchanged entries")
		}
		if !loading.LoadingOlder || !cv.Session.LoadingOlder {
			t.Fatal("history loading did not invalidate the presentation")
		}
		close(proceed)
		if err := <-loaded; err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		after := cacheTestFrame(t, r, cv, id)
		if updated := r.conversationCache[id].controls; updated == nil || updated == facts || len(updated.turns) != 2 {
			t.Fatal("pagination retained stale control facts")
		}
		if &after.Snapshot.Page.Entries[2].Parts[0] != &first.Snapshot.Page.Entries[0].Parts[0] {
			t.Fatal("prepending history recopied an existing message body")
		}
		independent, _ := r.controller.Conversation(id)
		if &independent.Snapshot.Page.Entries[2].Parts[0] == &after.Snapshot.Page.Entries[2].Parts[0] {
			t.Fatal("a mutable action read shared presentation data")
		}
		if after.Snapshot.Sequence != first.Snapshot.Sequence || after.Snapshot.Page.Revision != first.Snapshot.Page.Revision ||
			len(cv.Turns) != 2 || cv.Turns[0].User != "Older input" || cv.Session.LoadingOlder {
			t.Fatalf("same-revision pagination stayed stale: %#v", cv)
		}
		r.beginConversationFrame()
		r.finishConversationFrame()
		if len(r.conversationCache) != 0 || len(r.conversationPresentations) != 0 || r.conversationCopies != nil || cv.Turns != nil {
			t.Fatal("leaving the conversation retained its frame caches or view history")
		}
	})
}

func TestConversationViewRefreshReplacesSameLengthHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		first := cacheTestFrame(t, r, cv, id)
		updated := source.conversations[id]
		updated.Page = cacheTestPage(id, 2, "Refreshed input")
		source.conversations[id] = updated
		if err := r.controller.RefreshConversation(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		after := cacheTestFrame(t, r, cv, id)
		if first.Snapshot.Page.Entries[0].Parts[0].Data != "Latest input" || after.Snapshot.Page.Entries[0].Parts[0].Data != "Refreshed input" {
			t.Fatal("views shared entries across authoritative snapshots")
		}
	})
}

func TestConversationFrameCacheDropsToolWaitAfterResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		snapshot := source.conversations[id]
		run := snapshot.Page.Runs[0]
		run.Status, run.FinishedMs = "running", nil
		snapshot.Page.Runs = []protocol.ConversationRun{run}
		snapshot.Page.Entries = []protocol.ConversationEntry{
			snapshot.Page.Entries[0],
			{ID: "request", Turn: run.Turn, Sequence: 4, Author: "assistant", Parts: []protocol.ConversationPart{transcriptTool("read", "read_fixture")}},
			{ID: "result", Turn: run.Turn, Sequence: 5, Author: "tool", Parts: []protocol.ConversationPart{transcriptResult("read", "read_fixture")}},
		}
		check := func(stage string, want bool) {
			t.Helper()
			snapshot.Sequence++
			source.conversations[id] = snapshot
			if err := r.controller.RefreshConversation(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			cacheTestFrame(t, r, cv, id)
			if len(cv.Turns) != 1 || len(cv.Turns[0].Reply.Blocks) == 0 || len(cv.Turns[0].Reply.Blocks[0].Calls) != 1 {
				t.Fatalf("%s: missing projected tool: %+v", stage, cv.Turns)
			}
			call := &cv.Turns[0].Reply.Blocks[0].Calls[0]
			if call.ID != "request/0" || call.Running || call.AwaitingModel != want {
				t.Fatalf("%s: want tool wait=%v without execution, got %+v", stage, want, call)
			}
			cacheTestFrame(t, r, cv, id)
			if reused := &cv.Turns[0].Reply.Blocks[0].Calls[0]; reused != call || reused.AwaitingModel != want {
				t.Fatalf("%s: an unchanged frame rebuilt the call or reused a stale wait", stage)
			}
		}
		check("returned batch", true)
		parts := []protocol.ConversationPart{{Kind: "text", Data: "Partial answer"}}
		snapshot.Drafts = []protocol.ConversationDraft{{ID: "answer", Turn: run.Turn, Author: "assistant", Parts: parts}}
		check("assistant draft", false)
		snapshot.Drafts = nil
		snapshot.Page.Entries = append(snapshot.Page.Entries, protocol.ConversationEntry{ID: "answer", Turn: run.Turn, Sequence: 6, Author: "assistant", Parts: parts})
		check("committed answer", false)
	})
}

func TestConversationFrameReleasesReplacedPresentation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _, detached, id := cacheTestRuntime(t)
		state := cacheTestFrame(t, r, detached, id)
		r.beginConversationFrame()
		detached.Queue = []composer.Queued{{ID: "queued"}}
		detached.Waiting.Approvals = []composer.Approval{{ID: "approval"}}
		detached.Animating = true

		visible := &viewmodel.Conversation{ID: detached.ID, Node: detached.Node}
		r.conversationSeen[id] = true
		r.projectConversation(visible, id, state, time.Unix(20, 0), "en")
		r.finishConversationFrame()
		if detached.Turns != nil || detached.Queue != nil || detached.Waiting.Approvals != nil || detached.Animating {
			t.Fatal("an observation shared with a newer view retained the detached presentation")
		}
		if len(visible.Turns) != 1 || len(r.conversationPresentations) != 1 {
			t.Fatal("releasing the detached view removed its mounted replacement")
		}

		r.beginConversationFrame()
		r.finishConversationFrame()
		if detached.Turns != nil || visible.Turns != nil || len(r.conversationPresentations) != 0 {
			t.Fatal("history survived a frame without a mounted view")
		}
	})
}

func TestConversationFrameCacheKeepsUnchangedSibling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, first, firstID := cacheTestRuntime(t)
		secondID := protocol.SessionID{2}
		second := &viewmodel.Conversation{ID: secondID.String(), Node: first.Node}
		observed := protocol.DefaultConversationSnapshot()
		observed.Node, observed.Sequence, observed.Page = source.snapshot.Node, 10, cacheTestPage(secondID, 3, "Second conversation")
		source.conversations[secondID] = observed
		release, err := r.controller.WatchConversation(t.Context(), secondID, func() { r.conversationChanged(secondID) })
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		r.conversationWatches[secondID] = release
		synctest.Wait()

		frame := func() (client.ConversationState, client.ConversationState) {
			r.beginConversationFrame()
			defer r.finishConversationFrame()
			r.conversationSeen[firstID], r.conversationSeen[secondID] = true, true
			one, firstOK := r.conversationState(firstID)
			two, secondOK := r.conversationState(secondID)
			if !firstOK || !secondOK || !one.Connected || !two.Connected || len(one.Snapshot.Page.Runs) == 0 || len(two.Snapshot.Page.Runs) == 0 {
				t.Fatal("both loaded conversations should be observed")
			}
			r.projectConversation(first, firstID, one, time.Unix(20, 0), "en")
			r.projectConversation(second, secondID, two, time.Unix(20, 0), "en")
			return one, two
		}
		oldFirst, oldSecond := frame()
		firstTurn := &first.Turns[0]
		observed.Sequence++
		observed.Page = cacheTestPage(secondID, 4, "Updated second conversation")
		observed.Page.Revision++
		source.conversations[secondID] = observed
		if err := r.controller.RefreshConversation(t.Context(), secondID); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()

		newFirst, newSecond := frame()
		if &oldFirst.Snapshot.Page.Runs[0] != &newFirst.Snapshot.Page.Runs[0] || firstTurn != &first.Turns[0] {
			t.Fatal("a sibling update recopied or reprojected unchanged history")
		}
		if &oldSecond.Snapshot.Page.Runs[0] == &newSecond.Snapshot.Page.Runs[0] || second.Turns[0].User != "Updated second conversation" {
			t.Fatal("the updated conversation retained stale history")
		}
	})
}

func TestConversationPresentationTransientState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _, cv, id := cacheTestRuntime(t)
		state := cacheTestFrame(t, r, cv, id)
		r.beginConversationFrame()
		apply := func(changed client.ConversationState, language string) {
			r.conversationVersion++
			r.conversationCopies[id] = conversationCopy{state: changed, ok: true, generation: r.conversationVersion}
			r.projectConversation(cv, id, changed, time.Unix(20, 0), language)
		}
		disconnected := state
		disconnected.Connected = false
		disconnected.Err = &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "offline"}
		apply(disconnected, "en")
		if cv.Session.Connection != conversation.Reconnecting {
			t.Fatal("an observation outage retained the connected presentation")
		}
		loading := state
		loading.Loading, loading.LoadingOlder, loading.OlderErr = true, true, errors.New("older page failed")
		apply(loading, "en")
		if !cv.Session.Loading || !cv.Session.LoadingOlder || !cv.Session.OlderFailed {
			t.Fatal("loading and pagination failures did not refresh")
		}
		apply(state, "en")
		cv.Session.Connection = conversation.Offline
		r.projectConversation(cv, id, state, time.Unix(21, 0), "en")
		if cv.Session.Connection != conversation.Connected || cv.Session.Loading || cv.Session.OlderFailed {
			t.Fatal("a recovered Node retained transient diagnostics")
		}
		call := "localized"
		localized := state
		localized.Snapshot.Page.Entries = append([]protocol.ConversationEntry{}, state.Snapshot.Page.Entries...)
		localized.Snapshot.Page.Entries[1].Parts = []protocol.ConversationPart{{Kind: "tool_call", Data: protocol.ConversationPartToolCallPayload{
			ID: &call, Name: "read_file", Summary: &protocol.ToolDetailSummary{Resolved: &protocol.ToolDetailResolved{Label: &protocol.ToolResultLocalText{
				Label: "Read file", Locales: map[string]string{"zh-CN": "Read file in Chinese"},
			}}},
		}}}
		apply(localized, "en")
		if cv.Turns[0].Reply.Blocks[0].Calls[0].Label != "Read file" {
			t.Fatal("the fixture has no localized tool label")
		}
		r.projectConversation(cv, id, localized, time.Unix(21, 0), "zh-CN")
		if cv.Turns[0].Reply.Blocks[0].Calls[0].Label != "Read file in Chinese" {
			t.Fatal("switching locale reused the previous tool projection")
		}
		active := state
		active.Snapshot.Page.Runs = append([]protocol.ConversationRun{}, state.Snapshot.Page.Runs...)
		active.Snapshot.Page.Runs[0].Status, active.Snapshot.Page.Runs[0].FinishedMs = protocol.ConversationStatusRunning, nil
		active.Snapshot.Drafts = []protocol.ConversationDraft{{ID: "draft", Turn: active.Snapshot.Page.Runs[0].Turn, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Streaming reply"}}}}
		apply(active, "en")
		turn := &cv.Turns[0]
		elapsed := turn.Reply.Elapsed
		r.projectConversation(cv, id, active, time.Unix(22, 0), "en")
		if turn != &cv.Turns[0] || turn.Reply.Elapsed != elapsed+2*time.Second || turn.Reply.Status != conversation.Running {
			t.Fatal("an unchanged live source rebuilt its transcript or stopped advancing its clock")
		}
		active.Snapshot.Drafts[0].Parts = []protocol.ConversationPart{{
			Kind: "resource", Data: json.RawMessage(`{"type":"compacting","started_ms":17500}`),
		}}
		apply(active, "en")
		turn = &cv.Turns[0]
		r.projectConversation(cv, id, active, time.Unix(22, 0), "en")
		if turn != &cv.Turns[0] || turn.Reply.Phase != conversation.Compacting || turn.Reply.PhaseElapsed != 4500*time.Millisecond {
			t.Fatal("a cached compaction did not advance from its own start time")
		}
	})
}

func TestConversationPresentationEditAndOutgoing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _, cv, id := cacheTestRuntime(t)
		state := cacheTestFrame(t, r, cv, id)
		r.beginConversationFrame()
		turn := state.Snapshot.Page.Runs[0].Turn
		r.conversationEdits[cv.ID] = conversationEdit{Turn: turn, Input: protocol.ConversationInput{Text: "Edited draft"}}
		comp := composer.New("")
		r.projectControls(nil, cv, comp)
		if cv.Turns[0].Editing == nil || cv.Turns[0].Editing.Text != "Edited draft" {
			t.Fatal("the edit was not projected")
		}
		delete(r.conversationEdits, cv.ID)
		r.projectConversation(cv, id, state, time.Unix(21, 0), "en")
		r.projectControls(nil, cv, comp)
		if cv.Turns[0].Editing != nil {
			t.Fatal("cancelled edit remained on a retained completed turn")
		}
		r.composerOutgoing[cv.ID] = &conversationOutgoing{node: cv.Node, input: conversation.Turn{ID: "outgoing/fixture", User: "Pending input"}}
		for range 2 {
			r.projectConversation(cv, id, state, time.Unix(21, 0), "en")
			if len(cv.Turns) != 2 || cv.Turns[1].User != "Pending input" {
				t.Fatal("an outgoing message disappeared or duplicated while history was retained")
			}
		}
		r.discardOutgoing(cv.ID)
		r.projectConversation(cv, id, state, time.Unix(22, 0), "en")
		if len(cv.Turns) != 1 || cv.Turns[0].User != "Latest input" {
			t.Fatal("discarding outgoing input kept its temporary history overlay")
		}

		loading := state
		loading.Snapshot.Page = protocol.DefaultConversationPage()
		loading.Loading = true
		r.conversationCopies[id] = conversationCopy{state: loading, ok: true, generation: r.conversationVersion + 1}
		r.projectConversation(cv, id, loading, time.Unix(22, 0), "en")
		x := conversationActions{r: r, cv: cv, comp: comp}
		x.stageOutgoing(composer.Message{Text: "Temporary input"})
		if cv.Session.Loading || len(cv.Turns) != 1 {
			t.Fatal("fixture did not make its outgoing row visible during loading")
		}
		r.discardOutgoing(cv.ID)
		r.projectConversation(cv, id, loading, time.Unix(22, 0), "en")
		if !cv.Session.Loading || len(cv.Turns) != 0 {
			t.Fatal("a rejected outgoing message hid the initial loading state")
		}
	})
}

func TestComposerOutgoingACKWaitsForPreparedView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		initial := cacheTestFrame(t, r, cv, id)
		row := &cv.Turns[0]
		feed := &conversationFeed{changed: make(chan struct{}, 1), taken: make(chan struct{}, 1)}
		r.conversationFeeds = map[protocol.SessionID]*conversationFeed{id: feed}
		r.busy = map[string]bool{}
		first, second := protocol.TurnID{3}, protocol.TurnID{4}
		source.handle = func(request protocol.Request) (link.Response, bool) {
			var turn protocol.TurnID
			switch input := request.Command.Data.(type) {
			case protocol.CommandQueueTurnPayload:
				turn = first
				if input.Message.Text == "Second" {
					turn = second
				}
			case protocol.CommandCompactContextPayload:
				turn = protocol.TurnID{5}
			default:
				return link.Response{}, false
			}
			return link.Response{Output: protocol.Output{Kind: "queued_turn", Data: protocol.QueuedTurn{ID: turn, Session: id, Request: request.ID}}}, true
		}
		x := &conversationActions{r: r, cv: cv, comp: r.App.Composer(cv.ID)}
		var acknowledged []string
		send := func(text string) {
			sender := *x
			sender.comp.Draft = text
			sender.restore, sender.restoreDraft = &composer.Message{Text: text}, composerFingerprint(sender.comp)
			sender.submitTurn(protocol.Command{Kind: "queue_turn", Data: protocol.CommandQueueTurnPayload{
				Session: id, ExpectedRevision: 1, Message: protocol.ConversationInput{Text: text},
			}}, nil, func(output protocol.Output, err error) {
				if err != nil {
					t.Fatal(err)
				}
				sender.finishSubmission(output, false, true)
				acknowledged = append(acknowledged, text)
			})
		}
		send("First")
		r.workers.Wait() // the first ACK is posted, but the UI has not taken it
		send("Second")
		pending := r.composerTrayOutgoing[cv.ID]
		if pending == nil || pending.Text != "Second" || pending.request == (protocol.RequestID{}) {
			t.Fatal("the newer send did not stage its captured request")
		}
		request := pending.request
		send("Second")
		x.turn(protocol.Command{Kind: "compact_context", Data: protocol.CommandCompactContextPayload{Session: id, ExpectedRevision: 1}}, nil)
		if r.composerTrayOutgoing[cv.ID] != pending || pending.request != request {
			t.Fatal("a duplicate or unrelated command changed the sending row")
		}

		r.workers.Wait()
		for _, callback := range r.queue {
			callback(nil)
			if r.composerTrayOutgoing[cv.ID] != pending {
				t.Fatal("an ACK removed the newer row before the prepared view")
			}
		}
		r.queue = nil
		if !slices.Equal(acknowledged, []string{"First", "Second"}) || pending.turn != second || x.comp.Draft != "" {
			t.Fatalf("the sends did not settle independently: %v, turn %v, draft %q", acknowledged, pending.turn, x.comp.Draft)
		}
		cacheTestFrame(t, r, cv, id)
		if len(cv.Turns) != 1 || &cv.Turns[0] != row || r.composerTrayOutgoing[cv.ID] != pending || feed.request.Load() != 0 {
			t.Fatal("the sending row invalidated unchanged history or was lost after ACK")
		}

		updated := client.ConversationState{Connected: true, Snapshot: initial.Snapshot}
		updated.Snapshot.Sequence++
		updated.Snapshot.Page.Queue.Revision = 12
		updated.Snapshot.Page.Queue.Items = []protocol.ConversationPending{{Turn: second, Kind: protocol.ConversationRunKindTask, Revision: 2, Preview: "Edited on the Node"}}
		feed.latest.Store(r.prepareConversation(id, updated, "zh-CN"))
		cacheTestFrame(t, r, cv, id)
		if r.composerTrayOutgoing[cv.ID] != pending || len(cv.Queue) != 0 || len(cv.Turns) != 1 || &cv.Turns[0] != row {
			t.Fatal("a page not yet presented retired the sending row")
		}
		feed.latest.Store(r.prepareConversation(id, updated, "en"))
		cacheTestFrame(t, r, cv, id)
		if r.composerTrayOutgoing[cv.ID] != nil || len(cv.Queue) != 1 || cv.Queue[0].ID != second.String() || cv.Queue[0].Text != "Edited on the Node" {
			t.Fatalf("the prepared queue did not replace its sending row: %+v", cv.Queue)
		}
	})
}

func TestConversationActionReadsBeyondFrameCache(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		state := cacheTestFrame(t, r, cv, id)
		turn := state.Snapshot.Page.Runs[0].Turn
		comp := composer.New("")
		x := &conversationActions{r: r, cv: cv, comp: comp}
		if x.controls(turn).NoEdit {
			t.Fatal("the completed fixture cannot be edited")
		}
		changed := source.conversations[id]
		changed.Sequence++
		changed.Page.Runs = append([]protocol.ConversationRun{}, changed.Page.Runs...)
		run := protocol.ConversationRun{Session: id, Turn: protocol.TurnID{3}, Sequence: 3, Revision: 1,
			Kind: protocol.ConversationRunKindTask, Status: protocol.ConversationStatusRunning}
		changed.Page.Runs = append(changed.Page.Runs, run)
		source.conversations[id] = changed
		if err := r.controller.RefreshConversation(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		current, exists := r.controller.Conversation(id)
		if !exists || !pageBusy(current.Snapshot.Page) {
			t.Fatal("the Client did not receive the newly running turn")
		}
		// Model the interval after the Client changes but before its UI callback
		// is delivered. Rendering still owns its earlier accepted source copy.
		r.mu.Lock()
		clear(r.conversationChanges)
		r.mu.Unlock()
		r.beginConversationFrame()
		if _, cached, ok := x.viewState(); !ok || pageBusy(cached.Page) {
			t.Fatal("the fixture did not retain the earlier frame copy")
		}
		x.Edit(turn.String())
		if _, editing := r.conversationEdits[cv.ID]; editing {
			t.Fatal("an action used the cached idle guard after the Client became busy")
		}
	})
}

func TestRetainedToolDetailEnrichment(t *testing.T) {
	summary := &protocol.ToolDetailSummary{HasDetails: true}
	loaded := protocol.DefaultToolDetail()
	loaded.Resolved = &protocol.ToolDetailResolved{Output: &protocol.ToolDetailOutput{
		Preview: "Result", Paths: []string{"result.txt"}, Notices: []protocol.ToolResultLocalText{{Label: "Completed"}},
	}}
	call := conversation.Call{ID: "tool", Name: "fixture", Output: &conversation.Output{Images: []conversation.Image{{ID: "image"}}}}
	for range 3 {
		ProjectToolDetail(&call, summary, loaded, "en")
		if call.Output == nil || call.Output.Text != "Result" || len(call.Output.Paths) != 1 || len(call.Output.Notices) != 1 ||
			len(call.Output.Images) != 1 || call.Output.Images[0].ID != "image" {
			t.Fatalf("enriching a retained tool row accumulated or lost its output: %#v", call.Output)
		}
	}
}

// A turn the Node left out of a fitted first page loads as the conversation
// opens, instead of showing as an empty reply until the user scrolls up.
func TestBlankMissingTurnLoadsOnOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		blank := cacheTestPage(id, 1, "Older input")
		accepted := source.conversations[id]
		joined := cacheTestPage(id, 3, "Guidance outside the loaded range").Runs[0]
		joined.Joined = &blank.Runs[0].Turn
		accepted.Page.Runs = slices.Concat(blank.Runs, accepted.Page.Runs, []protocol.ConversationRun{joined})
		accepted.Page.NextBefore = nil
		accepted.Missing = []protocol.TurnID{blank.Runs[0].Turn, joined.Turn}
		source.conversations[id] = accepted
		if err := r.controller.RefreshConversation(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		reads := 0
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "read_turn" {
				return link.Response{}, false
			}
			reads++
			query, ok := detail[protocol.CommandReadTurnPayload](request.Command.Data)
			if !ok || query.Turn != blank.Runs[0].Turn || query.Before != nil {
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "automatically loaded a joined guidance member"}}, true
			}
			return link.Response{Output: protocol.Output{Kind: "turn_history", Data: protocol.ConversationTurnHistory{
				Sequence: accepted.Sequence, Revision: accepted.Page.Revision, Run: blank.Runs[0], Entries: blank.Entries,
				Approvals: []protocol.ConversationApproval{}, Questions: []protocol.ConversationQuestion{}, Children: []protocol.ConversationChild{},
			}}}, true
		}
		cacheTestFrame(t, r, cv, id)
		r.workers.Wait()
		synctest.Wait()
		state := cacheTestFrame(t, r, cv, id)
		r.workers.Wait()
		if reads != 1 || len(cv.Turns) != 2 || cv.Turns[0].User != "Older input" || len(cv.Turns[0].Reply.Blocks) == 0 ||
			!slices.Equal(state.Snapshot.Missing, []protocol.TurnID{joined.Turn}) {
			t.Fatalf("the blank turn did not load once on open: %d reads, %#v", reads, cv.Turns)
		}
	})
}

// A controller connected to an older Node can still receive a split group.
// The available input shows until the user reaches its owner while scrolling.
func TestGuidanceWithUnloadedOwnerUsesOlderPageOnScroll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		owner := cacheTestPage(id, 1, "Long task")
		accepted := source.conversations[id]
		guided := &accepted.Page.Runs[0]
		guided.Joined = &owner.Runs[0].Turn
		// The cursor names the oldest listed run, as a fitted page's does.
		accepted.Page.NextBefore = &guided.Turn
		source.conversations[id] = accepted
		if err := r.controller.RefreshConversation(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "read_conversation" {
				return link.Response{}, false
			}
			return link.Response{Output: protocol.Output{Kind: "conversation", Data: protocol.ConversationHistory{Sequence: accepted.Sequence, Page: owner}}}, true
		}
		state := cacheTestFrame(t, r, cv, id)
		r.workers.Wait()
		if len(cv.Turns) != 1 || cv.Turns[0].User != "Latest input" || len(state.Snapshot.Page.Runs) != 1 {
			t.Fatalf("a legacy page hid available input: %#v", cv.Turns)
		}
		if err := r.controller.LoadOlderConversation(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		cacheTestFrame(t, r, cv, id)
		if len(cv.Turns) != 1 || !strings.HasPrefix(cv.Turns[0].User, "Long task") || !strings.Contains(cv.Turns[0].User, "Latest input") {
			t.Fatalf("the guidance did not join its loaded run: %#v", cv.Turns)
		}
	})
}

// A Node snapshot rebuilds every conversation view. An unchanged history
// keeps its projected rows on the rebuilt view; a changed one projects again.
func TestRebuiltViewKeepsUnchangedHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, old, id := cacheTestRuntime(t)
		cacheTestFrame(t, r, old, id)
		x := conversationActions{r: r, cv: old, comp: r.App.Composer(old.ID)}
		x.stageOutgoing(composer.Message{Text: "Pending input"})
		rows := &old.Turns[0]
		rebuild := func() *viewmodel.Conversation {
			r.beginConversationFrame()
			previous := r.App.Data
			rebuilt := &viewmodel.Conversation{ID: old.ID, Node: old.Node}
			r.App.ApplyData(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{rebuilt}, Workspace: &viewmodel.Workspace{}})
			r.carryConversationPresentations(previous)
			return rebuilt
		}
		rebuilt := rebuild()
		r.conversationSeen[id] = true
		state, _ := r.conversationState(id)
		if r.projectConversation(rebuilt, id, state, time.Unix(20, 0), "en") || len(rebuilt.Turns) != 2 || &rebuilt.Turns[0] != rows || rebuilt.Turns[1].User != "Pending input" {
			t.Fatal("an unchanged history was projected again for its rebuilt view")
		}
		r.finishConversationFrame()

		updated := source.conversations[id]
		updated.Page = cacheTestPage(id, 2, "Refreshed input")
		source.conversations[id] = updated
		if err := r.controller.RefreshConversation(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		old = rebuilt
		rebuilt = rebuild()
		if len(rebuilt.Turns) != 2 || rebuilt.Turns[0].User != "Latest input" || rebuilt.Turns[1].User != "Pending input" || old.Turns != nil {
			t.Fatalf("a directory rebuild projected history or held the old view: %#v", rebuilt.Turns)
		}
		r.conversationSeen[id] = true
		state, _ = r.conversationState(id)
		if !r.projectConversation(rebuilt, id, state, time.Unix(20, 0), "en") ||
			len(rebuilt.Turns) != 2 || rebuilt.Turns[0].User != "Refreshed input" || rebuilt.Turns[1].User != "Pending input" {
			t.Fatalf("the visible frame did not project changed history: %#v", rebuilt.Turns)
		}
		r.finishConversationFrame()
	})
}
