//go:build mygo1

package live

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func pointer[T any](v T) *T { return &v }

// meterStatistics are a session's statistics after two turns, the second
// retried, on a model with a compaction budget.
func meterStatistics() *protocol.ConversationStatistics {
	s := protocol.DefaultConversationStatistics()
	s.Turns, s.Responses = 2, 3
	s.Usage = &protocol.ConversationUsage{Input: 102_700, Output: 222, CachedInput: 51_350}
	s.Observations.CacheRead = &s.Usage.CachedInput
	s.ContextTokens, s.ContextLimit, s.ContextModel = pointer(uint64(47_200)), pointer(uint32(1_000_000)), pointer("sonnet")
	s.Budget = &protocol.ConversationCompactionBudget{Model: "sonnet", ContextLimit: 1_000_000, TriggerTokens: 800_000, OutputReserve: 128_000}
	s.Cost = &protocol.UsageCost{UsdMicros: 141_234, Responses: 3}
	s.Generation = &protocol.UsageGeneration{ElapsedUs: 2_000_000, OutputTokens: 40, Responses: 1}
	s.Throughput = &protocol.UsageGeneration{ElapsedUs: 12_000_000, OutputTokens: 222, Responses: 3}
	s.Observations.Tools = map[string]uint64{"plugin_0123456789abcdef_read": 2, "read": 1, "mcp_search_0123456789abcdef01234567": 1}
	s.Observations.Phases.WaitingUs = pointer(uint64(1_000))
	request := func(turn byte, index, input uint64) protocol.ConversationObservationRequest {
		r := protocol.DefaultConversationObservationRequest()
		r.Turn, r.TurnIndex, r.Model = protocol.TurnID{turn}, pointer(index), "sonnet"
		attempt := protocol.DefaultConversationObservationAttempt()
		attempt.Usage = &protocol.ConversationUsage{Input: input}
		attempt.Categories = []protocol.ConversationObservationCategory{{Kind: "system", Tokens: pointer(uint64(10))}}
		r.Attempts = []protocol.ConversationObservationAttempt{attempt}
		return r
	}
	unplaced := request(3, 0, 45_000)
	unplaced.TurnIndex = nil
	last := unplaced.Attempts[0]
	last.CacheReported, last.Usage.CachedInput = true, 27_000
	unplaced.Attempts = append(request(3, 0, 5).Attempts, last)
	s.Observations.Recent = []protocol.ConversationObservationRequest{request(2, 2, 30), request(1, 1, 20), request(2, 2, 47), unplaced}
	return &s
}

// The meter reads the occupancy against the session's own budget, each
// turn's latest request, tools by their own names and the priced cost.
func TestContextStats(t *testing.T) {
	d := contextStats(meterStatistics(), "sonnet", 200_000, false)
	if d.Tokens == nil || *d.Tokens != 47_200 || d.Limit != 1_000_000 || d.Threshold != 800_000 || d.Reserve != 128_000 {
		t.Fatalf("occupancy %v of %d, line %d, reserve %d", d.Tokens, d.Limit, d.Threshold, d.Reserve)
	}
	if len(d.Steps) != 2 || d.Steps[0].Step != 1 || *d.Steps[1].Tokens != 47 {
		t.Errorf("steps %+v, want turn 1 then turn 2's latest request", d.Steps)
	}
	if d.Parts[0].Key != "meter_system" || *d.Parts[0].Tokens != 20 {
		t.Errorf("system across the steps is %+v, want 20", d.Parts[0])
	}
	if len(d.Tools) != 2 || d.Tools[0].Name != "read" || d.Tools[0].Count != 3 || d.Tools[1].Name != "mcp_search" || *d.ToolCalls != 4 {
		t.Errorf("tools %+v (%d calls), want read 3 then mcp_search 1", d.Tools, *d.ToolCalls)
	}
	// An MCP tool reads as its calls show it, by server and tool.
	alias := mcp.Alias("github", "github", "actions_list")
	if name, shown := contextToolName(alias), mcp.Display("github", "actions_list").Label; name != shown {
		t.Errorf("meter names %s %q, its calls %q", alias, name, shown)
	}
	if d.Cost != "0.14" {
		t.Errorf("cost %q, want 0.14", d.Cost)
	}
}

