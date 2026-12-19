//go:build mygo1

package application

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/identity"
)

func TestLocalizedDesktopIdentity(t *testing.T) {
	product := identity.Desktop{Name: "Example Desktop", LocalizedNames: map[string]string{"zh-CN": "示例", "zh-TW": "範例"}, Release: identity.DesktopRelease{Package: identity.DesktopPackage{Name: "DifferentBundle"}}}
	catalog := productCatalog(product, "Executable")
	tray := windowsNoticeTray{catalog: catalog}
	for _, tc := range []struct{ locale, name, title string }{
		{"en", "Example Desktop", "Quit Example Desktop"},
		{"zh-CN", "示例", "退出 示例"},
		{"zh-HK", "範例", "退出 範例"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			guard := newGuardTest(nil)
			app := guard.windows[0].app
			applyProduct(app, product, product.Name)
			var got kit.Confirmation
			tester := ui.NewTesterWith(func() {
				c := ui.Current()
				kit.BindConfirmations(c, func(prompt kit.Confirmation, _ func(int)) { got = prompt })
				app.View(c)
			}, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
			defer tester.Close()
			tester.SetLocale(tc.locale)
			if !guard.guard.beforeQuit(false) {
				t.Fatal("quit bypassed confirmation")
			}
			tester.Frame()
			if got.Title != tc.title {
				t.Fatalf("quit title %q, want %q", got.Title, tc.title)
			}
			menu := app.Menu(tc.locale, app.Do)[0]
			items := tray.menu(tc.locale).Items()
			if menu.Label != tc.name || items[0].Label != tc.name || items[1].Role != mygo.RoleQuit || items[1].Label != tc.title || tray.displayName(tc.locale) != tc.name || catalog.In(tc.locale, "app") != tc.name {
				t.Fatalf("window, native menu or tray differs for %q", tc.name)
			}
		})
	}
	if got := productCatalog(identity.Desktop{}, "Local Desktop").In("en", "app_exit_confirm"); got != "Quit Local Desktop" {
		t.Fatal(got)
	}
	if got := i18n.In("en", "app_exit_confirm"); got != "Quit Sailry" {
		t.Fatalf("default catalog changed: %s", got)
	}
}

func TestProductWithoutMarks(t *testing.T) {
	app := newGuardTest(nil).windows[0].app
	applyProduct(app, identity.Desktop{Name: "Example", HideBranding: true}, "Example")
	if !app.HideBranding || app.WelcomeMark != nil || app.Messages.Logo != nil {
		t.Fatal("built-in marks are still present")
	}
	if got := conversationFilename("..", "Local/Example"); got != "Local-Example" {
		t.Fatal(got)
	}
	if got := conversationFilename("User title", "Local/Example"); got != "User title" {
		t.Fatal(got)
	}
}
