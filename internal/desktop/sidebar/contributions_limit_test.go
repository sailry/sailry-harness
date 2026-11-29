package sidebar

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestNativeSectionLimitTogglesShowMoreAndLess(t *testing.T) {
	s := New(&viewmodel.Data{}, "")
	var rows []SectionRow
	for i := 1; i <= 7; i++ {
		rows = append(rows, SectionRow{Key: fmt.Sprintf("bot-%d", i), Title: fmt.Sprintf("Bot %d", i)})
	}
	s.Sections = func(*ui.Context) []Section {
		return []Section{{Key: "bots", Title: "Bots", Limit: 5, Rows: rows}}
	}
	tt := selectionTester(s)
	tt.Frame()

	moreLabel := i18n.In("en", "sidebar_sessions_more")
	lessLabel := i18n.In("en", "sidebar_sessions_less")
	if _, ok := tt.Find("Bot 5"); !ok {
		t.Fatalf("expected Bot 5 visible initially: %q", tt.Texts())
	}
	if _, ok := tt.Find("Bot 6"); ok {
		t.Fatalf("expected Bot 6 hidden behind Show more: %q", tt.Texts())
	}
	if _, ok := tt.Find(moreLabel); !ok {
		t.Fatalf("expected Show more toggle: %q", tt.Texts())
	}

	if err := tt.Click(moreLabel); err != nil {
		t.Fatalf("click Show more: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("Bot 7"); !ok {
		t.Fatalf("expected Bot 7 visible after Show more: %q", tt.Texts())
	}
	if _, ok := tt.Find(lessLabel); !ok {
		t.Fatalf("expected Show less toggle after expanding: %q", tt.Texts())
	}

	if err := tt.Click(lessLabel); err != nil {
		t.Fatalf("click Show less: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("Bot 6"); ok {
		t.Fatalf("expected Bot 6 hidden after Show less: %q", tt.Texts())
	}
}
