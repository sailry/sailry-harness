package engine

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Exercise actual admission, database commits, scheduling and model projection;
// the provider is in-process so a slow network cannot mask local latency.
func BenchmarkSubmitToModel(b *testing.B) {
	for _, warmup := range []int{0, 50} {
		b.Run(fmt.Sprintf("prior=%d", warmup), func(b *testing.B) {
			arrived := make(chan time.Time, 1)
			m := &scriptedModel{}
			for range warmup + b.N {
				m.scripts = append(m.scripts, func(ctx context.Context, c fantasy.Call, yield func(fantasy.StreamPart) bool) {
					arrived <- time.Now()
					response(text("Done"), finish())(ctx, c, yield)
				})
			}
			f := newFixtureWithTimeout(b, m, 3*time.Minute)
			f.start()
			var samples []time.Duration
			b.ResetTimer()
			b.StopTimer()
			for i := range warmup + b.N {
				if i >= warmup {
					b.StartTimer()
				}
				start := time.Now()
				turn := f.submit(fmt.Sprintf("Message %d", i))
				select {
				case at := <-arrived:
					if i >= warmup {
						b.StopTimer()
						samples = append(samples, at.Sub(start))
					}
				case <-f.ctx.Done():
					b.Fatal(f.ctx.Err())
				}
				f.waitRun(turn, protocol.ConversationStatusCompleted)
			}
			if m.count() != warmup+b.N {
				b.Fatalf("unexpected request count: %d", m.count())
			}
			slices.Sort(samples)
			b.ReportMetric(float64(samples[len(samples)/2].Microseconds())/1000, "p50-ms")
			b.ReportMetric(float64(samples[(len(samples)*95-1)/100].Microseconds())/1000, "p95-ms")
		})
	}
}
