package logging

import (
	"log/slog"
	"testing"
	"time"
)

func TestDiagnosticFieldsSurviveCollection(t *testing.T) {
	r := slog.NewRecord(time.Now(), slog.LevelError, Target, 0)
	r.AddAttrs(slog.String("area", "agent"), slog.String("operation", "model_request"), slog.String("phase", Failed),
		slog.String("retry_outcome", "failed"), slog.Uint64("attempts", 2), slog.String("reason_code", "model_unavailable"),
		slog.String("response_format", "html"), slog.String("upstream_error_class", "html_gateway"))
	fields := Remote(collect(r))
	if fields["response_format"] != "html" || fields["upstream_error_class"] != "html_gateway" {
		t.Fatalf("model fields dropped: %v", fields)
	}
	r.AddAttrs(slog.String("operation", "compaction_summary"), slog.Bool("has_heading", true), slog.Bool("has_brace", false), slog.Bool("has_fence", false), slog.String("output_bytes_bucket", "tiny"))
	fields = Remote(collect(r))
	if fields["has_heading"] != true || fields["has_fence"] != false || fields["has_brace"] != false || fields["output_bytes_bucket"] != "tiny" || fields["upstream_error_class"] != nil {
		t.Fatalf("summary fields: %v", fields)
	}
}

func TestThemeInstallDiagnosticAllowlist(t *testing.T) {
	for _, pair := range []struct {
		stage, reason string
		valid         bool
	}{
		{"download", "timeout", true}, {"verify_digest", "checksum_mismatch", true}, {"publish", "file_locked", true},
		{"publish", "checksum_mismatch", false}, {"verify_digest", "private_name", false}, {"private_path", "timeout", false},
	} {
		got := Remote(Fields{"area": "desktop", "operation": "appearance_save_failed", "phase": Failed, "stage": pair.stage, "reason": pair.reason})
		if (got["stage"] != nil) != pair.valid || (got["reason"] != nil) != pair.valid {
			t.Fatalf("unexpected theme classification %v: %v", pair, got)
		}
	}
}