// Another model chosen since the last request leaves its occupancy behind:
// the chosen model's window, unmeasured. A partly priced session has no cost.
func TestContextStatsModelChanged(t *testing.T) {
	s := meterStatistics()
	s.Cost.Responses = 2
	d := contextStats(s, "opus", 200_000, false)
	if d.Tokens != nil || d.Limit != 200_000 || d.Model != "opus" || d.Threshold != 0 {
		t.Errorf("after a change: %v of %d on %q, line %d", d.Tokens, d.Limit, d.Model, d.Threshold)
	}
	if d.Cost != "" {
		t.Errorf("a partly priced session costs %q", d.Cost)
	}
	if empty := contextStats(nil, "opus", 200_000, true); empty.Tokens != nil || empty.Limit != 200_000 || !empty.Compacting {
		t.Errorf("without statistics: %+v", empty)
	}
}

func TestContextStatsUnknownCacheUsage(t *testing.T) {
	s := meterStatistics()
	last := &s.Observations.Recent[3].Attempts[1]
	last.Usage.CachedInput = 0
	latest := contextStats(s, "sonnet", 0, false)
	if latest.CurrentCached == nil || *latest.CurrentCached != 0 {
		t.Fatalf("reported zero cache reads = %v", latest.CurrentCached)
	}

	last.CacheReported = false
	s.Observations.CacheRead = nil
	unknown := contextStats(s, "sonnet", 0, false)
	if unknown.CurrentInput == nil || *unknown.CurrentInput != 45_000 || unknown.CurrentCached != nil || unknown.Cached != nil {
		t.Fatalf("unreported cache reads: %+v", unknown)
	}

	last.Usage = nil
	s.Observations.CacheRead = &s.Usage.CachedInput
	s.IncompleteTokenResponses = 1
	partial := contextStats(s, "sonnet", 0, false)
	if !partial.PartialTokens || partial.CurrentInput != nil || partial.CurrentCached != nil || partial.Cached != nil || partial.Input == nil || *partial.Input != 102_700 {
		t.Fatalf("incomplete token coverage: %+v", partial)
	}
}

func TestContextStatsPreviousRequestCache(t *testing.T) {
	s := meterStatistics()
	recent := s.Observations.Recent
	previous := &recent[len(recent)-2]
	previous.Attempts = []protocol.ConversationObservationAttempt{
		{CacheReported: true, Usage: &protocol.ConversationUsage{Input: 100, CachedInput: 80}},
		{CacheReported: true, Usage: &protocol.ConversationUsage{Input: 200, CachedInput: 50}},
	}
	recent[1].Attempts = previous.Attempts[:1]
	d := contextStats(s, "sonnet", 0, false)
	if d.PreviousCacheRate == nil || *d.PreviousCacheRate != 25 || d.CurrentCached == nil || *d.CurrentCached != 27_000 || d.Cached == nil || *d.Cached != 51_350 {
		t.Fatalf("expected separate previous, current and session measurements: %+v", d)
	}
	for _, last := range []protocol.ConversationObservationAttempt{
		{Usage: &protocol.ConversationUsage{Input: 100}},
		{CacheReported: true, Usage: &protocol.ConversationUsage{}},
		{CacheReported: true, Usage: &protocol.ConversationUsage{Input: 10, CachedInput: 11}},
		{CacheReported: true},
	} {
		previous.Attempts[1] = last
		if contextStats(s, "sonnet", 0, false).PreviousCacheRate != nil {
			t.Errorf("invalid previous request fell back to an earlier measurement: %+v", last)
		}
	}
	s.Observations.Recent = recent[len(recent)-1:]
	if contextStats(s, "sonnet", 0, false).PreviousCacheRate != nil {
		t.Fatal("used an attempt within a single request as a previous request")
	}
}

