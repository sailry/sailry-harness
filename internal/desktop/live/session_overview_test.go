package live

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func overviewFixtureAsset(sequence uint64, path string) protocol.ConversationAssetsGroup {
	return protocol.ConversationAssetsGroup{Sequence: sequence, Worktree: protocol.WorktreeID{1}, Kind: protocol.ConversationAssetsKindArtifact,
		Items: []protocol.ConversationAssetsTarget{{Kind: "file", Data: protocol.ConversationAssetsTargetFilePayload{Path: path}}}}
}

func applyOverviewCallbacks(r *Runtime, c *ui.Context) {
	r.mu.Lock()
	queue := r.queue
	r.queue = nil
	r.mu.Unlock()
	for _, callback := range queue {
		callback(c)
	}
}

func TestSessionOverviewDefersOnlyCurrentOutputs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _, cv, id := cacheTestRuntime(t)
		state := cacheTestFrame(t, r, cv, id)
		current, prior, joined := protocol.TurnID{81}, protocol.TurnID{80}, protocol.TurnID{82}
		groups := []protocol.ConversationAssetsGroup{
			overviewFixtureAsset(5, "report.pdf"), overviewFixtureAsset(4, "report.pdf"),
			overviewFixtureAsset(3, "input.md"), overviewFixtureAsset(2, "report.pdf"),
			overviewFixtureAsset(1, "input.md"),
		}
		for i := range groups {
			groups[i].Turn = current
			if i >= 3 {
				groups[i].Turn = prior
			}
			if i == 2 || i == 4 {
				groups[i].Kind = protocol.ConversationAssetsKindResource
			}
		}
		groups[0].Turn = joined
		read := &overviewRead{groups: groups, loaded: true, revision: state.Snapshot.Page.Revision, loadedRevision: state.Snapshot.Page.Revision, inventory: state.InventoryVersion, loadedInventory: state.InventoryVersion}
		r.overviews = map[protocol.SessionID]*overviewRead{id: read}
		cv.Turns = []conversation.Turn{{ID: current.String()}}
		for _, step := range []struct {
			status    protocol.ConversationStatus
			reply     conversation.RunStatus
			delivered bool
		}{
			{protocol.ConversationStatusRunning, conversation.Running, false},
			{protocol.ConversationStatusStopping, conversation.Stopping, false},
			{"", conversation.Unsynced, false},
			{protocol.ConversationStatusFailed, conversation.Failed, false},
			{protocol.ConversationStatusInterrupted, conversation.Interrupted, false},
			{protocol.ConversationStatusCancelled, conversation.Cancelled, true},
			{protocol.ConversationStatusCompleted, conversation.Completed, true},
		} {
			state.Snapshot.Page.Runs = nil
			if step.status != "" {
				state.Snapshot.Page.Runs = []protocol.ConversationRun{{Turn: current, Status: step.status}}
			}
			state.Snapshot.Page.Runs = append(state.Snapshot.Page.Runs, protocol.ConversationRun{Turn: joined, Joined: &current, Status: protocol.ConversationStatusCompleted})
			cv.Turns[0].Reply.Status = step.reply
			r.beginConversationFrame()
			r.conversationVersion++
			r.conversationCopies[id] = conversationCopy{state: state, ok: true, generation: r.conversationVersion}
			view := r.sessionOverview(nil, cv)
			if view.Status != step.reply {
				t.Fatalf("overview status %v, want %v", view.Status, step.reply)
			}
			if len(view.Sources) != 1 || view.Sources[0].ID != "3-0" || len(read.groups) != 5 {
				t.Fatalf("%v: lost sources or retained inventory: %+v", step, view.Sources)
			}
			if step.delivered {
				if len(view.Output) != 2 || view.Output[0].ID != "5-0" || view.Output[1].ID != "2-0" {
					t.Fatalf("%v: expected latest publication per turn: %+v", step, view.Output)
				}
			} else if len(view.Output) != 1 || view.Output[0].ID != "2-0" {
				t.Fatalf("%v: expected only the previous publication: %+v", step, view.Output)
			}
		}
	})
}

