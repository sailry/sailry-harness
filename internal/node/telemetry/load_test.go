package telemetry

import (
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type blockedReports struct{ entered chan struct{} }

func (b blockedReports) RoundTrip(r *http.Request) (*http.Response, error) {
	b.entered <- struct{}{}
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestConcurrentReportBackpressure(t *testing.T) {
	endpoint := blockedReports{make(chan struct{}, reportsInFlight*2)}
	c := New(Options{Transport: endpoint, RetryDirectory: t.TempDir(), Lookup: func(k string) string {
		if k == "SAILRY_SENTRY_DSN" {
			return retryDSN
		}
		return ""
	}})
	defer c.Close()
	settings := protocol.TelemetrySettings{InstallationID: uuid.New(), Errors: true}
	c.Configure(settings)
	var workers sync.WaitGroup
	for i := range 64 {
		workers.Go(func() {
			fields := logging.Fields{"area": "command", "operation": fmt.Sprintf("operation_%d", i), "code": "internal", "phase": logging.Failed}
			for range 128 {
				c.Record(slog.LevelError, fields)
				c.Record(slog.LevelWarn, fields)
			}
		})
	}
	workers.Wait()
	for range reportsInFlight {
		receiveOperation(t, endpoint.entered)
	}
	c.mu.Lock()
	active, crumbs := c.inFlight, len(c.breadcrumbs)
	c.mu.Unlock()
	if active != reportsInFlight || crumbs > keptBreadcrumbs {
		t.Fatalf("reports=%d breadcrumbs=%d", active, crumbs)
	}
	settings.Errors = false
	c.Configure(settings)
	done := make(chan struct{})
	go func() { c.reports.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("in-flight reports did not stop on withdrawal")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inFlight != 0 || len(c.breadcrumbs) != 0 || len(c.limits) != 0 || c.retry != nil || len(endpoint.entered) != 0 {
		t.Fatal("retained reports after withdrawal")
	}
	t.Logf("8192 failures and 8192 warnings, %d requests blocked, %d breadcrumbs, %d reports after withdrawal", active, crumbs, c.inFlight)
}

func BenchmarkSaturatedReports(b *testing.B) {
	c := New(Options{Lookup: func(k string) string {
		if k == "SAILRY_SENTRY_DSN" {
			return retryDSN
		}
		return ""
	}})
	c.Configure(protocol.TelemetrySettings{InstallationID: uuid.New(), Errors: true})
	defer c.Close()
	c.inFlight = reportsInFlight
	fields := logging.Fields{"area": "command", "operation": "create_session", "phase": logging.Failed, "code": "internal"}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			c.Record(slog.LevelError, fields)
		}
	})
}
