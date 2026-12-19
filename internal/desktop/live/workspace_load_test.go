package live

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"weak"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// SAILRY_LOAD_N=6 SAILRY_LOAD_K=8 SAILRY_LOAD_TURNS=500 SAILRY_LOAD_ROUNDS=4 \
// go test ./internal/desktop/live -run '^$' -bench '^BenchmarkWorkspaceLoad$' -benchtime=1x -benchmem
// One op visits all N tabs ROUNDS times. K is the total number of parallel
// delegated sessions, distributed round-robin over the N parents. Use 1x for
// comparisons: new messages accumulate across ops. Timings include headless
// painting. switch = OpenConversation through the first Tester.Frame; ready =
// through the latest feed's frame. stream/commit include overlapping scroll.
func TestWorkspaceLoad(t *testing.T)      { runWorkspaceLoad(t, nil) }
func BenchmarkWorkspaceLoad(b *testing.B) { runWorkspaceLoad(b, b) }

// Rebuild the whole workspace with independent subscriptions. Unlike a live
// heap sample, weak references catch a retained runtime even when it is small.
func TestWorkspaceLoadRelease(t *testing.T) {
	cycles := loadSetting(t, "CYCLES", 0, 0, 100)
	if cycles == 0 {
		t.Skip("set SAILRY_LOAD_CYCLES to exercise full teardown")
	}
	for i := range cycles {
		var retired weak.Pointer[Runtime]
		var streams []weak.Pointer[loadStream]
		if !t.Run(fmt.Sprintf("cycle%d", i), func(t *testing.T) {
			f := runWorkspaceLoad(t, nil)
			retired = weak.Make(f.r)
			for _, s := range f.streams {
				streams = append(streams, weak.Make(s))
			}
		}) {
			return
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			runtime.GC()
			live := 0
			for _, s := range streams {
				if s.Value() != nil {
					live++
				}
			}
			if retired.Value() == nil && live == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("cycle %d retained runtime=%t, streams=%d", i, retired.Value() != nil, live)
			}
			time.Sleep(75 * time.Millisecond)
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		t.Logf("cycle=%d post-close heap=%.2f MiB goroutines=%d", i, float64(m.HeapAlloc)/(1<<20), runtime.NumGoroutine())
	}
}

