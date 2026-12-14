//go:build integration && sailry_with_decision && !sailry_no_decision

package main

import (
	"os"
	"testing"

	"github.com/sailry/sailry-harness/internal/localmodels/decision"
)

func TestPackagedDecision(t *testing.T) {
	if os.Getenv("SAILRY_PACKAGE_PROBE") != "1" {
		t.Skip("run beside an opted-in package")
	}
	if err := decision.Available(); err != nil {
		t.Errorf("llama.cpp runtime: %v", err)
	}
}