func TestContextMeterFollowsConversationUpdates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inventory, history := liveChildFixture()
		stats := meterStatistics()
		stats.ContextTokens = pointer(uint64(790_000))
		inventory.Sessions[0].Config.Model = *stats.ContextModel
		history.Statistics = stats
		id := history.Page.Session
		fixture, source, _ := childTestRuntime(t, inventory, history)
		r, err := NewWithPreferences(t.Context(), fixture.controller, preferences.Open(filepath.Join(t.TempDir(), "preferences.json")))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		tester := uitest.New(func(c *ui.Context) {
			theme.Apply(c, "", theme.Dark)
			cv := r.App.Data.Find(id.String())
			comp := r.App.Composer(cv.ID)
			stats := ui.NewSignal[*conversation.ContextStats](nil)
			r.App.BindSession(cv.ID, func() {
				r.beginConversationFrame()
				r.conversation(c, cv, comp)
				stats.Set(r.composerCatalog(cv.ID).meter.stats)
				r.finishFrame()
				r.finishConversationFrame()
			})
			ui.Column().Style(style.Size(style.Fill), style.Justify(style.End), style.Align(style.End), style.Padding(24)).Children(func() {
				ui.DynamicOn(stats.Get, func(*conversation.ContextStats) {
					if comp.Indicator != nil {
						comp.Indicator(c)
					}
				})
			})
		}, 640, 400, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
		defer tester.Close()
		tester.Frame()
		wantState := func(key string) {
			t.Helper()
			synctest.Wait()
			r.takeSessionUpdate(id)
			r.App.NotifySession(id.String())
			tester.Frame()
			label := i18n.In("en", "meter_title") + " · " + i18n.In("en", key)
			if _, ok := tester.Find(label); !ok {
				t.Fatalf("missing context meter state %q in %+v", label, tester.AccessAll())
			}
		}
		sequence := history.Sequence
		apply := func(kind string, data any) {
			sequence++
			source.chat.updates <- protocol.Update{Kind: "conversation_frame", Data: protocol.ConversationFrame{
				Node: inventory.Node, Session: id, Sequence: sequence, Change: protocol.ConversationChange{Kind: kind, Data: data},
			}}
		}
		wantState("meter_state_near")
		if err := tester.Click(i18n.In("en", "meter_title") + " · " + i18n.In("en", "meter_state_near")); err != nil {
			t.Fatal(err)
		}
		for range 4 {
			tester.Advance(80 * time.Millisecond)
			tester.Frame()
		}
		for _, value := range []string{"Compacts at 800k", "Last request hit rate 60.0%"} {
			if !tester.HasText(value) {
				t.Errorf("missing cache usage %q in %q", value, tester.Texts())
			}
		}
		run := history.Page.Runs[0]
		draft := protocol.ConversationDraft{ID: "compaction", Turn: run.Turn, Author: "sailry", Parts: []protocol.ConversationPart{
			{Kind: "resource", Data: json.RawMessage(`{"type":"compacting","started_ms":1}`)},
		}}
		apply("delta", draft)
		wantState("meter_compacting")
		apply("entry", protocol.ConversationEntry{
			ID: draft.ID, Sequence: 2, Turn: run.Turn, Author: "system", Parts: []protocol.ConversationPart{{Kind: "compaction", Data: "Summary"}},
		})
		wantState("meter_state_near")

		draft.ID = "cancelled-compaction"
		apply("delta", draft)
		wantState("meter_compacting")
		run.Status, run.FinishedMs = protocol.ConversationStatusCancelled, pointer(int64(2))
		apply("run", run)
		wantState("meter_state_near")
	})
}

func TestContextStatsPairedLatency(t *testing.T) {
	s := meterStatistics()
	latency := &s.Observations.Latency
	latency.ResponseUs = pointer(uint64(19))
	latency.FirstTokenUs = pointer(uint64(100))
	latency.PairedResponseUs = pointer(uint64(37))
	latency.WaitingUs = pointer(uint64(0))
	d := contextStats(s, "sonnet", 200_000, false)
	if d.Response != latency.ResponseUs || d.FirstToken != latency.FirstTokenUs || d.PairedResponse != latency.PairedResponseUs || d.WaitingAfterResponse != latency.WaitingUs {
		t.Fatalf("latency projection differs from observations: %+v", d)
	}
}

