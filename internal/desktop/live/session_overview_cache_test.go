package live

import (
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOverviewSwitchReusesCheckpointHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, _, id := cacheTestRuntime(t)
		r.initWorkspace()
		r.busy = map[string]bool{}
		tree := protocol.Worktree{ID: protocol.WorktreeID{1}, Main: true}
		p := r.workspaceFor(tree)
		p.session = id

		r.workspace.selected, r.workspace.session = tree.ID, id
		run := func(n byte) protocol.ConversationRun {
			return protocol.ConversationRun{Session: id, Worktree: tree.ID, Turn: protocol.TurnID{n}, Sequence: uint64(n), Status: protocol.ConversationStatusCompleted, StartedMs: new(int64(n))}
		}
		page := protocol.ConversationPage{Session: id, Revision: 1, Runs: []protocol.ConversationRun{run(2)}, NextBefore: new(run(2).Turn)}
		var pages, lists, diffs atomic.Int32
		source.handle = func(req protocol.Request) (link.Response, bool) {
			var output protocol.Output
			switch q := req.Command.Data.(type) {
			case protocol.CommandReadConversationPayload:
				if !q.CheckpointsOnly {
					t.Error("overview requested full ReadConversation payload")
				}
				pages.Add(1)
				older := protocol.ConversationPage{Session: id, Revision: 1, Runs: []protocol.ConversationRun{run(1)}}
				if *q.Before == run(5).Turn {
					older.Runs = []protocol.ConversationRun{run(3), run(4)}
					older.NextBefore = new(run(3).Turn)
				}
				output = protocol.Output{Kind: "conversation", Data: protocol.ConversationHistory{Page: older}}
			case protocol.CommandListFileCheckpointsPayload:
				lists.Add(1)
				output = protocol.Output{Kind: "file_checkpoints", Data: protocol.ConversationCheckpointPage{Session: id, Turn: q.Turn, Files: []protocol.ConversationCheckpointFile{{Turn: q.Turn, Worktree: tree.ID, Path: "file.go"}}}}
			case protocol.CommandReadTurnDiffPayload:
				if !q.StatsOnly {
					t.Error("overview requested full ReadTurnDiff payload")
				}
				diffs.Add(1)
				output = protocol.Output{Kind: "turn_diff", Data: protocol.ConversationCheckpointTurnDiff{Session: id, Turn: q.Turn, Files: []protocol.GitDiff{{Path: "file.go", Additions: 1}}}}
			default:
				return link.Response{}, false
			}
			return link.Response{Output: output}, true
		}
		load := func() { p.readPageResources(page); p.ensureCheckpointHistory(id, page) }
		settle := func() {
			for range 5 {
				synctest.Wait()
				applyOverviewCallbacks(r, nil)
			}
		}
		check := func(n int) {
			t.Helper()
			changes := p.overviewChanges(id)
			if len(changes) != 1 || changes[0].Added != n {
				t.Fatalf("want %d changes, got %+v", n, changes)
			}
		}
		leave := func() {
			r.workspace.session = protocol.SessionID{2}
			r.pruneWorkspaceCheckpoints()
			if p.checkpointSessions[id] != nil {
				t.Fatal("inactive session remained mounted")
			}
			r.workspace.session = id
		}
		load()
		settle()
		check(2)
		leave()
		// A returning pane can render before its new watch supplies a page.
		check(2)
		for range 20 {
			load()
		}
		check(2)
		settle()
		if pages.Load() != 1 || lists.Load() != 2 || diffs.Load() != 2 {
			t.Fatalf("unchanged revisit read history %d, checkpoints %d, diffs %d", pages.Load(), lists.Load(), diffs.Load())
		}
		leave()
		page.Runs = []protocol.ConversationRun{run(2), run(3)}
		page.NextBefore = new(run(2).Turn)
		load()
		check(2)
		settle()
		check(3)
		if pages.Load() != 1 || lists.Load() != 3 || diffs.Load() != 3 {
			t.Fatalf("overlap reread history: %d, %d, %d", pages.Load(), lists.Load(), diffs.Load())
		}
		leave()
		page.Runs = []protocol.ConversationRun{run(5)}
		page.NextBefore = new(run(5).Turn)
		load()
		check(3)
		for range 2 {
			synctest.Wait()
			applyOverviewCallbacks(r, nil)
			check(3)
		}
		settle()
		check(5)
		if pages.Load() != 2 || lists.Load() != 5 || diffs.Load() != 5 {
			t.Fatalf("gap reads: %d, %d, %d", pages.Load(), lists.Load(), diffs.Load())
		}
		// Leave a previous revision's callback queued during a rewind.
		page.Runs = append(page.Runs, run(6))
		load()
		synctest.Wait()
		page.Revision++
		page.NextBefore = nil
		page.Runs = []protocol.ConversationRun{run(1)}
		load()
		settle()
		check(1)
	})
}

