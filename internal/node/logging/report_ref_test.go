package logging

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRemoteReportRef(t *testing.T) {
	t.Parallel()
	const ref = "e11525db-c4b2-45ff-9b82-ff23c41f1b15"
	for _, invalid := range []any{nil, "", "/private/path", protocol.NewRequest(protocol.NodeID{}, protocol.Command{}).ID.String(), "e11525db-c4b2-45ff-1b82-ff23c41f1b15", strings.ToUpper(ref), strings.ReplaceAll(ref, "-", ""), "{" + ref + "}", "urn:uuid:" + ref, true} {
		if value, ok := invalid.(string); ok && ValidReportRef(value) {
			t.Errorf("accepted invalid reference %q", value)
		}
		if safe := Remote(Fields{"phase": Failed, "report_ref": invalid}); safe["report_ref"] != nil {
			t.Errorf("invalid reference exported: %v", safe)
		}
	}
	for _, phase := range []string{Begin, Admitted, Completed, Failed, Cancelled, Interrupted} {
		safe := Remote(Fields{"phase": phase, "report_ref": ref, "request": ref, "detail": "private"})
		if (safe["report_ref"] == ref) != (phase == Failed) || safe["request"] != nil || safe["detail"] != nil {
			t.Errorf("%s fields = %v", phase, safe)
		}
	}
}

func TestIncidentTailHonorsCutoffForContext(t *testing.T) {
	t.Parallel()
	const ref = "e11525db-c4b2-45ff-9b82-ff23c41f1b15"
	path := filepath.Join(t.TempDir(), "host.log")
	data := "2026-11-11T07:09:09Z INFO host area=command phase=completed\n" +
		"2026-11-11T07:09:10Z ERROR host area=command phase=failed report_ref=" + ref + "\n" +
		"2026-11-11T07:09:11Z WARN host area=command phase=failed\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	since := time.Date(2026, 11, 11, 7, 9, 10, 0, time.UTC)
	tail, err := IncidentTail(path, ref, since)
	if err != nil || strings.Contains(string(tail), "07:09:09") || strings.Count(string(tail), "\n") != 2 {
		t.Fatalf("unexpected incident context %s, %v", tail, err)
	}
}
