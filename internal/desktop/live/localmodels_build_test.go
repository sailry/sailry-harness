package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/assembly/desktop"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/localmodels/features"
)

func TestCompiledLocalModelSettings(t *testing.T) {
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, desktop.Harness())
	for section, want := range map[settings.Section]bool{
		settings.Dictation: features.Capture,
		settings.Decision:  features.Decision,
		settings.OCR:       features.OCR,
	} {
		if got := app.Settings.HasSection(section); got != want {
			t.Errorf("settings %s: present=%t, want %t", section, got, want)
		}
		app.Settings.Open(section)
		if !want && app.Settings.Section != settings.General {
			t.Errorf("stale settings route %s remained active", section)
		}
	}
}