func TestDesktopTPSUsesThroughput(t *testing.T) {
	s := meterStatistics()
	for _, tc := range []struct {
		name       string
		throughput *protocol.UsageGeneration
		want       *float64
	}{
		{name: "full elapsed", throughput: s.Throughput, want: pointer(18.5)},
		{name: "zero output", throughput: &protocol.UsageGeneration{ElapsedUs: 1_000_000, Responses: 1}, want: pointer(0.0)},
		{name: "legacy generation only"},
		{name: "zero elapsed", throughput: &protocol.UsageGeneration{OutputTokens: 222, Responses: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.Throughput = tc.throughput
			d := contextStats(s, "sonnet", 200_000, false)
			wantUsage := 0.0
			if tc.want == nil {
				if d.Speed != nil {
					t.Errorf("context TPS = %v, want unknown", *d.Speed)
				}
			} else {
				wantUsage = *tc.want
				if d.Speed == nil || *d.Speed != wantUsage {
					t.Errorf("context TPS = %v, want %v", d.Speed, wantUsage)
				}
			}
			if got := conversationUsage(s).Speed; got != wantUsage {
				t.Errorf("conversation TPS = %v, want %v", got, wantUsage)
			}
		})
	}
}

func TestContextStepTimingUsesSelectedAttempt(t *testing.T) {
	s := meterStatistics()
	request := &s.Observations.Recent[2]
	old, latest := request.Attempts[0], request.Attempts[0]
	old.FirstTokenUs, old.ElapsedUs = pointer(uint64(100_000)), pointer(uint64(500_000))
	old.Usage = &protocol.ConversationUsage{Output: 45}
	latest.ReasoningReported = true
	request.Attempts = []protocol.ConversationObservationAttempt{old, latest}

	usage := &protocol.ConversationUsage{Output: 1236, Reasoning: 236}
	first, elapsed := pointer(uint64(5_000_000)), pointer(uint64(31_500_000))
	rate := pointer(1236.0 / 31.5)
	for _, tc := range []struct {
		name           string
		usage          *protocol.ConversationUsage
		first, elapsed *uint64
		want           *float64
	}{
		{name: "full elapsed includes reasoning", usage: usage, first: first, elapsed: elapsed, want: rate},
		{name: "TTFT equals elapsed", usage: usage, first: elapsed, elapsed: elapsed, want: rate},
		{name: "missing TTFT", usage: usage, elapsed: elapsed, want: rate},
		{name: "impossible TTFT", usage: usage, first: pointer(*elapsed + 1), elapsed: elapsed},
		{name: "missing elapsed", usage: usage, first: first},
		{name: "zero elapsed", usage: usage, elapsed: pointer(uint64(0))},
		{name: "missing usage", first: first, elapsed: elapsed},
		{name: "zero output", usage: &protocol.ConversationUsage{}, first: first, elapsed: elapsed, want: pointer(0.0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempt := &request.Attempts[1]
			attempt.Usage, attempt.FirstTokenUs, attempt.ElapsedUs = tc.usage, tc.first, tc.elapsed
			steps := contextSteps(s.Observations.Recent)
			if len(steps) != 2 || steps[0].Speed != nil || steps[0].FirstTokenUs != nil {
				t.Fatalf("unexpected step history: %+v", steps)
			}
			step := steps[1]
			if step.FirstTokenUs != tc.first {
				t.Errorf("step TTFT = %v, want the latest attempt's %v", step.FirstTokenUs, tc.first)
			}
			if tc.want == nil {
				if step.Speed != nil {
					t.Errorf("step TPS = %v, want unknown", *step.Speed)
				}
			} else if step.Speed == nil || *step.Speed != *tc.want {
				t.Errorf("step TPS = %v, want %v", step.Speed, *tc.want)
			}
		})
	}
}

func TestPruneSessionsClearsPeerStatsAndUpdatesRevision(t *testing.T) {
	kept := protocol.SessionID{1}
	removed := protocol.SessionID{2}
	r := &Runtime{
		peerStats: map[protocol.SessionID]*peerStatsEntry{
			kept:    {fetchedAt: time.Now()},
			removed: {fetchedAt: time.Now()},
		},
	}
	snap := protocol.DefaultSnapshot()
	snap.Sessions = []protocol.Session{{ID: kept}}
	r.pruneSessions(snap)
	if _, ok := r.peerStats[removed]; ok {
		t.Fatal("pruneSessions retained removed session in peerStats")
	}
	if _, ok := r.peerStats[kept]; !ok {
		t.Fatal("pruneSessions dropped active session from peerStats")
	}
	if r.peerStatsRev != 1 {
		t.Fatalf("peerStatsRev = %d, want 1", r.peerStatsRev)
	}
}