func TestOverviewIncrementalWindow(t *testing.T) {
	var read overviewRead
	groups := make([]protocol.ConversationAssetsGroup, overviewLimit)
	for i := range groups {
		groups[i] = overviewFixtureAsset(uint64(100-i), "existing.txt")
	}
	read.applyPage(protocol.ConversationAssetsPage{Groups: groups, Checkpoint: "cold"}, false)
	read.applyPage(protocol.ConversationAssetsPage{Delta: true, Checkpoint: "quiet"}, false)
	if len(read.groups) != overviewLimit || read.before != nil || read.checkpoint != "quiet" {
		t.Fatal("empty delta lost the retained window")
	}
	read.applyPage(protocol.ConversationAssetsPage{Groups: []protocol.ConversationAssetsGroup{overviewFixtureAsset(110, "new.txt")}, Delta: true, Checkpoint: "updated"}, false)
	if len(read.groups) != overviewLimit || read.groups[0].Sequence != 110 || read.groups[1].Sequence != 100 || read.before == nil || *read.before != read.groups[overviewLimit-1].Sequence {
		t.Fatal("delta did not preserve a bounded, resumable window")
	}
	read.applyPage(protocol.ConversationAssetsPage{Groups: []protocol.ConversationAssetsGroup{overviewFixtureAsset(55, "earlier.txt")}}, true)
	if len(read.groups) != overviewLimit+1 || read.before != nil {
		t.Fatal("older page did not extend the displayed window")
	}
	read.applyPage(protocol.ConversationAssetsPage{}, false)
	if len(read.groups) != 0 || read.checkpoint != "" || read.before != nil {
		t.Fatal("full fallback did not replace the retained window")
	}
}

func TestOverviewReadCheckpoint(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, _, id := cacheTestRuntime(t)
		var received []string
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "list_conversation_assets" {
				return link.Response{}, false
			}
			query := request.Command.Data.(protocol.CommandListConversationAssetsPayload).Query
			if query.Checkpoint == nil {
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest}}, true
			}
			received = append(received, *query.Checkpoint)
			page := protocol.ConversationAssetsPage{Session: id, Revision: 1}
			switch *query.Checkpoint {
			case "":
				cursor := uint64(50)
				page.Checkpoint, page.NextBefore = "first", &cursor
			case "first":
				page.Groups, page.Checkpoint = []protocol.ConversationAssetsGroup{overviewFixtureAsset(1, "old.pdf")}, "window"
			case "window":
				page.Groups, page.Checkpoint, page.Delta = []protocol.ConversationAssetsGroup{overviewFixtureAsset(100, "new.pdf")}, "refreshed", true
			}
			return link.Response{Output: protocol.Output{Kind: "conversation_assets", Data: page}}, true
		}
		var read overviewRead
		for range 2 {
			page, err := r.readConversationAssets(t.Context(), id, nil, read.checkpoint)
			if err != nil {
				t.Fatal(err)
			}
			read.applyPage(page, false)
		}
		if len(received) != 3 || received[0] != "" || received[1] != "first" || received[2] != "window" || read.checkpoint != "refreshed" || len(read.groups) != 2 || read.groups[0].Sequence != 100 || read.groups[1].Sequence != 1 {
			t.Fatalf("checkpoint negotiation: tokens=%v window=%+v", received, read)
		}
	})
}

func TestOverviewSparseReadBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, _, id := cacheTestRuntime(t)
		calls := 0
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "list_conversation_assets" {
				return link.Response{}, false
			}
			calls++
			before := uint64(100 - calls)
			return link.Response{Output: protocol.Output{Kind: "conversation_assets", Data: protocol.ConversationAssetsPage{Session: id, Revision: 1, NextBefore: &before}}}, true
		}
		page, err := r.readConversationAssets(t.Context(), id, nil, "")
		if err != nil || calls != overviewScanPages || len(page.Groups) != 0 || page.NextBefore == nil || *page.NextBefore != uint64(100-calls) {
			t.Fatalf("sparse read: calls=%d page=%+v error=%v", calls, page, err)
		}
	})
}

func TestSessionOverviewBackgroundRefresh(t *testing.T) {
	for _, populated := range []bool{false, true} {
		name := "empty inventory stays empty while refreshing"
		if populated {
			name = "existing outputs stay visible while refreshing"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, source, cv, id := cacheTestRuntime(t)
				state := cacheTestFrame(t, r, cv, id)
				read := &overviewRead{open: true, loaded: true, revision: state.Snapshot.Page.Revision, inventory: state.InventoryVersion,
					loadedRevision: state.Snapshot.Page.Revision, loadedInventory: state.InventoryVersion}
				if populated {
					read.groups = []protocol.ConversationAssetsGroup{overviewFixtureAsset(1, "existing.txt")}
				}
				r.overviews = map[protocol.SessionID]*overviewRead{id: read}
				started, proceed := make(chan struct{}), make(chan struct{})
				release := sync.OnceFunc(func() { close(proceed) })
				defer func() { release(); r.workers.Wait() }()
				source.handle = func(request protocol.Request) (link.Response, bool) {
					if request.Command.Kind != "list_conversation_assets" {
						return link.Response{}, false
					}
					close(started)
					<-proceed
					return link.Response{Output: protocol.Output{Kind: "conversation_assets", Data: protocol.ConversationAssetsPage{
						Session: id, Revision: read.revision, Groups: []protocol.ConversationAssetsGroup{overviewFixtureAsset(2, "generated.txt")},
					}}}, true
				}
				// A canonical publication adds an output without replacing history.
				state.Snapshot.Sequence++
				state.InventoryVersion++
				r.beginConversationFrame()
				r.conversationVersion++
				r.conversationCopies[id] = conversationCopy{state: state, ok: true, generation: r.conversationVersion}
				pending := r.sessionOverview(nil, cv)
				<-started
				if !read.loading || pending.Loading || pending.Failed || len(pending.Output) != len(read.groups) {
					t.Fatalf("background refresh replaced the displayed inventory: loading=%v, view=%+v", read.loading, pending)
				}
				if populated && pending.Output[0].Name != "existing.txt" {
					t.Fatal("background refresh discarded the previous output")
				}
				release()
				synctest.Wait()
				applyOverviewCallbacks(r, nil)
				updated := r.sessionOverview(nil, cv)
				if read.loading || updated.Loading || updated.Failed || !read.current() || len(updated.Output) != 1 || updated.Output[0].Name != "generated.txt" {
					t.Fatalf("completed refresh did not publish the new inventory: %+v", updated)
				}
			})
		})
	}
}

