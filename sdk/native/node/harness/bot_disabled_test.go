//go:build sailry_no_bot

package harness_test

import (
	"testing"

	"github.com/sailry/sailry-harness/sdk/native/node/harness"
)

func TestNoBotPreset(t *testing.T) {
	a := harness.Assembly()
	if len(a.Modules) != len(harness.SupplementalModules()) || a.BundledDefaults == nil {
		t.Fatal("Bot-free preset must contain only supplemental modules")
	}
}