// Exercise the projection on a meter cache miss, without a transport or UI loop.
func meterPeerFixture(mixed bool) (*Runtime, protocol.Session) {
	parent := protocol.Session{ID: protocol.SessionID{1}}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Sessions = append(snapshot.Sessions, parent)
	for i := 16; i > 0; i-- {
		origin := &protocol.Delegation{Session: parent.ID}
		if mixed && i%2 == 0 {
			origin.Role = pointer(protocol.RoleID{2})
		}
		child := protocol.Session{ID: protocol.SessionID{byte(i + 1)}, CreationOrder: uint64(i), Delegation: &origin}
		child.Config.Model = "earlier"
		if i == 16 {
			child.Config.Model = "latest"
		}
		snapshot.Sessions = append(snapshot.Sessions, child)
	}
	controller := client.New(&conversationTestTransport{})
	return &Runtime{controller: controller, snapshotRead: true, snapshotRevision: controller.Revision(), snapshotCopy: snapshot}, parent
}

func TestContextMeterPeerGrouping(t *testing.T) {
	r, parent := meterPeerFixture(false)
	if peers := r.buildContextPeers(parent, nil); peers != nil {
		t.Fatal("ad-hoc children added an avatar switcher")
	}
	r, parent = meterPeerFixture(true)
	peers := r.buildContextPeers(parent, nil)
	if len(peers) != 2 || !peers[0].Primary || peers[0].RunCount != 9 || peers[1].RunCount != 8 || peers[1].Model != "latest" {
		t.Fatalf("unexpected meter grouping or order: %+v", peers)
	}
	if r.snapshot().Sessions[1].CreationOrder != 16 {
		t.Fatal("grouping reordered the shared snapshot")
	}
	r.peerStats = map[protocol.SessionID]*peerStatsEntry{
		{17}: {statistics: meterStatistics()},
	}
	peers = r.buildContextPeers(parent, nil)
	if len(peers) != 2 || peers[1].Stats == nil || peers[1].Stats.RunCount != 8 || peers[1].Stats.Cached != nil {
		t.Fatal("partial specialist statistics lost their group or claimed full cache coverage")
	}
}

func BenchmarkContextMeterPeers(b *testing.B) {
	for _, name := range []string{"primary", "mixed"} {
		b.Run(name, func(b *testing.B) {
			r, parent := meterPeerFixture(name == "mixed")
			b.ReportAllocs()
			for b.Loop() {
				r.buildContextPeers(parent, nil)
			}
		})
	}
}

func TestBotCacheCoverage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inventory, history := liveChildFixture()
		r, _, _ := childTestRuntime(t, inventory, history)
		sessions := []protocol.Session{inventory.Sessions[0], inventory.Sessions[0]}
		a, b := meterStatistics(), meterStatistics()
		a.Usage.Input, a.Usage.CachedInput = 100, 60
		b.Usage.Input, b.Usage.CachedInput = 50, 0
		loaded := []*protocol.ConversationStatistics{a, b}
		merged := r.aggregateBotContextStats(sessions, loaded, 2)
		if merged.Input == nil || *merged.Input != 150 || merged.Cached == nil || *merged.Cached != 60 {
			t.Fatalf("explicit zero did not contribute to total input: %+v", merged)
		}
		if partial := r.aggregateBotContextStats(sessions[:1], loaded[:1], 2); !partial.PartialTokens || partial.Cached != nil {
			t.Fatal("showed group cache reads before all runs loaded")
		}
		a.Observations.CacheRead = nil
		if r.aggregateBotContextStats(sessions, loaded, 2).Cached != nil {
			t.Fatal("latest run masked missing cache reads in a sibling")
		}
		a.Observations.CacheRead = pointer(uint64(101))
		if r.aggregateBotContextStats(sessions, loaded, 2).Cached != nil {
			t.Fatal("invalid read was hidden by aggregating inputs")
		}
	})
}
