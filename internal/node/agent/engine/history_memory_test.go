package engine

import (
	"database/sql"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
)

func TestCompactedReasoningHistory(t *testing.T) {
	f, x, _, _ := compactionFixture(t, &scriptedModel{})
	turn := x.inv.Run.Turn
	save := func(records ...canonical.Record) {
		t.Helper()
		if err := f.r.save(f.ctx, f.session.ID, records...); err != nil {
			t.Fatal(err)
		}
	}
	reply := func(text string) canonical.Record {
		sig := "signature-" + text
		msg := canonical.NewMessage(canonical.Assistant,
			canonical.Block{Kind: "thinking", Data: &canonical.Thinking{Text: "step", Signature: &sig}},
			canonical.Text(1, text))
		r := canonical.NewRecord(turn, "message", &msg, f.r.clock.Now())
		r.Provenance.Author = "assistant"
		return r
	}
	checkpoint := func(boundary canonical.Record) canonical.Record {
		summary := canonical.NewMessage(canonical.User, canonical.Text(0, "handoff"))
		return canonical.NewRecord(turn, "compaction", &canonical.Compaction{Boundary: boundary.ID, Summary: summary, Start: boundary.Created, End: boundary.Created}, f.r.clock.Now())
	}
	check := func(state store.AgentState, row int, want string) {
		t.Helper()
		m := state.Records[row].Message()
		block := m.Content[0].Data.(*canonical.Thinking)
		if block.Text != "step" {
			t.Fatalf("lost thinking text at record %d", row)
		}
		if want == "" {
			if block.Signature != nil {
				t.Fatalf("retained superseded signature at record %d", row)
			}
		} else if block.Signature == nil || *block.Signature != want {
			t.Fatalf("lost replay signature at record %d", row)
		}
	}
	old, tail := reply("old"), reply("tail")
	save(old, tail)
	before := f.state()
	save(checkpoint(old), reply("new"))
	warm := f.state()
	check(before, 1, "signature-old")
	check(warm, 1, "")
	check(warm, 2, "signature-tail")
	check(warm, 4, "signature-new")
	if warm.ReplayBytes() != warm.HistoryBytes-uint64(len("signature-old")) || before.ReplayBytes() != before.HistoryBytes {
		t.Fatal("idle cache cost did not track released bytes on a shared snapshot")
	}
	// The encoded history crosses the budget, but the retained replay fits.
	nearLimit := warm
	nearLimit.HistoryBytes = maxIdleHistoryBytes + 1
	f.r.storeState(f.session.ID, nearLimit)
	f.r.idleState(f.session.ID)
	if f.r.cachedState(f.session.ID).Session.ID != f.session.ID {
		t.Fatal("evicted reduced replay within the idle budget")
	}
	f.r.clearStateCache()
	cold := f.state()
	if !reflect.DeepEqual(cold.Records, warm.Records) {
		t.Fatal("cold load differs from incremental compaction")
	}
	var full store.AgentState
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var err error
		full, _, err = store.ExtendAgentState(f.ctx, db, f.session.ID, warm)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	check(full, 1, "signature-old")
	if full.HistoryBytes != cold.HistoryBytes || contextTokens(full.Records) != contextTokens(cold.Records) {
		t.Fatal("compaction changed history accounting")
	}
	if !reflect.DeepEqual(model.VisibleAnsweredRecords(full.Records), model.VisibleAnsweredRecords(cold.Records)) {
		t.Fatal("compaction changed model replay")
	}
	save(checkpoint(tail))
	next := f.state()
	check(cold, 2, "signature-tail")
	check(next, 2, "")
	check(next, 4, "signature-new")
	// A retreating boundary makes the previously covered tail visible again.
	save(checkpoint(old))
	check(f.state(), 2, "signature-tail")
	f.r.clearStateCache()
	check(f.state(), 2, "signature-tail")
	save(checkpoint(tail))
	check(f.state(), 2, "")
	if err := f.r.save(f.ctx, f.session.ID, checkpoint(reply("missing"))); err == nil {
		t.Fatal("accepted a checkpoint outside the session")
	}
	check(f.state(), 2, "")
	save(checkpoint(before.Records[0]))
	check(f.state(), 1, "signature-old")
}

func compactedReasoningFixture(b *testing.B) *engineFixture {
	b.Helper()
	f, x, _, _ := compactionFixture(b, &scriptedModel{})
	turn := x.inv.Run.Turn
	const count = 256
	var records []canonical.Record
	for i := range count {
		signature := fmt.Sprintf("%06d", i) + strings.Repeat("s", (64<<10)-6)
		msg := canonical.NewMessage(canonical.Assistant,
			canonical.Block{Kind: "thinking", Data: &canonical.Thinking{Text: "step", Signature: &signature}},
			canonical.Text(1, "answer"))
		record := canonical.NewRecord(turn, "message", &msg, f.r.clock.Now())
		record.Provenance.Author = "assistant"
		records = append(records, record)
		if i%64 == 63 && i < count-1 {
			summary := canonical.NewMessage(canonical.User, canonical.Text(0, "handoff"))
			checkpoint := canonical.Compaction{Boundary: record.ID, Summary: summary, Start: records[0].Created, End: record.Created}
			records = append(records, canonical.NewRecord(turn, "compaction", &checkpoint, f.r.clock.Now()))
		}
	}
	if err := f.r.save(f.ctx, f.session.ID, records...); err != nil {
		b.Fatal(err)
	}
	return f
}

// The same session crosses the encoded budget but the retained snapshot fits.
func BenchmarkResumeCompactedHistory(b *testing.B) {
	f := compactedReasoningFixture(b)
	initial := f.state()
	if initial.HistoryBytes <= maxIdleHistoryBytes || initial.ReplayBytes() >= maxIdleHistoryBytes {
		b.Fatalf("unexpected costs: stored=%d replay=%d", initial.HistoryBytes, initial.ReplayBytes())
	}
	b.ReportAllocs()
	for b.Loop() {
		f.r.idleState(f.session.ID)
		resumed := f.state()
		if &resumed.Records[0] != &initial.Records[0] || resumed.ReplayBytes() != initial.ReplayBytes() {
			b.Fatal("reloaded compacted history instead of reusing the retained snapshot")
		}
	}
}

// Measure the live working set of a cold runtime load, not the heap allocated
// while constructing the database or the provider's request.
func BenchmarkCompactedReasoningHistory(b *testing.B) {
	f := compactedReasoningFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		b.StopTimer()
		f.r.clearStateCache()
		runtime.GC()
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		b.StartTimer()
		state := f.state()
		b.StopTimer()
		runtime.GC()
		runtime.ReadMemStats(&after)
		if got := len(model.VisibleRecords(state.Records)); got != 65 {
			b.Fatalf("expected one summary and 64 messages, got %d", got)
		}
		b.ReportMetric(float64(int64(after.HeapAlloc)-int64(before.HeapAlloc))/1024, "live-heap-KiB")
	}
}