func TestOverviewSwitchReusesAssetInventory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		r.initWorkspace()
		state := cacheTestFrame(t, r, cv, id)
		revision := state.Snapshot.Page.Revision
		read := r.overviewReadFor(id)
		read.loaded = true
		read.revision = revision
		read.loadedRevision = revision
		read.loadedInventory = state.InventoryVersion
		read.inventory = state.InventoryVersion
		read.groups = []protocol.ConversationAssetsGroup{overviewFixtureAsset(1, "existing.txt")}
		read.checkpoint = "existing"
		r.beginConversationFrame()
		r.finishConversationFrame()
		var token string
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if q, ok := req.Command.Data.(protocol.CommandListConversationAssetsPayload); ok {
				token = *q.Query.Checkpoint
				return link.Response{Output: protocol.Output{Kind: "conversation_assets", Data: protocol.ConversationAssetsPage{Session: id, Revision: revision, Delta: true, Checkpoint: "next", Groups: []protocol.ConversationAssetsGroup{overviewFixtureAsset(2, "new.txt")}}}}, true
			}
			return link.Response{}, false
		}
		r.beginConversationFrame()
		r.conversationSeen[id] = true
		state.InventoryVersion++
		r.conversationCopies[id] = conversationCopy{ok: true, state: state}
		view := r.sessionOverview(nil, cv)
		if len(view.Output) != 1 || view.Output[0].Name != "existing.txt" {
			t.Fatal("missing first-frame asset")
		}
		view.Opened(true)
		if r.sessionOverview(nil, cv).Loading {
			t.Fatal("refresh exposed initial loading")
		}
		synctest.Wait()
		applyOverviewCallbacks(r, nil)
		view = r.sessionOverview(nil, cv)
		if token != "existing" || len(view.Output) != 2 || view.Output[0].Name != "new.txt" {
			t.Fatalf("delta not applied: %q, %+v", token, view.Output)
		}
	})
}

func TestRecentOverviewBoundAndIsolation(t *testing.T) {
	var w workspaceState
	tree := protocol.WorktreeID{1}
	for i := range recentOverviewLimit + 1 {
		id := protocol.SessionID{byte(i + 1)}
		w.recentOverview(id, tree, true).assets = &overviewInventory{revision: 1}
		w.recentOverview(id, tree, true).checkpoints = &workspaceCheckpoints{revision: 1}
	}
	if len(w.recent) != recentOverviewLimit || w.recentOverview(protocol.SessionID{1}, tree, false) != nil {
		t.Fatal("oldest summary was not evicted")
	}
	id := protocol.SessionID{2}
	saved := w.recentOverview(id, tree, false)
	if saved == nil || saved.assets == nil || saved.checkpoints == nil || w.recentOverview(id, protocol.WorktreeID{2}, false) != nil {
		t.Fatal("mixed or lost summary state")
	}
}