func TestSessionOverviewForegroundReads(t *testing.T) {
	for _, kind := range []string{"initial", "paging", "retry"} {
		t.Run(kind, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, source, cv, id := cacheTestRuntime(t)
				state := cacheTestFrame(t, r, cv, id)
				read := &overviewRead{revision: state.Snapshot.Page.Revision, inventory: state.InventoryVersion}
				if kind != "initial" {
					read.loaded, read.loadedRevision, read.loadedInventory = true, read.revision, read.inventory
					read.groups = []protocol.ConversationAssetsGroup{overviewFixtureAsset(2, "existing.txt")}
				}
				if kind == "paging" {
					before := uint64(2)
					read.before = &before
					read.loadedInventory-- // an older page cannot certify that the head is current
				}
				read.failed = kind == "retry"
				r.overviews = map[protocol.SessionID]*overviewRead{id: read}
				started, proceed := make(chan struct{}), make(chan struct{})
				release := sync.OnceFunc(func() { close(proceed) })
				defer func() { release(); r.workers.Wait() }()
				source.handle = func(request protocol.Request) (link.Response, bool) {
					if request.Command.Kind != "list_conversation_assets" {
						return link.Response{}, false
					}
					close(started)
					<-proceed
					return link.Response{Output: protocol.Output{Kind: "conversation_assets", Data: protocol.ConversationAssetsPage{
						Session: id, Revision: read.revision, Groups: []protocol.ConversationAssetsGroup{overviewFixtureAsset(1, "loaded.txt")},
					}}}, true
				}
				view := r.sessionOverview(nil, cv)
				if kind == "retry" {
					state.Snapshot.Sequence++
					r.beginConversationFrame()
					r.conversationCopies[id] = conversationCopy{state: state, ok: true}
					view = r.sessionOverview(nil, cv)
					if !view.Failed {
						t.Fatal("streaming hid an inventory failure before retry")
					}
				}
				if kind == "initial" {
					view.Opened(true)
				} else {
					view.Load(kind == "paging")
				}
				<-started
				pending := r.sessionOverview(nil, cv)
				if !pending.Loading || pending.Failed || !read.loading {
					t.Fatalf("foreground read lost its loading indication: %+v", pending)
				}
				release()
				synctest.Wait()
				applyOverviewCallbacks(r, nil)
				updated := r.sessionOverview(nil, cv)
				if updated.Loading || updated.Failed || len(updated.Output) == 0 || updated.Output[len(updated.Output)-1].Name != "loaded.txt" {
					t.Fatalf("foreground read did not publish its result: %+v", updated)
				}
				if kind == "paging" && read.current() {
					t.Fatal("paging marked a stale inventory head as refreshed")
				}
			})
		})
	}
}

