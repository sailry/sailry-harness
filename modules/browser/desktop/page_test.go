package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestBrowserSettingsPageInChinese(t *testing.T) {
	const locale = "zh-CN"
	assembly := shell.Assemble(Register)
	catalog := i18n.New(assembly.Locales...)
	s := settings.NewLive()
	s.SetNativePages(assembly.SettingsPages)
	s.Open(settings.Browser)
	s.Browser = settings.BrowserSettings{Supported: true, Enabled: true, Persistent: true}
	var changes []bool
	scans := 0
	s.BrowserActions = &settings.BrowserActions{SetPersistent: func(value bool) { changes = append(changes, value) }, ScanChrome: func() { scans++ }}
	preparations, stores := 0, 0
	s.BrowserActions.OpenEdgeStore = func() { stores++ }
	s.BrowserActions.PrepareExtension = func() { preparations++ }
	view := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, catalog)
		theme.Apply(c, "", theme.Dark)
		settings.Page(c, s, nil, settings.Look{})
	}, 900, 520, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(view.Close)
	defer uitest.CheckSignals(t, view)
	view.SetLocale(locale)
	view.Frame()
	if !view.HasText("从 Chrome 导入") {
		t.Fatalf("the native browser settings page did not show its import control: %q", view.Texts())
	}
	if view.HasText("chrome://inspect") || view.HasText("远程调试") {
		t.Fatalf("browser settings still direct users to debugging: %q", view.Texts())
	}
	retainTitle := catalog.In(locale, "browser_data_local")
	if retain, ok := view.AccessByRole(ui.RoleSwitch, retainTitle); !ok || retain.Disabled {
		t.Fatalf("the persistence switch is missing or disabled: %q", view.Texts())
	}
	for _, text := range view.Texts() {
		if strings.Contains(text, "暂不支持") {
			t.Fatalf("the page reports an unsupported system: %q", view.Texts())
		}
	}
	if os.Getenv("SAILRY_UI_SHOTS") != "" {
		shots := filepath.Join("..", "..", "..", ".runtime", "ui-shots")
		if err := os.MkdirAll(shots, 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(filepath.Join(shots, "browser-settings-zh-CN.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := png.Encode(file, view.Image()); err != nil {
			t.Fatal(err)
		}
	}

	for _, name := range []string{"Chrome", "Edge"} {
		if _, ok := view.AccessByRole(ui.RoleButton, name); ok {
			t.Fatalf("unexpected separate %s setup button", name)
		}
	}
	button, ok := view.AccessByRole(ui.RoleButton, catalog.In(locale, "browser_extension_action"))
	if !ok || button.Disabled || !view.HasText(catalog.In(locale, "browser_extension_title")) {
		t.Fatalf("missing extension setup: %q", view.Texts())
	}
	edge, ok := view.AccessByRole(ui.RoleButton, catalog.In(locale, "browser_edge_store"))
	if !ok || edge.Disabled || edge.Bounds.X >= button.Bounds.X || edge.Bounds.Y != button.Bounds.Y {
		t.Fatalf("expected Edge before folder: found=%v, edge=%v, folder=%v", ok, edge.Bounds, button.Bounds)
	}

	view.Press(edge.Bounds.Center(), 0)
	view.Frame()
	next := *s.BrowserActions
	s.BrowserActions.OpenEdgeStore = func() { t.Fatal("stale Edge action") }
	s.BrowserActions = &next
	start := len(view.Remakes())
	for range 4 {
		s.Refresh()
		view.Frame()
	}
	for _, change := range view.Remakes()[start:] {
		if change.Retired > 0 {
			t.Fatalf("unchanged page replaced controls: %+v", change)
		}
	}
	view.Release(edge.Bounds.Center())
	view.Frame()

	view.Frame()
	if stores != 1 || preparations != 0 {
		t.Fatal("Edge should only run store setup")
	}
	view.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	view.Frame()
	if preparations != 1 || stores != 1 {
		t.Fatalf("got %d preparations for a single click", preparations)
	}
	s.Browser.ExternalStatus = "connections_offline"
	s.Refresh()
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleSwitch, catalog.In(locale, "browser_external_enabled")); ok || !view.HasText(catalog.In(locale, "connections_offline")) {
		t.Fatalf("the offline Node still offered external Browser settings: %q", view.Texts())
	}
	click := func(role ui.AccessRole, title string) {
		t.Helper()
		button, ok := view.AccessByRole(role, title)
		if !ok || button.Disabled {
			t.Fatalf("no enabled %q control: %q", title, view.Texts())
		}
		view.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
		view.Frame()
	}
	click(ui.RoleSwitch, retainTitle)
	click(ui.RoleButton, catalog.In(locale, "browser_import"))
	if !slices.Equal(changes, []bool{false}) || scans != 1 {
		t.Fatalf("offline Node blocked the window's Browser actions: changes %v, scans %d", changes, scans)
	}
}

