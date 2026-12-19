//go:build mygo1

package conversation_test

import (
	"slices"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// A turn a package continued shows the package's marker in the window's
// language where a user message would be, one row high, and the generic
// label when the package declared none.
func TestContinuationMarker(t *testing.T) {
	marker := &conversation.Marker{Label: "Continue goal", Locales: map[string]string{"zh-CN": "继续执行目标"}}
	reply := func(text string) conversation.Reply {
		return conversation.Reply{Status: conversation.Completed, Blocks: []conversation.Block{{Kind: conversation.TextBlock, Text: text}}}
	}
	turns := []conversation.Turn{
		{ID: "set", User: "Ship the feature", Reply: reply("Started")},
		{ID: "continued", Marker: marker, Reply: reply("Step done")},
		{ID: "guided", Marker: marker, User: "Also update the docs", Reply: reply("Docs updated")},
		{ID: "generic", Marker: &conversation.Marker{}, Reply: reply("Another step")},
	}
	for _, row := range []struct {
		locale, label string
	}{
		{"en", "Continue goal"},
		{"zh-CN", "继续执行目标"},
		// A language the package does not ship reads its English label.
		{"fr", "Continue goal"},
	} {
		t.Run(row.locale, func(t *testing.T) {
			s := conversation.New()
			sess := &conversation.Session{}
			r := &recorder{}
			tt := ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Dark)
				ui.Column().Style(st.Size(st.Fill)).Children(func() { conversation.View(c, s, "t", turns, sess, r) })
			}, 1024, 1500)
			tt.SetLocale(row.locale)
			tt.Frame()
			tt.Frame()
			texts := tt.Texts()
			count := func(text string) int {
				n := 0
				for _, shown := range texts {
					if shown == text {
						n++
					}
				}
				return n
			}
			// Two continued turns carry the package's label, the third the generic one.
			if count(row.label) != 2 {
				t.Fatalf("the marker %q shows %d times in %v", row.label, count(row.label), texts)
			}
			if generic := i18n.In(i18n.Match(row.locale), "turn_continued"); count(generic) != 1 {
				t.Fatalf("the generic marker %q shows %d times in %v", generic, count(generic), texts)
			}
			// The user's own messages still show, guidance included.
			for _, text := range []string{"Ship the feature", "Also update the docs", "Step done", "Another step"} {
				if !slices.Contains(texts, text) {
					t.Fatalf("%q is not shown in %v", text, texts)
				}
			}
		})
	}
}

// A module-initiated turn renders a compact origin marker line (localized label
// plus compact time, or the origin fallback key when no label is provided),
// never as a plain user bubble.
func TestOriginMarker(t *testing.T) {
	at := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	reply := func(text string) conversation.Reply {
		return conversation.Reply{Status: conversation.Completed, Blocks: []conversation.Block{{Kind: conversation.TextBlock, Text: text}}}
	}
	turns := []conversation.Turn{
		{
			ID:     "brief",
			Marker: &conversation.Marker{Label: "Daily brief", Locales: map[string]string{"zh-CN": "每日简报"}, FallbackKey: "turn_origin_module", Time: at},
			Reply:  reply("Summary ready"),
		},
		{
			ID:     "fallback",
			Marker: &conversation.Marker{FallbackKey: "turn_origin_module", Time: at},
			Reply:  reply("Background triage finished"),
		},
	}
	for _, row := range []struct {
		locale   string
		labeled  string
		fallback string
	}{
		{"en", "Daily brief · 09:00", i18n.In("en", "turn_origin_module") + " · 09:00"},
		{"zh-CN", "每日简报 · 09:00", i18n.In("zh-CN", "turn_origin_module") + " · 09:00"},
		{"fr", "Daily brief · 09:00", i18n.In("fr", "turn_origin_module") + " · 09:00"},
	} {
		t.Run(row.locale, func(t *testing.T) {
			s := conversation.New()
			sess := &conversation.Session{}
			r := &recorder{}
			tt := ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Dark)
				ui.Column().Style(st.Size(st.Fill)).Children(func() { conversation.View(c, s, "origin-session", turns, sess, r) })
			}, 1024, 1200)
			tt.SetLocale(row.locale)
			tt.Frame()
			tt.Frame()
			texts := tt.Texts()
			for _, want := range []string{row.labeled, row.fallback, "Summary ready", "Background triage finished"} {
				if !slices.Contains(texts, want) {
					t.Fatalf("expected %q in rendered texts %v", want, texts)
				}
			}
		})
	}
}

func TestOriginMarkerDetailCollapsesAndExpandsOnClick(t *testing.T) {
	at := time.Date(2026, 11, 28, 14, 36, 0, 0, time.UTC)
	turns := []conversation.Turn{{
		ID: "rework",
		Marker: &conversation.Marker{
			Label:       "Task follow-up",
			Locales:     map[string]string{"zh-CN": "任务指令"},
			FallbackKey: "turn_origin_module",
			Time:        at,
			Detail:      "[Rework requested for #T-16]\n\nContinue the read-only audit from existing findings.",
		},
		Reply: conversation.Reply{
			Status: conversation.Completed,
			Blocks: []conversation.Block{{Kind: conversation.TextBlock, Text: "Continuing now."}},
		},
	}}
	s := conversation.New()
	sess := &conversation.Session{}
	r := &recorder{}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(st.Size(st.Fill)).Children(func() { conversation.View(c, s, "detail-session", turns, sess, r) })
	}, 1024, 900)
	tt.SetLocale("zh-CN")
	tt.Frame()
	tt.Frame()

	texts := tt.Texts()
	if !slices.Contains(texts, "任务指令 · 14:36") {
		t.Fatalf("missing origin label in %v", texts)
	}
	if !slices.Contains(texts, "Continue the read-only audit from existing findings.") {
		t.Fatalf("missing inline preview in %v", texts)
	}
	if slices.Contains(texts, "[Rework requested for #T-16]\n\nContinue the read-only audit from existing findings.") {
		t.Fatalf("full detail should start collapsed in %v", texts)
	}
	if err := tt.Click("任务指令 · 14:36"); err != nil {
		t.Fatalf("click trigger row: %v", err)
	}
	tt.Frame()
	if !slices.Contains(tt.Texts(), "[Rework requested for #T-16]\n\nContinue the read-only audit from existing findings.") {
		t.Fatalf("full detail not shown after clicking trigger row: %v", tt.Texts())
	}
}
