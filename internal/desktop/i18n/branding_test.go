package i18n

import (
	"strings"
	"testing"
)

func TestProductCopyIsScoped(t *testing.T) {
	source := New()
	const product = "Example %{version}!"
	custom := source.WithProductName(func(string) string { return product })
	for _, lang := range Languages {
		for _, key := range []string{"app", "app_exit_confirm", "permission_disk_help", "menu_quit", "plugins_requires_sailry", "backup_restart_failed", "authorization_callback_return"} {
			got := custom.In(lang, key, "version", "2")
			if !strings.Contains(got, product) || strings.Contains(got, "Sailry") || strings.Contains(got, "%{app}") {
				t.Errorf("%s %s: %q", lang, key, got)
			}
		}
		if got := source.In(lang, "app"); got != "Sailry" {
			t.Errorf("%s default app = %q", lang, got)
		}
	}
	if got := custom.In("en", "app_exit_confirm", "app", "Override"); got != "Quit Override" {
		t.Fatal(got)
	}
	if got := custom.In("en", "plugins_requires_sailry", "version", "%{app}"); got != "Requires "+product+" %{app}" {
		t.Fatal(got)
	}
}