func TestSessionOverviewInvalidatedInventory(t *testing.T) {
	for _, test := range []struct {
		name       string
		paging     bool
		fault      protocol.ErrorCode
		keep       bool
		restart    bool
		retryFault protocol.ErrorCode
	}{
		{name: "missing checkpoint dependency", fault: protocol.ErrorCodeNotFound},
		{name: "permission revoked", fault: protocol.ErrorCodePermissionDenied},
		{name: "temporary transport failure", fault: protocol.ErrorCodeUnavailable, keep: true},
		{name: "rewound paging cursor", paging: true, fault: protocol.ErrorCodeWrongTarget, restart: true},
		{name: "paging conflict then missing head", paging: true, fault: protocol.ErrorCodeRevisionConflict, restart: true, retryFault: protocol.ErrorCodeNotFound},
		{name: "invalid cursor again during recovered pagination", paging: true, fault: protocol.ErrorCodeWrongTarget, restart: true, retryFault: protocol.ErrorCodeWrongTarget},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, source, cv, id := cacheTestRuntime(t)
				state := cacheTestFrame(t, r, cv, id)
				revision, inventory := state.Snapshot.Page.Revision, state.InventoryVersion
				before := uint64(50)
				read := &overviewRead{open: true, loaded: true, revision: revision, loadedRevision: revision, inventory: inventory, loadedInventory: inventory,
					groups: []protocol.ConversationAssetsGroup{overviewFixtureAsset(60, "old.pdf")}, before: &before, checkpoint: "retained"}
				r.overviews = map[protocol.SessionID]*overviewRead{id: read}
				r.initAttachments()
				defer r.closeAttachments()
				resume := make(chan struct{})
				release := sync.OnceFunc(func() { close(resume) })
				defer release()
				var queries []protocol.ConversationAssetsQuery
				source.handle = func(request protocol.Request) (link.Response, bool) {
					if request.Command.Kind != "list_conversation_assets" {
						return link.Response{}, false
					}
					queries = append(queries, request.Command.Data.(protocol.CommandListConversationAssetsPayload).Query)
					fault := test.fault
					if len(queries) > 1 {
						<-resume
						fault = test.retryFault
					}
					if len(queries) == 2 && fault == protocol.ErrorCodeWrongTarget {
						cursor := uint64(20)
						return link.Response{Output: protocol.Output{Kind: "conversation_assets", Data: protocol.ConversationAssetsPage{Session: id, Revision: revision, NextBefore: &cursor}}}, true
					}
					if fault != "" {
						return link.Response{Fault: &protocol.Fault{Code: fault}}, true
					}
					return link.Response{Output: protocol.Output{Kind: "conversation_assets", Data: protocol.ConversationAssetsPage{
						Session: id, Revision: revision, Groups: []protocol.ConversationAssetsGroup{overviewFixtureAsset(10, "rewound.pdf")}, Checkpoint: "new",
					}}}, true
				}
				var viewContext *ui.Context
				window := uitest.New(func(c *ui.Context) { viewContext = c }, 320, 200, 1, "", ui.TesterOptions{})
				defer window.Close()
				view := r.sessionOverview(nil, cv)
				oldID := view.Output[0].ID
				view.Load(test.paging)
				r.workers.Wait()
				viewContext.Post(func() { applyOverviewCallbacks(r, viewContext) })
				window.Frame()
				current := r.sessionOverview(nil, cv)
				if test.keep {
					if !current.Failed || !current.More || len(current.Output) != 1 || current.Output[0].ID != oldID || read.checkpoint != "retained" {
						t.Fatalf("transient error discarded the inventory: %+v", current)
					}
				} else {
					if len(current.Output) != 0 || current.More || read.loaded || read.checkpoint != "" || current.Loading != test.restart || current.Failed == test.restart {
						t.Fatalf("invalid inventory survived the failed read: %+v", current)
					}
					view.OpenAsset(oldID)
					if len(r.attachments.files) != 0 {
						t.Fatal("a queued click reopened an invalidated asset")
					}
				}
				release()
				r.workers.Wait()
				viewContext.Post(func() { applyOverviewCallbacks(r, viewContext) })
				window.Frame()
				r.workers.Wait()
				final := r.sessionOverview(nil, cv)
				wantCalls := 1
				if test.restart {
					wantCalls = 2
					if test.retryFault == protocol.ErrorCodeWrongTarget {
						wantCalls++ // the recovered head's own continuation
					}
					if test.retryFault == "" {
						if !read.current() || len(final.Output) != 1 || final.Output[0].Name != "rewound.pdf" || read.checkpoint != "new" {
							t.Fatalf("fresh head did not replace the old page: %+v", final)
						}
					} else if !final.Failed || read.loading || len(final.Output) != 0 {
						t.Fatalf("failed restart retained assets or kept loading: %+v", final)
					}
				}
				if len(queries) != wantCalls || (queries[0].Before != nil) != test.paging || queries[0].Checkpoint == nil || *queries[0].Checkpoint != "retained" {
					t.Fatalf("unexpected asset reads: %+v", queries)
				}
				if test.restart && (queries[1].Before != nil || queries[1].Checkpoint == nil || *queries[1].Checkpoint != "") {
					t.Fatalf("restart reused the stale cursor or checkpoint: %+v", queries[1])
				}
			})
		})
	}
}

