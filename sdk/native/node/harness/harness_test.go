//go:build !sailry_no_bot

package harness_test

import (
	"testing"

	"github.com/sailry/sailry-harness/sdk/native/bot"
	"github.com/sailry/sailry-harness/sdk/native/node"
	"github.com/sailry/sailry-harness/sdk/native/node/api"
	"github.com/sailry/sailry-harness/sdk/native/node/harness"
)

func TestSupplementalModules(t *testing.T) {
	var got node.Assembly = api.Assembly{Modules: append([]api.Module{bot.Module()}, harness.SupplementalModules()...)}
	want := node.HarnessAssembly()
	if len(got.Modules) != len(want.Modules) || want.BundledDefaults == nil {
		t.Fatalf("incomplete compatibility preset: %+v", want)
	}
	for i, m := range got.Modules {
		if m.ID() != want.Modules[i].ID() || i > 0 && m.ID() == bot.ModuleID {
			t.Fatalf("module %d: got %s, expected %s and a single Bot", i, m.ID(), want.Modules[i].ID())
		}
	}
}
