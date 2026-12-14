package model

import "testing"

func TestToolFailureKind(t *testing.T) {
	for _, f := range []*Failure{nil, {Kind: Network, requestObserved: true}} {
		if _, ok := f.ToolFailureKind(); ok {
			t.Fatal("unavailable or already reported failures must not trigger another diagnostic")
		}
	}
	for _, k := range []FailureKind{"", InvalidResponse} {
		if got, ok := (&Failure{Kind: k}).ToolFailureKind(); !ok || got != string(k) {
			t.Fatalf("direct failure %q was classified as %q (reported=%v)", k, got, ok)
		}
	}
}