func TestSessionOverviewCoalescesStreamAndReleasesUnmountedRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		state := cacheTestFrame(t, r, cv, id)
		revision := state.Snapshot.Page.Revision
		read := &overviewRead{open: true, loaded: true, revision: revision, inventory: state.InventoryVersion,
			loadedRevision: revision, loadedInventory: state.InventoryVersion}
		r.overviews = map[protocol.SessionID]*overviewRead{id: read}
		proceed := make(chan struct{})
		defer func() { close(proceed); r.workers.Wait() }()
		var calls atomic.Int32
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "list_conversation_assets" {
				return link.Response{}, false
			}
			calls.Add(1)
			<-proceed
			return link.Response{Output: protocol.Output{Kind: "conversation_assets", Data: protocol.ConversationAssetsPage{Session: id, Revision: revision}}}, true
		}
		advance := func(commit bool) {
			state.Snapshot.Sequence++
			if commit {
				state.InventoryVersion++
			}
			r.beginConversationFrame()
			r.conversationVersion++
			r.conversationCopies[id] = conversationCopy{state: state, ok: true, generation: r.conversationVersion}
			r.sessionOverview(nil, cv)
		}
		for range 200 {
			advance(false)
		}
		synctest.Wait()
		if calls.Load() != 0 || !read.current() {
			t.Fatal("draft deltas invalidated the loaded inventory")
		}
		advance(true)
		for range 20 {
			advance(false)
		}
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatalf("canonical commit started %d reads", calls.Load())
		}
		proceed <- struct{}{}
		synctest.Wait()
		applyOverviewCallbacks(r, nil)
		synctest.Wait()
		if calls.Load() != 1 || !read.current() {
			t.Fatal("deltas during an inventory read scheduled another scan")
		}
		for range 20 {
			advance(true)
		}
		synctest.Wait()
		if calls.Load() != 2 {
			t.Fatalf("stream burst caused %d concurrent inventory reads", calls.Load())
		}
		proceed <- struct{}{}
		synctest.Wait()
		applyOverviewCallbacks(r, nil)
		synctest.Wait()
		if calls.Load() != 3 {
			t.Fatalf("expected one follow-up, got %d total reads", calls.Load())
		}
		proceed <- struct{}{}
		synctest.Wait()
		applyOverviewCallbacks(r, nil)
		if !read.current() {
			t.Fatal("follow-up did not cover the latest stream head")
		}
		advance(true)
		synctest.Wait()
		r.beginConversationFrame()
		r.finishConversationFrame()
		proceed <- struct{}{}
		synctest.Wait()
		applyOverviewCallbacks(r, nil)
		if r.overviews[id] != nil || read.loading || read.current() {
			t.Fatal("unmounted inventory published a stale result")
		}
	})
}

func TestWorkspaceOverviewChangesPrefersDedicatedWorktreeGitAndFallsBackToCheckpoints(t *testing.T) {
	sessionID := protocol.SessionID{1}
	wtID := protocol.WorktreeID{2}
	now := time.Now()

	// Dedicated non-main worktree with live Git changes -> returns exact Git net diff (Turn == "").
	p := &workspaceProject{
		owner:       protocol.Worktree{ID: wtID, Main: false},
		statusKnown: true,
		status:      protocol.GitStatus{Kind: protocol.RepositoryKindReady},
		data: &viewmodel.Workspace{
			Changes: []viewmodel.FileChange{
				{Path: "pkg/a.go", Added: 12, Removed: 4},
				{Path: "pkg/b.go", Added: 3, Removed: 1},
			},
		},
	}
	cp := p.sessionCheckpoints(sessionID)
	cp.record(viewmodel.Checkpoint{ID: "turn-1", Time: now.Add(-time.Minute), Files: []string{"pkg/old.go"}})
	cp.recordChanges("turn-1", []conversation.ChangedFile{{Path: "pkg/old.go", Added: 5, Removed: 2}})

	got := p.overviewChanges(sessionID)
	if len(got) != 2 || got[0].Path != "pkg/a.go" || got[0].Turn != "" || got[0].Added != 12 || got[0].Removed != 4 {
		t.Fatalf("dedicated worktree live git changes = %+v, want live git net diff", got)
	}

	// After committing (working tree clean) -> smoothly falls back to full stored session checkpoints.
	p.data.Changes = nil
	cp.record(viewmodel.Checkpoint{ID: "turn-2", Time: now, Files: []string{"pkg/old.go", "pkg/new.go"}})
	cp.recordChanges("turn-2", []conversation.ChangedFile{
		{Path: "pkg/old.go", Added: 3, Removed: 1},
		{Path: "pkg/new.go", Added: 9, Removed: 0},
	})
	got = p.overviewChanges(sessionID)
	if len(got) != 2 || got[0].Path != "pkg/old.go" || got[0].Turn != "turn-2" || got[0].Added != 8 || got[0].Removed != 3 || got[1].Path != "pkg/new.go" {
		t.Fatalf("clean worktree checkpoint fallback = %+v", got)
	}

	// Shared main worktree -> ignores other sessions' live Git changes and uses this session's checkpoints.
	p.owner.Main = true
	p.data.Changes = []viewmodel.FileChange{{Path: "other_session.go", Added: 99, Removed: 0}}
	got = p.overviewChanges(sessionID)
	if len(got) != 2 || got[0].Path != "pkg/old.go" || got[1].Path != "pkg/new.go" {
		t.Fatalf("main worktree leaked unrelated git changes = %+v", got)
	}
}

func TestOverviewThumbnailRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		session := protocol.SessionID{1}
		r.conversationSeen = map[protocol.SessionID]bool{session: true}
		read := r.overviewReadFor(session)
		source.image = cardPNG(t, 160, 96)
		reads := map[string]int{}
		failures := map[string]protocol.ErrorCode{}
		respond := source.handle
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "download_file" {
				return respond(req)
			}
			in, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
			reads[in.Path]++
			if code := failures[in.Path]; code != "" {
				return link.Response{Fault: &protocol.Fault{Code: code, Message: "picture unavailable"}}, true
			}
			d := cardThumbnailDownload(in.Worktree, in.Path, protocol.StreamID{1}, source.image)
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: d}}, true
		}
		apply := func(delta bool, groups ...protocol.ConversationAssetsGroup) *overviewProjection {
			read.applyPage(protocol.ConversationAssetsPage{Groups: groups, Delta: delta}, false)
			return read.projectAssets(overviewDelivery{})
		}
		one, two := overviewFixtureAsset(2, "one.png"), overviewFixtureAsset(1, "two.png")
		p := apply(false, one, two)
		first, second := p.output[0].ID, p.output[1].ID
		resolve := func(id string) *conversation.Image {
			t.Helper()
			if p.byID[id] == nil {
				t.Fatalf("lost image identity %q", id)
			}
			return r.overviewThumbnail(read, session, p.byID[id], false)
		}
		resolve(first)
		resolve(second)
		// Both completions are queued, but neither has reached the UI yet.
		synctest.Wait()
		three := overviewFixtureAsset(3, "three.png")
		p = apply(true, three)
		settle()
		a, b := resolve(first), resolve(second)
		if a.Source == nil || b.Source == nil || reads["one.png"] != 1 || reads["two.png"] != 1 || reads["three.png"] != 0 {
			t.Fatalf("delta cancelled in-flight reads or eagerly loaded a tile: %v", reads)
		}
		third := p.output[0].ID
		resolve(third)
		settle()
		c := resolve(third)
		if c.Source == nil || reads["three.png"] != 1 {
			t.Fatal("new thumbnail did not load")
		}
		r.pruneAttachmentImages()
		pixels := r.retainedThumbnailPixels()
		// Stable cards only resolve again when their own signal changes.
		watch := func(id string) *ui.Signal[uint64] {
			key := read.thumbnails[overviewThumbnailKey{id, false}].key
			cache := r.attachments.imageSessions[session.String()]
			tile := &attachmentVisibility{readers: 1, revision: ui.NewSignal(uint64(0))}
			cache.ctx.(*attachmentSession).tiles[key] = tile
			return tile.revision
		}
		changed, neighbor := watch(first), watch(second)
		p = apply(false, three, one, two)
		if resolve(first).Source != a.Source || resolve(second).Source != b.Source || resolve(third).Source != c.Source || r.retainedThumbnailPixels() != pixels {
			t.Fatal("full refresh discarded unchanged pixels")
		}
		p = apply(true, overviewFixtureAsset(4, "notes.md"))
		if resolve(first).Source != a.Source || resolve(second).Source != b.Source || resolve(third).Source != c.Source {
			t.Fatal("non-image publication flashed existing thumbnails")
		}
		source.image = cardPNG(t, 144, 90)
		updated := overviewFixtureAsset(5, "one.png")
		p = apply(true, updated)
		if changed.Peek() != 1 || neighbor.Peek() != 0 {
			t.Fatalf("republication signaled changed=%d neighbor=%d", changed.Peek(), neighbor.Peek())
		}
		if resolve(first).Source != nil || resolve(second).Source != b.Source || resolve(third).Source != c.Source {
			t.Fatal("republication did not invalidate exactly the changed file")
		}
		settle()
		fresh := resolve(first)
		if fresh.Source == nil || fresh.Width != 144 || reads["one.png"] != 2 || reads["two.png"] != 1 || reads["three.png"] != 1 {
			t.Fatalf("incorrect refresh: %+v reads=%v", fresh, reads)
		}
		p = apply(false, updated, two)
		if w, _ := ui.ImageSize(c.Source); w != 0 || len(read.thumbnails) != 2 || resolve(first).Source != fresh.Source || resolve(second).Source != b.Source {
			t.Fatal("removal retained the deleted tile or discarded its neighbors")
		}

		// Even with the same path and cache key, a late completion must not
		// satisfy a more recent publication.
		p = apply(true, overviewFixtureAsset(6, "one.png"))
		resolve(first)
		synctest.Wait()
		p = apply(true, overviewFixtureAsset(7, "one.png"))
		settle()
		source.image = cardPNG(t, 120, 80)
		if resolve(first).Source != nil {
			t.Fatal("superseded file read repopulated the tile")
		}
		settle()
		if got := resolve(first); got.Source == nil || got.Width != 120 || reads["one.png"] != 4 {
			t.Fatalf("replacement after late completion: %+v reads=%v", got, reads)
		}

		failures["three.png"] = protocol.ErrorCodeNotFound
		p = apply(false, three, two)
		resolve(third)
		settle()
		if !resolve(third).Missing {
			t.Fatal("missing image was not marked unavailable")
		}
		retry := watch(third)
		failures["three.png"] = protocol.ErrorCodeInternal
		p = apply(true)
		resolve(third)
		settle()
		if reads["three.png"] != 2 {
			t.Fatal("empty delta or repeated frame retried a missing tile")
		}
		if retry.Peek() != 0 {
			t.Fatal("empty delta signaled a retry")
		}
		p = apply(true, overviewFixtureAsset(8, "notes.md"))
		if retry.Peek() != 1 || neighbor.Peek() != 0 {
			t.Fatal("head refresh should wake only the unavailable tile")
		}
		resolve(third)
		settle()
		delete(failures, "three.png")
		resolve(third)
		settle()
		if reads["three.png"] != 3 {
			t.Fatal("nonempty delta should allow exactly one retry")
		}
		p = apply(false, three, two)
		resolve(third)
		settle()
		if resolve(third).Source == nil || reads["three.png"] != 4 || resolve(second).Source != b.Source || reads["two.png"] != 1 {
			t.Fatalf("full refresh did not recover just the failed tile: %v", reads)
		}
		read.cancelRead()
		if r.retainedThumbnailPixels() != 0 || len(read.thumbnails) != 0 {
			t.Fatal("closing retained gallery resources")
		}
	})
}

