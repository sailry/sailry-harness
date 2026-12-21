package composer

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestComposerChipShowsBotOrTeamWithoutModel(t *testing.T) {
	t.Run("bot active shows bot name only without model or no-model warning", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			model  string
			models []Model
		}{
			{
				name:   "with session model",
				model:  "gpt-6.2-sol",
				models: []Model{{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol", Provider: "ChatGPT OAuth"}},
			},
			{
				name:   "without resolved model",
				model:  "",
				models: []Model{{}},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				st := &State{
					Role:  "bot-fullstack",
					Model: tc.model,
				}
				ctx := &Context{
					Models: tc.models,
					Roles:  []Role{{ID: "bot-fullstack", Name: "Full-Stack Dev", ModelSummary: ""}},
				}
				tt := ui.NewTester(func() {
					c := ui.Current()
					ui.Dynamic(func() { st.modelChip(c, ctx, nil) })
				}, 400, 120)
				tt.SetLocale("en")
				tt.Frame()
				if !tt.HasText("Full-Stack Dev") {
					t.Fatalf("expected bot name on chip: %q", tt.Texts())
				}
				for _, forbidden := range []string{"No models", "· No models", "GPT-6.2 Sol"} {
					if tt.HasText(forbidden) {
						t.Fatalf("bot chip must not render %q: %q", forbidden, tt.Texts())
					}
				}
				if _, ok := tt.AccessByRole(ui.RoleButton, "Model and effort: Full-Stack Dev"); !ok {
					t.Fatalf("bot chip label should contain only bot name: %q", tt.Texts())
				}
			})
		}
	})

	t.Run("team active shows team name only without model or no-model warning", func(t *testing.T) {
		st := &State{
			Team:  "team-dev",
			Model: "gpt-6.2-sol",
		}
		ctx := &Context{
			Models: []Model{{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol", Provider: "ChatGPT OAuth"}},
			Teams: []Team{{
				ID:      "team-dev",
				Name:    "Dev Squad",
				LeadID:  "bot-lead",
				Members: []Member{{ID: "bot-lead", Name: "Lead", ModelSummary: ""}},
			}},
		}
		tt := ui.NewTester(func() {
			c := ui.Current()
			ui.Dynamic(func() { st.modelChip(c, ctx, nil) })
		}, 400, 120)
		tt.SetLocale("en")
		tt.Frame()
		if !tt.HasText("Dev Squad") {
			t.Fatalf("expected team name on chip: %q", tt.Texts())
		}
		for _, forbidden := range []string{"No models", "· No models", "GPT-6.2 Sol"} {
			if tt.HasText(forbidden) {
				t.Fatalf("team chip must not render %q: %q", forbidden, tt.Texts())
			}
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "Model and effort: Dev Squad"); !ok {
			t.Fatalf("team chip label should contain only team name: %q", tt.Texts())
		}
	})

	t.Run("standalone model shows model name and effort", func(t *testing.T) {
		st := &State{
			Model:  "gpt-6.2-sol",
			Effort: 1,
		}
		ctx := &Context{
			Models: []Model{{
				ID:            "gpt-6.2-sol",
				Name:          "GPT-6.2 Sol",
				Provider:      "ChatGPT OAuth",
				Reasoning:     true,
				Efforts:       []string{"low", "high"},
				DefaultEffort: "low",
			}},
		}
		tt := ui.NewTester(func() {
			c := ui.Current()
			ui.Dynamic(func() { st.modelChip(c, ctx, nil) })
		}, 400, 120)
		tt.SetLocale("en")
		tt.Frame()
		if !tt.HasText("GPT-6.2 Sol") || !tt.HasText("high") {
			t.Fatalf("standalone model chip should render model name and effort: %q", tt.Texts())
		}
	})

	t.Run("narrow width renders icon-only model chip without text", func(t *testing.T) {
		st := &State{
			width:  340,
			Role:   "bot-fullstack",
			Model:  "gpt-6.2-sol",
			Effort: 1,
		}
		ctx := &Context{
			Models: []Model{{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol", Provider: "ChatGPT OAuth"}},
			Roles:  []Role{{ID: "bot-fullstack", Name: "Full-Stack Dev"}},
		}
		tt := ui.NewTester(func() {
			c := ui.Current()
			ui.Dynamic(func() { st.modelChip(c, ctx, nil) })
		}, 340, 120)
		tt.SetLocale("en")
		tt.Frame()
		if slices.Contains(tt.Texts(), "Full-Stack Dev") || slices.Contains(tt.Texts(), "GPT-6.2 Sol") {
			t.Fatalf("narrow model chip must render icon-only without visible text: %q", tt.Texts())
		}
		btn, ok := tt.AccessByRole(ui.RoleButton, "Model and effort: Full-Stack Dev")
		if !ok {
			t.Fatalf("narrow icon-only model chip lost accessible label: %q", tt.Texts())
		}
		if btn.Bounds.W > 36 {
			t.Fatalf("narrow icon-only model chip should be 32x32, got width=%.1f", btn.Bounds.W)
		}
	})
}
