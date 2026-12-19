//go:build mygo1

package live

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"weak"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// All rounds share one immutable inventory and one window. Closing a tab must
// release the presentation even when the Node still lists the delegated session.
func childPanelFixture(t *testing.T, n, rounds int) (*liveWorkspaceBenchmarkTransport, []protocol.SessionID) {
	node, template := liveChildFixture()
	node.Worktrees[0].Path = t.TempDir()
	parent, session := node.Sessions[0], node.Sessions[1]
	node.Sessions = nil
	transport := &liveWorkspaceBenchmarkTransport{conversations: make(map[protocol.SessionID]protocol.ConversationSnapshot)}
	var parents []protocol.SessionID
	for round := range rounds {
		parent.ID = protocol.SessionID{1, byte(round)}
		parents = append(parents, parent.ID)
		node.Sessions = append(node.Sessions, parent)
		history := template
		run := template.Page.Runs[0]
		run.Session, run.Turn, run.Status = parent.ID, protocol.TurnID(parent.ID), protocol.ConversationStatusCompleted
		history.Page.Session, history.Page.Runs = parent.ID, []protocol.ConversationRun{run}
		question := cacheTestPage(parent.ID, 1, fmt.Sprintf("Delegate round %d", round)).Entries[0]
		question.Turn = run.Turn
		history.Page.Children, history.Page.Entries = nil, []protocol.ConversationEntry{question}
		for i := range n {
			id := protocol.SessionID{2, byte(round), byte(i), byte(i >> 8)}
			entry := template.Page.Entries[0]
			entry.ID, entry.Sequence, entry.Turn = fmt.Sprintf("spawn-%d", i), uint64(i+2), run.Turn
			child := template.Page.Children[0]
			call := entry.Parts[0].Data.(protocol.ConversationPartToolCallPayload)
			call.Summary = &protocol.ToolDetailSummary{Title: new(fmt.Sprintf("Agent %d", i))}
			entry.Parts = []protocol.ConversationPart{{Kind: "tool_call", Data: call}}
			child.Origin.Session, child.Origin.Turn, child.Origin.Entry = parent.ID, run.Turn, entry.ID
			session.ID, session.Delegation = id, new(new(child.Origin))
			node.Sessions = append(node.Sessions, session)
			chat := protocol.DefaultConversationSnapshot()
			chat.Node, chat.Page = node.Node, cacheTestPage(id, 1, childPanelMarker(id))
			chat.Page.Runs[0].Worktree, chat.Page.Runs[0].Turn = session.Worktree, protocol.TurnID(id)
			for j := range chat.Page.Entries {
				chat.Page.Entries[j].Turn = protocol.TurnID(id)
			}
			chat.Page.Runs[0].Sequence = uint64(i + 2)
			child.Run = chat.Page.Runs[0]
			transport.conversations[id] = chat
			history.Page.Entries = append(history.Page.Entries, entry)
			history.Page.Children = append(history.Page.Children, child)
		}
		transport.conversations[parent.ID] = history
	}
	transport.snapshot = node
	return transport, parents
}

func childPanelMarker(id protocol.SessionID) string {
	return fmt.Sprintf("Transcript-%d-%d", id[1], int(id[2])+int(id[3])<<8)
}

type childPanelRefs struct {
	views     []weak.Pointer[viewmodel.Conversation]
	composers []weak.Pointer[composer.State]
	feeds     []weak.Pointer[conversationFeed]
	layouts   []weak.Pointer[conversation.TranscriptPosition]
}

func childPanelLive[T any](refs []weak.Pointer[T]) int {
	live := 0
	for _, ref := range refs {
		if ref.Value() != nil {
			live++
		}
	}
	return live
}

