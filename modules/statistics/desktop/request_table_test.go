package statisticsdesktop

import (
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRequestTableMeasurements(t *testing.T) {
	tr := testT(t, "en")
	req := protocol.UsageRequest{
		Tokens:     protocol.ConversationUsage{Input: 5000, CachedInput: 4000, Output: 301, Reasoning: 123},
		CacheWrite: u64(45), FirstTokenUs: u64(1_000_000), ElapsedUs: u64(3_000_000),
	}
	row := func() requestRowView {
		return formatRequestRows([]protocol.UsageRequest{req}, tr, time.Time{}, time.UTC)[0]
	}
	r := row()
	if r.input != "5,000" || r.cells[3].text != "1,000" || r.read != "4,000" || r.write != "45" || r.total != "5,301" || r.reasoning != "123" || r.cells[4].text != "80.0%" {
		t.Fatalf("cache and reasoning are already included in input/output: %+v", r)
	}
	if r.postFirst != "≈ 150.0 tok/s" || r.fullTPS != "100.3 tok/s" {
		t.Fatalf("post-first %q, full %q", r.postFirst, r.fullTPS)
	}
	req.FirstTokenUs = req.ElapsedUs
	if got := row(); got.postFirst != "—" || got.fullTPS != r.fullTPS {
		t.Fatalf("zero generation interval: %+v", got)
	}
	req.Tokens.CachedInput = 5001
	if got := row(); got.cells[3].text != "—" || got.cells[4].text != "—" || got.read != "—" {
		t.Fatalf("inconsistent read count: %+v", got)
	}
	req = protocol.UsageRequest{Tokens: protocol.ConversationUsage{Input: 100}, ElapsedUs: u64(1_000_000), MissingOutputTokens: true}
	if got := row(); got.total != "—" || got.fullTPS != "—" || got.reasoning != "—" || got.read != "—" || got.write != "—" || got.cells[3].text != "—" {
		t.Fatalf("missing counters must not become zero: %+v", got)
	}
	req.MissingOutputTokens = false
	req.CachedInputReported = true
	req.CacheWrite = u64(0)
	if got := row(); got.read != "0" || got.write != "0" || got.cells[3].text != "100" || got.total != "100" || got.postFirst != "—" || got.fullTPS != "0.0 tok/s" {
		t.Fatalf("reported zero: %+v", got)
	}
}