func loadSetting(t testing.TB, key string, fallback, low, high int) int {
	t.Helper()
	key = "SAILRY_LOAD_" + key
	raw, set := os.LookupEnv(key)
	if !set {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < low || v > high {
		t.Fatalf("%s must be in [%d,%d]", key, low, high)
	}
	return v
}

type loadTransport struct {
	conversationTestTransport
	streams map[protocol.SessionID]*loadStream
}

type loadStream struct {
	initial      protocol.ConversationSnapshot
	sub          *conversationTestSubscription
	seq, entries uint64
	run          protocol.ConversationRun
}

func (s *loadTransport) Subscribe(ctx context.Context, topic protocol.Topic) (link.Subscription, error) {
	if topic.Kind != "conversation" {
		return s.conversationTestTransport.Subscribe(ctx, topic)
	}
	id, ok := detail[protocol.SessionID](topic.Data)
	if !ok || s.streams[id] == nil {
		return nil, fmt.Errorf("unknown load session %s", id)
	}
	return s.streams[id].sub, nil
}

func newLoadTransport(n, k, turns int) (*loadTransport, []*loadStream) {
	node, project, tree, provider := protocol.NodeID{1}, protocol.ProjectID{2}, protocol.WorktreeID{3}, protocol.ProviderID{4}
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model = provider, "fixture"
	inventory := protocol.DefaultSnapshot()
	inventory.Node = node
	inventory.Projects = []protocol.Project{{ID: project, Name: "Workspace load", Path: "/fixture"}}
	inventory.Worktrees = []protocol.Worktree{{ID: tree, Project: &project, Path: "/fixture", Main: true}}
	inventory.Providers = []protocol.ConversationProvider{{ID: provider, Revision: 1, Enabled: true, Models: []protocol.ConversationModel{{ID: "fixture"}}}}
	transport := &loadTransport{streams: make(map[protocol.SessionID]*loadStream)}
	var streams []*loadStream
	for i := range n + k {
		var id protocol.SessionID
		binary.BigEndian.PutUint64(id[:], uint64(i+1))
		session := protocol.Session{ID: id, Revision: 1, Project: &project, Worktree: tree, Config: config, Roles: protocol.DefaultRoleSnapshot(), Activity: protocol.ActivitySummary{Title: fmt.Sprintf("Conversation %d", i+1)}}
		s := &loadStream{initial: protocol.DefaultConversationSnapshot(), seq: 1, sub: &conversationTestSubscription{updates: make(chan protocol.Update, 1), closed: make(chan struct{})}}
		s.initial.Node, s.initial.Sequence = node, 1
		page := &s.initial.Page
		page.Session, page.Revision = id, 1
		history := turns
		if i >= n {
			history = 0
		}
		for j := 0; j <= history; j++ {
			var turn protocol.TurnID
			binary.BigEndian.PutUint64(turn[:], uint64(i+1))
			binary.BigEndian.PutUint64(turn[8:], uint64(j+1))
			start := int64(1_700_000_000_000 + j*2000)
			run := protocol.ConversationRun{Session: id, Turn: turn, Worktree: tree, Sequence: uint64(j + 1), Revision: 1, Kind: protocol.ConversationRunKindTask, Status: protocol.ConversationStatusRunning, StartedMs: &start}
			if j < history {
				run.Status, run.FinishedMs = protocol.ConversationStatusCompleted, new(start+1000)
			}
			if i >= n {
				run.Sequence = uint64(turns + i + 2)
			}
			page.Runs = append(page.Runs, run)
			s.run = run
			page.Entries = append(page.Entries, s.entry("user", "text", fmt.Sprintf("%s task %d", id, j)))
			if j < history {
				page.Entries = append(page.Entries, s.entry("assistant", "text", strings.Repeat("This workspace retains earlier results while new messages arrive. Keep the reading position stable during updates. ", 4)))
			}
		}
		if i >= n {
			parent := streams[(i-n)%n]
			call := protocol.DefaultConversationPartToolCallPayload()
			call.ID, call.Name, call.Summary = new(id.String()), "spawn_agent", &protocol.ToolDetailSummary{}
			spawn := parent.entry("assistant", "tool_call", call)
			origin := &protocol.Delegation{Session: parent.run.Session, Turn: parent.run.Turn, Entry: spawn.ID}
			session.Delegation = &origin
			p := &parent.initial.Page
			p.Entries = append(p.Entries, spawn)
			p.Children = append(p.Children, protocol.ConversationChild{Origin: *origin, Run: s.run})
		}
		inventory.Sessions = append(inventory.Sessions, session)
		transport.streams[id] = s
		streams = append(streams, s)
	}
	for _, s := range streams {
		s.sub.updates <- protocol.Update{Kind: "conversation_snapshot", Data: s.initial}
	}
	transport.snapshot = inventory
	return transport, streams
}

func (s *loadStream) entry(author, kind string, payload any) protocol.ConversationEntry {
	s.entries++
	return protocol.ConversationEntry{Turn: s.run.Turn, ID: fmt.Sprintf("%s/%d", s.run.Session, s.entries), Sequence: s.entries, Author: author, Parts: []protocol.ConversationPart{{Kind: kind, Data: payload}}}
}

func loadMarker(id protocol.SessionID, tick int) string { return fmt.Sprintf("%s output %d", id, tick) }

// Each producer owns a distinct ordered protocol stream. Do not race the UI
// model or mutate published snapshots. Phase boundaries prevent coalescing a
// whole tool lifetime into a single completed entry before it can be drawn.
func (s *loadStream) produce(ctx context.Context, tick int, commit bool) error {
	id, turn := s.run.Session, s.run.Turn
	marker := loadMarker(id, tick)
	callID := fmt.Sprintf("read-%d", tick)
	activity := "activity-" + callID
	var changes []protocol.ConversationChange
	add := func(kind string, data any) {
		changes = append(changes, protocol.ConversationChange{Kind: kind, Data: data})
	}
	if !commit {
		call := protocol.DefaultConversationPartToolCallPayload()
		call.ID, call.Name, call.Summary = &callID, "read_file", &protocol.ToolDetailSummary{}
		add("entry", s.entry("assistant", "tool_call", call))
		raw := json.RawMessage(fmt.Sprintf(`{"type":"tool_started","id":"%s","name":"read_file"}`, callID))
		add("delta", protocol.ConversationDraft{Turn: turn, ID: activity, Author: "sailry", Parts: []protocol.ConversationPart{{Kind: "resource", Data: raw}}})
		for _, text := range []string{marker, " in progress"} {
			add("delta", protocol.ConversationDraft{Turn: turn, ID: fmt.Sprintf("%s/%d", id, s.entries+2), Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: text}}})
		}
	} else {
		add("hidden", protocol.ConversationChangeHiddenPayload{Turn: turn, ID: activity})
		result := protocol.DefaultConversationPartToolResultPayload()
		result.ID, result.Name, result.Summary = &callID, "read_file", &protocol.ToolDetailSummary{}
		add("entry", s.entry("tool", "tool_result", result))
		add("entry", s.entry("assistant", "text", marker+" complete"))
	}
	for _, change := range changes {
		s.seq++
		frame := protocol.ConversationFrame{Node: s.initial.Node, Session: id, Sequence: s.seq, Change: change}
		select {
		case s.sub.updates <- protocol.Update{Kind: "conversation_frame", Data: frame}:
		case <-s.sub.closed:
			return fmt.Errorf("stream %s closed at %d", id, s.seq)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

type loadWorkspace struct {
	t       testing.TB
	r       *Runtime
	ui      *ui.Tester
	wake    chan struct{}
	streams []*loadStream
	latency map[string][]time.Duration
}

func newLoadWorkspace(t testing.TB, n, k, turns int) *loadWorkspace {
	t.Helper()
	source, streams := newLoadTransport(n, k, turns)
	c := client.New(source)
	if err := c.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	r, err := NewWithPreferences(t.Context(), c, preferences.Open(t.TempDir()+"/preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	f := &loadWorkspace{t: t, r: r, streams: streams, wake: make(chan struct{}, 1), latency: make(map[string][]time.Duration)}
	wake := func() {
		select {
		case f.wake <- struct{}{}:
		default:
		}
	}
	r.SetInvalidate(wake)
	// Keep Client reducers live in the background, not Runtime feeds. Each
	// switch must release the old presentation and mount the new one normally.
	for _, s := range streams {
		release, err := c.WatchConversation(t.Context(), s.run.Session, wake)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
	}
	f.checkSources(0)
	app := r.App
	app.Effects = false
	prefs := app.Prefs()
	prefs.NavOpen, prefs.PanelOpen, prefs.OverviewHidden = false, false, true
	app.SetPrefs(prefs)
	app.Hooks.BeforeFrame = func(*ui.Context) { r.beginConversationFrame() }
	app.Hooks.AfterFrame = func() {
		// Feed-only projections can mark rows between window frames. Reconcile
		// the mounted surfaces before sweeping, just as Runtime.afterFrame does.
		r.collectMountedSessions()
		r.finishFrame()
		r.finishConversationFrame()
	}
	app.OpenConversation(streams[0].run.Session.String())
	f.ui = mountFixtureWindow(t, app.View, 1440, 900, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
	f.drawUntil(streams[0])
	return f
}

func (f *loadWorkspace) checkSources(tick int) {
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	for _, s := range f.streams {
		id := s.run.Session
		var state client.ConversationState
		for {
			state, _ = f.r.controller.ConversationView(id, state)
			if state.Err != nil {
				f.t.Fatalf("session %s: %v", id, state.Err)
			}
			if state.Connected && state.Snapshot.Sequence == s.seq {
				break
			}
			select {
			case <-f.wake:
			case <-deadline.C:
				f.t.Fatalf("session %s stuck at %d, want %d", id, state.Snapshot.Sequence, s.seq)
			}
		}
		page := state.Snapshot.Page
		if page.Session != id || len(page.Entries) != len(s.initial.Page.Entries)+3*tick || len(state.Snapshot.Drafts) != 0 {
			f.t.Fatalf("session %s wrong source after %d ticks: %s entries=%d drafts=%d", id, tick, page.Session, len(page.Entries), len(state.Snapshot.Drafts))
		}
		for i := range tick {
			batch := page.Entries[len(s.initial.Page.Entries)+3*i:][:3]
			for j, kind := range []string{"tool_call", "tool_result", "text"} {
				e := batch[j]
				if e.Turn != s.run.Turn || e.ID != fmt.Sprintf("%s/%d", id, len(s.initial.Page.Entries)+3*i+j+1) || len(e.Parts) != 1 || e.Parts[0].Kind != kind {
					f.t.Fatalf("session %s tick=%d wrong %s entry: %s on %s", id, i+1, kind, e.ID, e.Turn)
				}
			}
			if batch[2].Parts[0].Data != loadMarker(id, i+1)+" complete" {
				f.t.Fatalf("session %s missing output %d", id, i+1)
			}
		}
	}
}

func (f *loadWorkspace) drawUntil(s *loadStream) {
	id := s.run.Session
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for {
		f.ui.Frame()
		state := f.r.conversationCache[id].state
		if state.Err != nil {
			f.t.Fatal(state.Err)
		}
		if state.Connected && !state.Loading && state.Snapshot.Sequence == s.seq {
			return
		}
		select {
		case <-f.wake:
			notifyWorkspaceSession(f.r.App, id.String())
		case <-time.After(time.Millisecond): // Allow the mounted window to service Context.Post.
		case <-deadline.C:
			f.t.Fatalf("draw %s stuck at %d, want %d selected=%s", id, state.Snapshot.Sequence, s.seq, f.r.App.Sidebar.Selected)
		}
	}
}

func (f *loadWorkspace) record(kind string, start time.Time) {
	f.latency[kind] = append(f.latency[kind], time.Since(start))
}

func (f *loadWorkspace) viewport() ui.Rect {
	var log ui.Rect
	for _, a := range f.ui.AccessAll() {
		if a.Role == ui.RoleLog && a.Bounds.W > 0 && a.Bounds.H > 0 {
			if log.W > 0 {
				f.t.Fatal("multiple visible transcripts")
			}
			log = a.Bounds
		}
	}
	if log.W == 0 {
		f.t.Fatal("missing transcript")
	}
	return log
}

func (f *loadWorkspace) checkView(s *loadStream, tick int, commit bool) {
	id := s.run.Session.String()
	cv := f.r.App.SelectedConversation()
	if cv == nil || cv.ID != id || len(cv.Turns) != len(s.initial.Page.Runs) || len(f.r.conversationFeeds) != 1 {
		f.t.Fatalf("wrong active conversation or mounted feeds for %s", id)
	}
	last := cv.Turns[len(cv.Turns)-1]
	if last.ID != s.run.Turn.String() || last.User != fmt.Sprintf("%s task %d", id, len(cv.Turns)-1) {
		f.t.Fatalf("%s received turn %s / %s", id, last.ID, last.User)
	}
	children := make(map[string]string)
	for _, child := range s.initial.Page.Children {
		children[child.Run.Session.String()] = child.Run.Turn.String()
	}
	for _, block := range last.Reply.Blocks {
		for _, child := range block.Children {
			if turn, ok := children[child.ID]; !ok || turn != child.Turn || child.Status != conversation.ChildRunning {
				f.t.Fatalf("session %s has unexpected child %s turn=%s status=%v", id, child.ID, child.Turn, child.Status)
			}
			delete(children, child.ID)
		}
	}
	if len(children) != 0 {
		f.t.Fatalf("session %s missing children: %v", id, children)
	}
	if tick == 0 {
		return
	}
	wantCall := toolCallKey(fmt.Sprintf("%s/%d", id, len(s.initial.Page.Entries)+3*(tick-1)+1), 0)
	want := loadMarker(s.run.Session, tick)
	if commit {
		want += " complete"
	} else {
		want += " in progress"
	}
	var text, tool bool
	for _, block := range last.Reply.Blocks {
		if block.Kind == conversation.TextBlock && strings.Contains(block.Text, want) {
			text = true
		}
		for _, call := range block.Calls {
			if call.ID == wantCall && call.Name == "read_file" && call.Running != commit {
				tool = true
			}
		}
	}
	if !text || !tool || cv.Animating == commit {
		f.t.Fatalf("%s tick=%d commit=%v text=%v tool=%v animating=%v", id, tick, commit, text, tool, cv.Animating)
	}
}

func (f *loadWorkspace) update(s *loadStream, tick int, commit bool, scroll func()) {
	ctx, cancel := context.WithTimeout(f.t.Context(), 10*time.Second)
	defer cancel()
	start := time.Now()
	done := make(chan error, len(f.streams))
	for _, stream := range f.streams {
		go func() { done <- stream.produce(ctx, tick, commit) }()
	}
	scroll()
	for range f.streams {
		if err := <-done; err != nil {
			f.t.Fatal(err)
		}
	}
	notifyWorkspaceSession(f.r.App, s.run.Session.String())
	f.drawUntil(s)
	if commit {
		f.record("commit", start)
	} else {
		f.record("stream", start)
	}
	f.checkView(s, tick, commit)
}

func runWorkspaceLoad(t testing.TB, b *testing.B) *loadWorkspace {
	n := loadSetting(t, "N", 3, 2, 64)
	k := loadSetting(t, "K", 3, 0, 1024)
	turns := loadSetting(t, "TURNS", 48, 24, 100000)
	rounds := loadSetting(t, "ROUNDS", 2, 2, 10000)
	f := newLoadWorkspace(t, n, k, turns)
	app := f.r.App
	type place struct {
		first, last int
		turn        string
	}
	saved := make(map[string]place)
	// Warm the live tail with a visible draft and a completed result before
	// timing updates while reading older rows. Do not pre-mount other tabs.
	first := f.streams[0]
	for _, commit := range []bool{false, true} {
		f.update(first, 1, commit, f.ui.Frame)
		f.ui.Advance(time.Second)
		f.ui.Frame()
		list := app.Messages.List(first.run.Session.String())
		if _, last := list.Visible(); last != turns || !list.AtEnd() {
			t.Fatalf("live tail not visible: last=%d want=%d commit=%t", last, turns, commit)
		}
	}
	clear(f.latency)
	tick := 1
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if b != nil {
		b.ReportAllocs()
		b.ResetTimer()
	}
	for b == nil || b.Loop() {
		for range n * rounds {
			s := f.streams[tick%n]
			id := s.run.Session.String()
			previous := app.SelectedConversation()
			start := time.Now()
			app.OpenConversation(id)
			notifyWindow(app)
			f.ui.Frame()
			f.record("switch", start)
			f.drawUntil(s)
			f.record("ready", start)
			f.checkView(s, tick, true)
			if len(previous.Turns) != 0 {
				t.Fatalf("retained background rows for %s", previous.ID)
			}
			f.ui.Advance(time.Second)
			f.ui.Frame()
			log := f.viewport()
			list := app.Messages.List(id)
			position := func() place {
				first, last := list.Visible()
				cv := app.SelectedConversation()
				if first < 0 || last < first || last >= len(cv.Turns) {
					t.Fatalf("%s invalid viewport %d..%d", id, first, last)
				}
				return place{first, last, cv.Turns[first].ID}
			}
			if want, ok := saved[id]; ok {
				if got := position(); got != want {
					t.Fatalf("%s tick=%d restored %+v, want %+v", id, tick, got, want)
				}
			} else {
				list.ScrollTo(turns/3+((tick-1)%n)*turns/(3*n), workspaceCenter)
				f.ui.Frame()
			}
			tick++
			for _, commit := range []bool{false, true} {
				old := position()
				dy := float32(-420)
				if commit {
					dy = -dy
				}
				f.update(s, tick, commit, func() {
					start := time.Now()
					scrollWorkspace(f.ui, log.X+log.W/2, log.Y+log.H/3, dy)
					f.record("scroll", start)
				})
				f.ui.Advance(time.Second)
				f.ui.Frame()
				got := position()
				if dy < 0 && got.first >= old.first || dy > 0 && got.first <= old.first || list.AtEnd() {
					t.Fatalf("%s tick=%d scroll %g: %+v -> %+v", id, tick, dy, old, got)
				}
				saved[id] = got
			}
		}
		if b == nil {
			break
		}
	}
	runtime.ReadMemStats(&after)
	f.checkSources(tick)
	visits := tick - 1 // exclude warm-up
	t.Logf("N=%d K=%d turns=%d visits=%d entries_added=%d allocated=%.2f MiB mallocs=%d heap=%.2f->%.2f MiB GC=%d", n, k, turns, visits, 3*visits*(n+k),
		float64(after.TotalAlloc-before.TotalAlloc)/(1<<20), after.Mallocs-before.Mallocs, float64(before.HeapAlloc)/(1<<20), float64(after.HeapAlloc)/(1<<20), after.NumGC-before.NumGC)
	if b != nil {
		b.ReportMetric(float64(after.HeapAlloc)/(1<<20), "heap-end-MiB")
		b.ReportMetric(float64(after.TotalAlloc-before.TotalAlloc)/float64(visits), "B/visit")
	}
	for _, name := range []string{"switch", "ready", "scroll", "stream", "commit"} {
		samples := f.latency[name]
		slices.Sort(samples)
		q := func(p int) time.Duration { return samples[(len(samples)*p-1)/100] }
		t.Logf("%s n=%d p50=%v p95=%v p99=%v max=%v", name, len(samples), q(50), q(95), q(99), q(100))
		if b != nil {
			for _, p := range []int{50, 95, 99} {
				b.ReportMetric(float64(q(p).Nanoseconds())/1e6, fmt.Sprintf("%s-p%d-ms", name, p))
			}
		}
	}
	return f
}