// For a longer run, set SAILRY_CHILD_TABS=128 SAILRY_CHILD_ROUNDS=4
// SAILRY_CHILD_PASSES=3. Each pass visits all tabs in one populated strip.
func TestChildPanelStress(t *testing.T) {
	size := func(key string, fallback, limit int) int {
		if value := os.Getenv(key); value != "" {
			n, err := strconv.Atoi(value)
			if err != nil || n < 2 || n > limit {
				t.Fatalf("%s must be between 2 and %d", key, limit)
			}
			return n
		}
		return fallback
	}
	n := size("SAILRY_CHILD_TABS", 6, 1024)
	rounds := size("SAILRY_CHILD_ROUNDS", 2, 255)
	passes := size("SAILRY_CHILD_PASSES", 2, 100)
	// Keep the number of distinct sessions fixed when checking for leaks.
	// The normal stress test still exercises new parent and child IDs.
	memoryStress := os.Getenv("SAILRY_MEMORY_STRESS") != ""
	inventory := rounds
	if memoryStress {
		inventory = 2
	}
	source, parents := childPanelFixture(t, n, inventory)
	controller := client.New(source)
	defer controller.Close()
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err := NewWithPreferences(t.Context(), controller, preferences.Open(t.TempDir()+"/preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	app := r.App
	app.Effects = false
	prefs := app.Prefs()
	prefs.NavOpen, prefs.PanelOpen, prefs.OverviewHidden = false, false, true
	app.SetPrefs(prefs)
	tester := uitest.New(app.View, 1440, 880, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	defer tester.Close()
	frame := func() {
		tester.Advance(time.Second / 60)
		tester.Frame()
	}
	settle := func(label string, ready func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			frame()
			if ready() {
				return
			}
			runtime.Gosched()
		}
		for id, copy := range r.conversationCache {
			t.Logf("session=%s connected=%v err=%v entries=%d", id, copy.state.Connected, copy.state.Err, len(copy.state.Snapshot.Page.Entries))
		}
		t.Fatalf("%s timed out: owner=%s active=%v tabs=%d feeds=%d views=%d texts=%.500q", label, app.PanelOwner(), app.Panel.Active, len(app.Panel.Tabs), len(r.conversationFeeds), len(r.childConversations), strings.Join(tester.Texts(), " "))
	}
	var refs childPanelRefs
	track := func(id protocol.SessionID) {
		refs.composers = append(refs.composers, weak.Make(app.DraftComposer(id.String())))
		refs.layouts = append(refs.layouts, weak.Make(app.Messages.List(id.String())))
		refs.views = append(refs.views, weak.Make(r.childConversations[id]))
		refs.feeds = append(refs.feeds, weak.Make(r.conversationFeeds[id]))
	}
	var baselineG int
	open := make([]time.Duration, 0, n*rounds)
	switches := make([]time.Duration, 0, n*rounds*passes)
	closes := make([]time.Duration, 0, n*rounds)
	measure := func(label string) uint64 {
		// The fixture records every request for assertions in other tests. Do
		// not count its unbounded log as part of the window's retained heap.
		source.mu.Lock()
		source.requests = nil
		source.mu.Unlock()
		// Tester stores every diagnostic since mount, unlike a real window.
		// Release only diagnostic strings and account for the slice storage
		// still held by the tester. Keep all app state live across the GCs.
		var recorder uint64
		if memoryStress {
			for _, entries := range [][]string{tester.Untracked(), tester.OwnedWrites(), tester.StaticEffects(), tester.StoreWrites()} {
				clear(entries)
				recorder += uint64(cap(entries)) * uint64(reflect.TypeFor[string]().Size())
			}
			// Remakes returns a capacity-clipped slice. Count only its used
			// records; the memory suite builds without the inspector.
			recorder += uint64(len(tester.Remakes())) * uint64(reflect.TypeFor[ui.Remake]().Size())
		}
		runtime.GC()
		runtime.GC()
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		views, composers := childPanelLive(refs.views), childPanelLive(refs.composers)
		feeds, layouts := childPanelLive(refs.feeds), childPanelLive(refs.layouts)
		g := runtime.NumGoroutine()
		if baselineG == 0 {
			baselineG = g
		}
		t.Logf("%s: heap=%d KiB objects=%d goroutines=%d tabs=%d scopes=%d parents=%d admitted=%d watches=%d feeds=%d cache=%d presentations=%d weak live views/composers/feeds/layouts=%d/%d/%d/%d",
			label, mem.HeapAlloc>>10, mem.HeapObjects, g, len(app.Panel.Tabs), len(r.teams.childScopes.tabs), len(r.teams.childParents), len(r.admittedSessions),
			len(r.conversationWatches), len(r.conversationFeeds), len(r.conversationCache), len(r.conversationPresentations), views, composers, feeds, layouts)
		if len(app.Panel.Tabs) == 0 && (views+composers+feeds+layouts != 0 || len(r.teams.childParents) != 0 || g > baselineG+4) {
			t.Errorf("%s: closed children retained resources (baseline goroutines=%d)", label, baselineG)
		}
		if recorder > mem.HeapAlloc {
			t.Fatalf("invalid tester storage: %d bytes for a %d-byte heap", recorder, mem.HeapAlloc)
		}
		if memoryStress {
			t.Logf("%s: tester log storage=%d KiB, remaining heap=%d KiB", label, recorder>>10, (mem.HeapAlloc-recorder)>>10)
		}
		return mem.HeapAlloc - recorder
	}
	var closedHeap []uint64
	for round := range rounds {
		parent := parents[round%len(parents)]
		owner := parent.String()
		children := source.conversations[parent].Page.Children
		app.OpenConversation(owner)
		r.App.Notify()
		settle("parent", func() bool {
			return app.PanelOwner() == owner && r.conversationCache[parent].state.Connected && len(app.Data.Find(owner).Turns) > 0
		})
		if round == 0 {
			measure("baseline")
		}
		visit := func(id protocol.SessionID, opening bool, count int) {
			t.Helper()
			tab := panel.Tab{Kind: panel.Subagent, ID: id.String()}
			marker := childPanelMarker(id)
			start := time.Now()
			if opening {
				r.openLiveChild(app.Data.Find(owner), tab.ID)
			} else {
				app.Panel.Show(tab)
			}
			app.Notify()
			settle(marker, func() bool { return app.Panel.Active == tab && tester.HasText(marker) })
			elapsed := time.Since(start)
			cv, comp, feed := r.childConversations[id], app.DraftComposer(tab.ID), r.conversationFeeds[id]
			scope := r.teams.childScopes.tabs[r.childTabKey(tab.ID)]
			if !app.PanelOpen || app.PanelOwner() != owner || len(app.Panel.Tabs) != count || len(r.teams.childScopes.tabs) != count ||
				scope.parent != parent || scope.target.Session.ID != id || r.teams.childParents[tab.ID] != parent ||
				cv == nil || cv.ID != tab.ID || len(cv.Turns) != 1 || cv.Turns[0].ID != protocol.TurnID(id).String() ||
				feed == nil || comp == nil || len(r.childConversations) != 1 || len(r.conversationFeeds) != 2 {
				t.Fatalf("%s: incorrect owner or mounts: owner=%s tabs=%d scopes=%d views=%d feeds=%d", marker, app.PanelOwner(), len(app.Panel.Tabs), len(r.teams.childScopes.tabs), len(r.childConversations), len(r.conversationFeeds))
			}
			if opening {
				open = append(open, elapsed)
			} else {
				switches = append(switches, elapsed)
			}
			track(id)
		}
		for i, child := range children {
			visit(child.Run.Session, true, i+1)
		}
		// Park a populated strip and restore it without re-opening its tabs.
		other := parents[(round+1)%len(parents)]
		app.OpenConversation(other.String())
		r.App.Notify()
		settle("park", func() bool { return r.conversationCache[other].state.Connected && app.PanelOwner() == other.String() })
		if len(app.Panel.Tabs) != 0 || len(app.ConversationTabs(owner)) != n || len(r.teams.childParents) != n || len(r.childConversations) != 0 {
			t.Fatal("parked children leaked into another parent or lost their grants")
		}
		app.OpenConversation(owner)
		r.App.Notify()
		last := children[n-1].Run.Session
		settle("restore", func() bool { return app.Panel.Active.ID == last.String() && tester.HasText(childPanelMarker(last)) })
		track(last)
		for range passes {
			for _, child := range children {
				visit(child.Run.Session, false, n)
			}
		}
		measure(fmt.Sprintf("round %d open", round+1))
		// Close background tabs first, then close the active tab to exercise
		// history fallback before closing the final remaining tab.
		order := slices.Clone(children)
		order[n-2], order[n-1] = order[n-1], order[n-2]
		for i, child := range order {
			tab := panel.Tab{Kind: panel.Subagent, ID: child.Run.Session.String()}
			start := time.Now()
			app.Panel.Close(tab)
			r.App.Notify()
			frame()
			closes = append(closes, time.Since(start))
			if i == n-2 {
				fallback := children[n-2].Run.Session
				settle("fallback", func() bool {
					return app.Panel.Active.ID == fallback.String() && tester.HasText(childPanelMarker(fallback))
				})
				track(fallback)
			}
			if app.HasPanelTab(tab) || app.DraftComposer(tab.ID) != nil || len(r.teams.childScopes.tabs) != n-i-1 || len(r.teams.childParents) != n-i-1 ||
				i < n-2 && app.Panel.Active.ID != last.String() {
				t.Fatalf("closed tab %v retained or displaced active tab: active=%v scopes=%d", tab, app.Panel.Active, len(r.teams.childScopes.tabs))
			}
		}
		settle("release", func() bool {
			for _, child := range children {
				if _, ok := controller.ConversationView(child.Run.Session, client.ConversationState{}); ok {
					return false
				}
			}
			return true
		})
		for range 4 {
			frame()
		}
		closedHeap = append(closedHeap, measure(fmt.Sprintf("round %d closed", round+1)))
		if len(r.queueHalts) != 0 || len(r.usageFailed) != 0 || len(r.composerCatalogs) > 1 {
			t.Fatalf("inactive state retained: halts=%d failures=%d catalogs=%d", len(r.queueHalts), len(r.usageFailed), len(r.composerCatalogs))
		}
		// Profile while the same window and inventory remain live, not after
		// test teardown. Compare the first and last rounds with pprof -base.
		if dir := os.Getenv("SAILRY_CHILD_HEAP_DIR"); dir != "" && (round == 0 || round == rounds-1) {
			file, err := os.CreateTemp(filepath.Clean(dir), fmt.Sprintf("closed-%d-*.pprof", round+1))
			if err != nil {
				t.Fatal(err)
			}
			err = pprof.WriteHeapProfile(file)
			if closeErr := file.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("post-close heap profile: %s", file.Name())
		}
		for _, feed := range r.pluginStatus {
			if id := feed.scope.Session; id != nil && *id != parent {
				t.Fatalf("closed child retained plugin status for %s", id)
			}
		}
		refs = childPanelRefs{}
		if app.PanelOpen || len(app.Panel.Tabs) != 0 || len(r.childConversations) != 0 || len(r.conversationWatches) != 1 ||
			len(r.conversationFeeds) != 1 || len(r.conversationCache) != 1 || len(r.conversationPresentations) != 1 {
			t.Fatal("expected only the parent to remain mounted after close")
		}
	}
	if len(closedHeap) >= 8 && memoryStress {
		// Skip the first warmup and tolerate individual noisy GC samples.
		first, last := slices.Min(closedHeap[1:4]), slices.Min(closedHeap[len(closedHeap)-3:])
		t.Logf("post-close heap growth=%d KiB", (int64(last)-int64(first))/1024)
		if last > first+(2<<20) {
			t.Errorf("post-close heap grew by more than 2 MiB across %d rounds", rounds)
		}
	}
	for label, samples := range map[string][]time.Duration{"open": open, "switch": switches, "close": closes} {
		slices.Sort(samples)
		t.Logf("%s n=%d p50=%v p95=%v max=%v", label, len(samples), samples[len(samples)/2], samples[(len(samples)*95-1)/100], samples[len(samples)-1])
	}
	runtime.KeepAlive(tester)
}