func TestOverviewThumbnailIdentity(t *testing.T) {
	group := overviewFixtureAsset(1, "same.png")
	group.Turn = protocol.TurnID{1}
	other := group
	other.Worktree, other.Sequence = protocol.WorktreeID{2}, 2
	next := group
	next.Turn, next.Sequence = protocol.TurnID{2}, 3
	rows := overviewAssets([]protocol.ConversationAssetsGroup{next, other, group})
	if len(rows) != 3 || rows[0].view.ID == rows[2].view.ID || rows[1].view.ID == rows[2].view.ID ||
		rows[0].publication != 3 || rows[1].publication != 2 || rows[2].publication != 3 {
		t.Fatal("file identity must distinguish turns but share publications only within a worktree")
	}
}

func TestOverviewThumbnailRevision(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		session := protocol.SessionID{1}
		r.conversationSeen = map[protocol.SessionID]bool{session: true}
		read := r.overviewReadFor(session)
		group := overviewFixtureAsset(1, "picture.png")
		file := group.Items[0]
		attachment := protocol.Attachment{ID: protocol.AttachmentID{1}, Spec: protocol.AttachmentSpec{
			Name: "picture.png", MediaType: "image/png", Worktree: group.Worktree,
		}}
		respond := source.handle
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "download_attachment" && req.Command.Kind != "download_image" {
				return respond(req)
			}
			d := protocol.AttachmentDownload{Stream: protocol.StreamID{1}, Attachment: attachment}
			return link.Response{Output: protocol.Output{Kind: "attachment_download", Data: d}}, true
		}
		apply := func(width int, reorder bool) *overviewProjection {
			source.image = cardPNG(t, width, 80)
			d := cardThumbnailDownload(group.Worktree, attachment.Spec.Name, protocol.StreamID{1}, source.image)
			attachment.Spec.Size, attachment.Spec.Revision = d.Size, d.Revision
			group.Items = []protocol.ConversationAssetsTarget{file, {Kind: "attachment", Data: attachment},
				{Kind: "image", Data: protocol.ConversationImage{Entry: "entry", Attachment: attachment}}}
			if reorder {
				group.Items[1], group.Items[2] = group.Items[2], group.Items[1]
			}
			read.applyPage(protocol.ConversationAssetsPage{Groups: []protocol.ConversationAssetsGroup{group}}, false)
			return read.projectAssets(overviewDelivery{})
		}
		p := apply(120, false)
		a, b := p.output[1].ID, p.output[2].ID
		load := func(id string) *conversation.Image { return r.overviewThumbnail(read, session, p.byID[id], false) }
		load(a)
		load(b)
		settle()
		x, y := load(a).Source, load(b).Source
		p = apply(120, true)
		if x == nil || y == nil || x == y || p.output[1].ID != b || p.output[2].ID != a || load(a).Source != x || load(b).Source != y {
			t.Fatal("item reorder changed attachment or conversation image identity")
		}
		p = apply(140, true)
		if load(a).Source != nil || load(b).Source != nil {
			t.Fatal("a new attachment revision reused old pixels")
		}
		settle()
		if load(a).Width != 140 || load(b).Width != 140 {
			t.Fatal("new revision did not load")
		}
		read.cancelRead()
	})
}

