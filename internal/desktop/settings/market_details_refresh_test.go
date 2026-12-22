package settings

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestMarketDetailsKeepCurrentPress(t *testing.T) {
	for _, test := range []struct {
		kind   DetailKind
		action string
	}{
		{DetailSkill, "settings_retry"},
		{DetailBot, "market_bot_add"},
		{DetailTheme, "market_install"},
	} {
		t.Run(test.action, func(t *testing.T) {
			s := NewLive()
			s.Details = &Detail{Kind: test.kind, ID: "entry"}
			s.Details.failure = "market_skill_document_failed"
			stars := uint64(21)
			s.MarketSkills = []preview.Skill{{ID: "entry", Name: "Skill", Origin: "Source", Stars: &stars}}
			s.Themes = []preview.MarketTheme{{ID: "entry", Name: "Theme", Dark: true}}
			s.MarketBots = []preview.MarketBot{{ID: "entry", Name: "Bot", Version: "1.0", Skills: []preview.MarketBotSkill{{ID: "private", Name: "Original skill"}}}}
			var called string
			actions := func(prefix string) *PackageActions {
				return &PackageActions{
					LoadDetails: func(kind DetailKind, id string, done func(string, string)) {
						called = prefix + id
						s.MarketSkills[0].Content = "Latest document"
						done("", "")
					},
					MarketBot: func(id string, duplicate bool) { called = prefix + id },
					Theme:     func(id string) { called = prefix + id },
				}
			}
			s.PackageActions = actions("stale-")
			tt := ui.NewTesterWith(func() { DetailsPanel(ui.Current(), s) }, 800, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.SetLocale("en")
			tt.Frame()
			label := i18n.In("en", test.action)
			at := findButton(t, tt, label).Bounds.Center()
			tt.Press(at, 0)
			before := len(tt.Remakes())
			s.MarketSkills = slices.Clone(s.MarketSkills)
			s.MarketBots = slices.Clone(s.MarketBots)
			s.MarketBots[0].Skills = slices.Clone(s.MarketBots[0].Skills)
			s.Themes = slices.Clone(s.Themes)
			s.PackageActions = actions("current-")
			s.Sessions++
			s.Refresh()
			tt.Frame()
			for _, r := range tt.Remakes()[before:] {
				if r.Retired != 0 {
					t.Errorf("unchanged page retired controls: %+v", r)
				}
			}
			// Real updates to other parts of the open page also leave the
			// pending action alone.
			if test.kind == DetailBot || test.kind == DetailSkill {
				s.MarketSkills[0].Origin = "Updated field"
				s.MarketBots[0].Skills[0].Description = "Updated field"
				s.Refresh()
				tt.Frame()
				if !tt.HasText("Updated field") {
					t.Fatal("the adjacent detail did not update")
				}
			}
			tt.Release(at)
			tt.Frame()
			if called != "current-entry" {
				t.Fatalf("lost detail press or stale callback: %q", called)
			}
			switch test.kind {
			case DetailSkill:
				if !tt.HasText("Latest document") {
					t.Fatalf("missing document: %q", tt.Texts())
				}
				s.MarketSkills[0].Origin = "New source"
				s.Refresh()
				tt.Frame()
				if !tt.HasText("New source") {
					t.Fatal("stale skill source")
				}
			case DetailBot:
				s.MarketBots[0].Skills[0].Name = "Current skill"
				s.Refresh()
				tt.Frame()
				if !tt.HasText("Current skill") || tt.HasText("Original skill") {
					t.Fatal("stale private skill")
				}
			case DetailTheme:
				s.Themes[0].Current = true
				s.Refresh()
				tt.Frame()
				if !tt.HasText(i18n.In("en", "market_theme_current")) {
					t.Fatal("stale theme action")
				}
			}
		})
	}
}
