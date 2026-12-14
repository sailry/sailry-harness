//go:build sailry_no_bot

package harness_test

import (
	"testing"

	"github.com/sailry/sailry-harness/sdk/desktop"
	"github.com/sailry/sailry-harness/sdk/desktop/harness"
)

func TestNoBotPreset(t *testing.T) {
	a := harness.Assembly()
	if a.DefaultPage != "" || len(a.WorkspacePages) != len(desktop.Assemble(harness.SupplementalModules()...).WorkspacePages) {
		t.Fatal("Bot-free preset must not register a default page or an extra workspace")
	}
}
