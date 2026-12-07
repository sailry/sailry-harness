package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAboutWebsiteRow(t *testing.T) {
	t.Run("renders clickable website link when configured", func(t *testing.T) {
		m := NewLive().Model
		m.ProductName = "Sailry"
		m.Version = "0.4.4"
		m.Website = "https://example.com/"
		tt := ui.NewTester(func(c *ui.Context) { about(c, m) }, 640, 480)
		tt.SetLocale("zh-CN")
		tt.Frame()

		if !tt.HasText("官网") {
			t.Fatalf("missing website row label in About: %v", tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "example.com"); !ok {
			t.Fatalf("missing website button example.com: %+v", tt.AccessAll())
		}
	})

	t.Run("omits website row when empty or invalid scheme", func(t *testing.T) {
		for _, bad := range []string{"", "file:///etc/passwd", "javascript:alert(1)", "https://", "https://user:pass@example.com", "https://:80"} {
			m := NewLive().Model
			m.ProductName = "Sailry"
			m.Version = "0.4.4"
			m.Website = bad
			tt := ui.NewTester(func(c *ui.Context) { about(c, m) }, 640, 480)
			tt.SetLocale("zh-CN")
			tt.Frame()

			if tt.HasText("官网") {
				t.Fatalf("unexpected website row for Website=%q: %v", bad, tt.Texts())
			}
		}
	})

	t.Run("preserves query trailing slash in display", func(t *testing.T) {
		_, display, ok := safeWebsiteURL("https://example.com/docs/?path=a/b/")
		if !ok || display != "example.com/docs?path=a/b/" {
			t.Fatalf("safeWebsiteURL display=%q ok=%v, want example.com/docs?path=a/b/ true", display, ok)
		}
	})
}