func TestOverviewThumbnailBoundToInventory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		session := protocol.SessionID{1}
		r.conversationSeen = map[protocol.SessionID]bool{session: true}
		picture := overviewFixtureAsset(2, "picture.png")
		picture.TimestampMs = time.Date(2026, 12, 14, 22, 18, 0, 0, time.Local).UnixMilli()
		rows := overviewAssets([]protocol.ConversationAssetsGroup{picture, overviewFixtureAsset(1, "note.md")})
		if rows[0].view.Time != "22:18" || rows[1].view.Time != "" {
			t.Fatalf("timestamps %v, %v", rows[0].view.Time, rows[1].view.Time)
		}
		source.image = cardPNG(t, 160, 96)
		reads := 0
		respond := source.handle
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "download_file" {
				return respond(request)
			}
			reads++
			input, ok := detail[protocol.CommandDownloadFilePayload](request.Command.Data)
			if !ok || input.Worktree != picture.Worktree || input.ThumbnailEdge != galleryThumbnailEdge || input.Path != "picture.png" {
				t.Errorf("thumbnail request: %+v", request.Command.Data)
			}
			body := cardThumbnailDownload(picture.Worktree, input.Path, protocol.StreamID{1}, source.image)
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: body}}, true
		}
		read := r.overviewReadFor(session)
		if r.overviewThumbnail(read, session, &rows[1], false) != nil || len(read.thumbnails) != 0 {
			t.Fatal("a non-image requested a thumbnail")
		}
		r.overviewThumbnail(read, session, &rows[0], false)
		settle()
		got := r.overviewThumbnail(read, session, &rows[0], false)
		if got == nil || got.Width != 160 || got.Height != 96 || got.Source == nil || reads != 1 {
			t.Fatalf("thumbnail=%+v reads=%d", got, reads)
		}
		read.cancelRead()
		r.pruneAttachmentImages()
		r.pruneAttachmentImages()
		if _, ok := r.attachments.files[attachmentKey(session.String(), got.ID)]; ok || len(read.thumbnails) != 0 || r.retainedThumbnailPixels() != 0 {
			t.Fatal("closing the overview retained the thumbnail or its descriptor")
		}
	})
}

func BenchmarkSessionCheckpointOverview(b *testing.B) {
	session := protocol.SessionID{1}
	p := &workspaceProject{owner: protocol.Worktree{ID: protocol.WorktreeID{1}, Main: true}}
	cp := p.sessionCheckpoints(session)
	for i := range 128 {
		id := strconv.Itoa(i)
		cp.record(viewmodel.Checkpoint{ID: id})
		cp.recordChanges(id, []conversation.ChangedFile{{Path: "main.go", Added: 1}})
		cp.files[id] = []protocol.ConversationCheckpointFile{{Worktree: p.owner.ID, Path: "main.go"}}
	}
	b.ReportAllocs()
	for b.Loop() {
		changes := p.overviewChanges(session)
		if len(changes) != 1 || changes[0].Added != 128 {
			b.Fatal("incorrect checkpoint aggregation")
		}
	}
}

// A docked panel can reopen from the header's existing publication, without
// a new conversation frame between the close and the first visible tiles.
func TestOverviewReopenWithoutPublication(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, cv, id := cacheTestRuntime(t)
		state := cacheTestFrame(t, r, cv, id)
		r.initAttachments()
		defer r.closeAttachments()
		read := r.overviewReadFor(id)
		read.loaded, read.loadedRevision, read.loadedInventory = true, state.Snapshot.Page.Revision, state.InventoryVersion
		read.revision, read.inventory = read.loadedRevision, read.loadedInventory
		read.groups = []protocol.ConversationAssetsGroup{overviewFixtureAsset(2, "two.png")}
		read.before = new(uint64(2))
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "list_conversation_assets" {
				return link.Response{}, false
			}
			return link.Response{Output: protocol.Output{Kind: "conversation_assets", Data: protocol.ConversationAssetsPage{Session: id, Revision: read.revision, Groups: []protocol.ConversationAssetsGroup{overviewFixtureAsset(1, "one.png")}}}}, true
		}
		view := r.sessionOverview(nil, cv)
		key := view.Output[0].ID
		initial := len(r.attachments.files)
		for i := range 3 {
			view.Opened(true)
			if view.ResolveThumbnail(key, false) == nil {
				t.Fatalf("opening %d lost the current thumbnail", i+1)
			}
			if i == 2 {
				break
			}
			view.Opened(false)
			if len(r.attachments.files) != initial || view.ResolveThumbnail(key, false) != nil {
				t.Fatal("closed gallery still owns a reader")
			}
		}
		view.Load(true)
		r.workers.Wait()
		applyOverviewCallbacks(r, nil)
		if len(read.groups) != 2 || view.ResolveThumbnail(key, false) != nil {
			t.Fatal("reopened inventory did not page or invalidate old callbacks")
		}
		view.Opened(false)
	})
}
