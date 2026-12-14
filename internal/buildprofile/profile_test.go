package buildprofile

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/localmodels/features"
)

func TestResolve(t *testing.T) {
	for _, tc := range []struct {
		omit                   string
		host                   bool
		groups                 []string
		onnx, decision, speech bool
	}{
		{"", false, []string{"helper", "python", "turso"}, true, true, true},
		{"", true, []string{"helper", "python", "turso"}, true, true, false},
		{"speech,ocr,computer", false, []string{"python", "turso"}, true, true, false},
		{"onnx", false, []string{"helper", "python", "turso"}, false, true, true},
		{"onnx", true, []string{"helper", "python", "turso"}, false, true, false},
		{"all", false, []string{"python", "turso"}, false, false, false},
	} {
		got, err := Resolve(tc.omit, tc.host)
		want := tc.groups
		if tc.decision && features.Decision {
			want = append(want, "llama")
		}
		if tc.onnx && features.ONNX {
			want = append(want, "onnx")
		}
		if tc.speech && features.Capture {
			want = append(want, "capture")
			if tc.onnx && features.Speech {
				want = append(want, "speech")
			}
		}
		slices.Sort(want)
		if err != nil || !slices.Equal(got.Groups, want) || len(got.Enabled)+len(got.Omitted) != len(optional) {
			t.Fatalf("%+v: %+v %v, want groups %v", tc, got, err, want)
		}
		if slices.Contains(got.Tags, "sailry_with_onnx") != (tc.onnx && features.ONNX) || slices.Contains(got.Tags, "sailry_with_decision") != (tc.decision && features.Decision) {
			t.Fatalf("opt-ins do not match groups: %+v", got)
		}
	}
	for _, value := range []string{"all,ocr", "unavailable", "hooks,"} {
		if _, err := Resolve(value, false); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
}

func TestONNXExclusion(t *testing.T) {
	p, err := Resolve("onnx", false)
	if err != nil || !slices.Contains(p.Omitted, "onnx") || !slices.Contains(p.Enabled, "knowledge") ||
		slices.Contains(p.Enabled, "ocr") != features.OCRAPI || slices.Contains(p.Enabled, "decision") != features.DecisionAPI ||
		slices.Contains(p.Groups, "capture") != features.Capture || slices.Contains(p.Groups, "speech") {
		t.Fatalf("unexpected dependent features: %+v %v", p, err)
	}
}

func TestSupplementalTags(t *testing.T) {
	const omit = "brief,files,market,media,memory,provider-status,providers,reminders,runtime,scheduled-tasks,statistics,teams,web-search"
	p, err := Resolve(omit, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"brief", "files", "market", "media", "memory", "provider_status", "providers", "reminders", "runtime", "scheduled_tasks", "statistics", "teams", "web_search"} {
		if !slices.Contains(p.Tags, "sailry_no_"+tag) {
			t.Errorf("missing exclusion for %q in %v", tag, p.Tags)
		}
	}
}
