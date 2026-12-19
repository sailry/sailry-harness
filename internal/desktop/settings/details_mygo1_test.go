//go:build mygo1

package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

func TestSkillDetailsShowFailureAndRetry(t *testing.T) {
	s := NewLive()
	s.MarketSkills = []preview.Skill{{ID: "office", Name: "Office MCP", Description: "Work with documents", Origin: "example/skills"}}
	var finishes []func(string, string)
	s.PackageActions = &PackageActions{LoadDetails: func(kind DetailKind, id string, done func(string, string)) {
		if kind != DetailSkill || id != "office" {
			t.Fatalf("unexpected details request %v for %q", kind, id)
		}
		finishes = append(finishes, done)
	}}
	s.ShowDetails(DetailSkill, "office")
	s.ShowDetails(DetailSkill, "office")
	const reason = "The skill repository is unavailable"
	finishes[1]("market_skill_document_failed", reason)
	finishes[0]("market_skill_document_missing", "The old request failed")
	tt := ui.NewTesterWith(func() { c := ui.Current(); DetailsPanel(c, s) }, 520, 800, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	tt.SetLocale("en")
	tt.Frame()
	for _, want := range []string{"Office MCP", "Work with documents", "example/skills", i18n.In("en", "market_skill_document_failed"), reason} {
		if !tt.HasText(want) {
			t.Fatalf("the failed details lack %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("The old request failed") || tt.HasText(i18n.In("en", "market_skill_document_missing")) || s.Details.Load.Loaded {
		t.Fatalf("the failed details settled incorrectly: %+v", s.Details)
	}
	retry := i18n.In("en", "settings_retry")
	clickButton(t, tt, retry)
	if len(finishes) != 3 || !s.Details.Load.Loading || tt.HasText(reason) {
		t.Fatalf("retry did not load the skill again: %d requests, %+v", len(finishes), s.Details)
	}
	s.MarketSkills[0].Content = "The document is now available"
	finishes[2]("", "")
	tt.Frame()
	if !s.Details.Load.Loaded || !tt.HasText(s.MarketSkills[0].Content) || tt.HasText(reason) {
		t.Fatalf("retry did not reveal the document: %q", tt.Texts())
	}
}

func TestCompactCount(t *testing.T) {
	for _, test := range []struct {
		locale string
		counts map[uint64]string
	}{
		{"en", map[uint64]string{0: "0", 950: "950", 1_234: "1.2K", 12_345: "12.3K", 999_960: "1M", 4_400_000: "4.4M"}},
		{"zh-CN", map[uint64]string{950: "950", 12_345: "1.2万", 4_400_000: "440万", 340_000_000: "3.4亿"}},
		{"zh-TW", map[uint64]string{12_345: "1.2萬", 340_000_000: "3.4億"}},
		{"ja", map[uint64]string{12_345: "1.2万", 340_000_000: "3.4億"}},
	} {
		for n, want := range test.counts {
			if got := compactCount(test.locale, n); got != want {
				t.Errorf("compactCount(%q, %d) = %q; want %q", test.locale, n, got, want)
			}
		}
	}
}
