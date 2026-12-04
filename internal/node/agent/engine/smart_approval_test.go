package engine

import "testing"

func TestSmartApprovalDecisionParsing(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		raw      string
		wantDec  string
		wantOK   bool
	}{
		{"approve", `{"decision":"approve","reason":"read-only git status"}`, "approve", true},
		{"deny", `{"decision":"deny","reason":"deletes unrelated files"}`, "deny", true},
		{"ask_maps_to_deny", `{"decision":"ask","reason":"pushes to remote"}`, "deny", true},
		{"fenced", "```json\n{\"decision\":\"approve\",\"reason\":\"unit test\"}\n```", "approve", true},
		{"invalid_decision", `{"decision":"maybe","reason":"unsure"}`, "", false},
		{"garbage", `not json at all`, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dec, _, ok := parseSmartApprovalDecision(tc.raw)
			if ok != tc.wantOK || dec != tc.wantDec {
				t.Fatalf("parseSmartApprovalDecision(%q) = (%q, %v), want (%q, %v)", tc.raw, dec, ok, tc.wantDec, tc.wantOK)
			}
		})
	}
}
