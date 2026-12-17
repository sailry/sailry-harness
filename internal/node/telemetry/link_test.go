//go:build !sailry_no_remote

package telemetry

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/getsentry/sentry-go"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/logging"
)

func TestPairingReportPipeline(t *testing.T) {
	stop, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "desktop")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	c, remote := control(true, false)
	defer c.Close()
	logging.SetReportWithTrace(c.RecordWithTrace)
	defer logging.SetReport(nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(429)
		_, _ = w.Write([]byte(plantedSecret))
	}))
	defer server.Close()
	ctrl, err := link.OpenController(t.Context(), filepath.Join(t.TempDir(), "controller"), link.NetworkScope{Bind: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	var claim link.PairingClaim
	if _, err := ctrl.PairPIN(t.Context(), server.URL, "781235", &claim); err == nil {
		t.Fatal("unexpected successful redemption")
	}
	c.reports.Wait()
	_, reports := remote.sent()
	if len(reports) != 1 {
		t.Fatalf("reports: %d", len(reports))
	}
	assertClean(t, "pairing report", reports[0])
	lines := bytes.SplitN(reports[0], []byte("\n"), 4)
	var event sentry.Event
	if len(lines) < 3 || json.Unmarshal(lines[2], &event) != nil {
		t.Fatal("invalid Sentry envelope")
	}
	if event.Message != "link.pairing:busy:redeem:http_429" || event.Tags["sailry.stage"] != "redeem" || event.Tags["sailry.reason"] != "http_429" {
		t.Fatalf("unexpected link event: %s", event.Message)
	}
	if bytes.Contains(reports[0], []byte(server.URL)) || bytes.Contains(reports[0], []byte(`"781235"`)) {
		t.Fatal("private pairing data escaped")
	}
}

func TestLinkFailureDisclosure(t *testing.T) {
	f := logging.Fields{"area": "link", "operation": "peer_reconnect", "phase": logging.Failed, "code": "unavailable", "stage": "inspect", "reason": "timeout", "detail": plantedSecret}
	if safe := logging.Remote(f); safe["stage"] != "inspect" || safe["reason"] != "timeout" || safe["detail"] != nil {
		t.Fatal("invalid link disclosure")
	}
	f["stage"], f["reason"] = "untrusted_value", "unknown_data"
	if safe := logging.Remote(f); safe["stage"] != nil || safe["reason"] != nil {
		t.Fatal("untrusted link labels escaped")
	}
	c, remote := control(false, false)
	defer c.Close()
	c.Record(slog.LevelError, f)
	c.reports.Wait()
	if _, reports := remote.sent(); len(reports) != 0 {
		t.Fatal("sent link reports without consent")
	}
}
