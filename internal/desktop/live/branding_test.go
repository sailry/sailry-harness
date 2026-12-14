package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestProductNoticeTitle(t *testing.T) {
	cat := i18n.New().WithProductName(func(string) string { return "Example" })
	for _, tc := range []struct{ title, key, want string }{
		{"", "", "Example"}, {"", "app", "Example"}, {"", "updates_completed", "Example was updated"}, {"A Sailry note", "", "A Sailry note"},
	} {
		got, body := localizedNoticeText(&viewmodel.Notice{Title: tc.title, TitleKey: tc.key, Message: "User content"}, "en", cat)
		if got != tc.want || body != "User content" {
			t.Errorf("title=%q body=%q", got, body)
		}
	}
}
