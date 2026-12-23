package settings

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

func TestLocalModelHubKeepsSiblingActionDuringDownload(t *testing.T) {
	s := NewLive()
	s.pageScroll = *ui.NewScrollState()
	lm := &LocalModels{Kind: ModelsDecision, Tab: 1}
	var picked string
	s.ModelActions = &ModelActions{LibraryDetails: func(id string) { picked = id }}
	tt := ui.NewTester(func() {
		i18n.Bind(ui.Current(), i18n.New())
		LocalModelLibrary(ui.Current(), s.Model, lm, "settings_models", "runtime_decision_model", "", "local_models_none")
	}, 960, 800)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	s.LibraryLoad = preview.Fetch{Loaded: true}
	s.Library = []preview.LibraryModel{
		{ID: "fetch", Name: "In flight", Status: preview.ModelDownloading},
		{ID: "other", Name: "Other", Status: preview.ModelInstalled},
	}
	s.Refresh()
	tt.Advance(time.Second)
	p := findButton(t, tt, i18n.In("en", "knowledge_model_details")).Bounds.Center()
	tt.Press(p, 0)
	for i := range 5 {
		s.Library = slices.Clone(s.Library)
		s.Library[0].Percent = float64(i + 1)
		s.Refresh()
		tt.Frame()
	}
	tt.Release(p)
	if picked != "other" {
		t.Fatalf("sibling progress interrupted details: %q", picked)
	}
	s.Library[0].Name = "Finished"
	s.Library[0].Status = preview.ModelInstalled
	s.Refresh()
	tt.Frame()
	if !tt.HasText("Finished") || tt.HasText("In flight") {
		t.Fatalf("stale model row: %q", tt.Texts())
	}
}

func TestLocalModelPickerSurvivesBackgroundUpdates(t *testing.T) {
	s := NewLive()
	lm := &LocalModels{Kind: ModelsDecision, Models: []preview.LocalModel{
		{ID: "alpha", Name: "Alpha", Status: preview.ModelInstalled},
		{ID: "beta", Name: "Beta", Status: preview.ModelInstalled},
		{ID: "gamma", Name: "Gamma", Status: preview.ModelDownloading},
	}}
	tt := ui.NewTester(func() {
		i18n.Bind(ui.Current(), i18n.New())
		LocalModelLibrary(ui.Current(), s.Model, lm, "settings_models", "runtime_decision_model", "", "local_models_none")
	}, 960, 800)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Advance(time.Second)
	label := i18n.In("en", "runtime_decision_model")
	btn := findButton(t, tt, label)
	p := btn.Bounds.Center()
	tt.Press(p, 0)
	for i := range 5 {
		s.Sessions++
		lm.Models = slices.Clone(lm.Models)
		lm.Models[2].Percent = float64(i + 1)
		s.Refresh()
		tt.Frame()
	}
	tt.Release(p)
	tt.Advance(time.Second)
	if !findButton(t, tt, label).Expanded {
		t.Fatal("unrelated updates interrupted opening the local model picker")
	}
	start := len(tt.Remakes())
	s.Refresh()
	tt.Frame()
	for _, r := range tt.Remakes()[start:] {
		if r.Retired != 0 {
			t.Fatalf("same-value model publication retired nodes: %+v", r)
		}
	}
	if !findButton(t, tt, label).Expanded {
		t.Fatal("background refresh closed an open picker")
	}
	lm.Models[1].Name = "Renamed"
	lm.Model = 1
	lm.Enabled.Pending = true
	s.Refresh()
	tt.Advance(time.Second)
	if !tt.HasText("Renamed") || !findButton(t, tt, label).Disabled {
		t.Fatalf("model controls did not follow the new selection and lock: %q", tt.Texts())
	}
	if reads := tt.Untracked(); len(reads) > 0 {
		t.Fatalf("untracked model reads: %v", reads)
	}
}