func TestBrowserSettingsPersistenceWithoutImport(t *testing.T) {
	assembly := shell.Assemble(Register)
	catalog := i18n.New(assembly.Locales...)
	s := settings.NewLive()
	s.SetNativePages(assembly.SettingsPages)
	s.Open(settings.Browser)
	s.Browser = settings.BrowserSettings{PersistenceSupported: true, Enabled: true, ExternalStatus: "connections_offline"}
	var changes []bool
	s.BrowserActions = &settings.BrowserActions{SetPersistent: func(value bool) { changes = append(changes, value) }}
	view := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, catalog)
		theme.Apply(c, "", theme.Dark)
		settings.Page(c, s, nil, settings.Look{})
	}, 820, 480)
	t.Cleanup(view.Close)
	view.SetLocale("zh-CN")
	view.Frame()
	if view.HasText(catalog.In("zh-CN", "browser_import_unavailable")) || view.HasText(catalog.In("zh-CN", "browser_chrome_import")) || !view.HasText("Edge") {
		t.Fatalf("unexpected Windows browser controls: %q", view.Texts())
	}
	title := catalog.In("zh-CN", "browser_data_local")
	control, ok := view.AccessByRole(ui.RoleSwitch, title)
	if !ok || control.Disabled {
		t.Fatalf("missing local persistence switch: %q", view.Texts())
	}
	view.ClickAt(ui.Point{X: control.Bounds.X + control.Bounds.W/2, Y: control.Bounds.Y + control.Bounds.H/2})
	view.Frame()
	if !slices.Equal(changes, []bool{true}) {
		t.Fatalf("unexpected local changes: %v", changes)
	}
}

func TestBrowserImportPickerKeepsPortalDuringImport(t *testing.T) {
	assembly := shell.Assemble(Register)
	catalog := i18n.New(assembly.Locales...)
	s := settings.NewLive()
	s.SetNativePages(assembly.SettingsPages)
	s.Open(settings.Browser)
	s.Browser = settings.BrowserSettings{Supported: true, Enabled: true}
	s.BrowserActions = &settings.BrowserActions{
		ScanChrome: func() {
			s.Browser.Profiles = []settings.BrowserProfile{{ID: "one", Name: "Personal"}, {ID: "two", Name: "Work"}}
			s.Refresh()
		},
		ImportChrome: func(id string) { s.Browser.Importing, s.Browser.ImportingProfile = true, id; s.Refresh() },
	}
	view := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		settings.Page(c, s, nil, settings.Look{})
	}, 940, 760, 1, "en", uitest.Quiet)
	defer view.Close()
	defer uitest.CheckSignals(t, view)
	view.Frame()
	if err := view.Click(catalog.In("en", "browser_import")); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	before := len(view.Remakes())
	if err := view.Click("Personal"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if other, ok := view.AccessByRole(ui.RoleButton, "Work"); !ok || !other.Disabled || s.Browser.ImportingProfile != "one" {
		t.Fatal("missing import progress")
	}
	for _, r := range view.Remakes()[before:] {
		if r.Remade() && r.Made == 0 && r.Retired == 0 {
			t.Errorf("import progress replaced a portal: %+v", r)
		}
	}
}
