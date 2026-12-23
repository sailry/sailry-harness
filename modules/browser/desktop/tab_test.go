package desktop

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestBrowserTabOpenUsesEffectiveShortcut(t *testing.T) {
	assembly := shell.Assemble(Register)
	assembly.EnableProjects = true
	app := shell.NewWithAssembly(preview.Load(), assembly)
	app.BindPanelResources(assembly, shell.PanelResourceHost{BindBrowser: func() {}})
	state := app.Panel
	var current panel.BrowserPage
	mounts := 0
	state.Live = true
	state.BrowserActions = &panel.BrowserActions{
		Page: func(string) panel.BrowserPage { return current },
		View: func(*ui.Context, string) bool { mounts++; return true },
	}
	app.PanelOpen = true
	state.Open(panel.Browser)
	tester := ui.NewTester(func() { app.View(ui.Current()) }, 1280, 800)
	t.Cleanup(tester.Close)
	tester.SetLocale("en")
	address := i18n.In("en", "browser_address")
	focusAddress := func() {
		t.Helper()
		tester.Advance(time.Second)
		tester.Frame()
		if err := tester.Click(address); err != nil || !tester.Focused(address) {
			t.Fatalf("could not focus the Browser address: %v, %q", err, tester.Texts())
		}
	}
	press := func(mods ui.Modifiers, key ui.Key, want int) {
		t.Helper()
		focusAddress()
		tester.Key(mods, key)
		tester.Frame()
		if len(state.Tabs) != want || state.Active != state.Tabs[want-1] {
			t.Fatalf("pressing %v/%v left tabs %v (active %v); want %d", mods, key, state.Tabs, state.Active, want)
		}
	}
	focusAddress()
	before := mounts
	current = panel.BrowserPage{Address: "https://example.test/redirect", Loading: true}
	app.Notify()
	tester.Frame()
	if field, ok := tester.AccessByRole(ui.RoleTextField, address); !ok || !field.Focused || field.Value != current.Address || mounts != before {
		t.Fatalf("navigation replaced the mounted page or lost address focus: %+v, mounts %d -> %d", field, before, mounts)
	}
	press(ui.Cmd, ui.KeyT, 2)

	keys := &app.Settings.Keys
	id := settings.PanelShortcutID(string(panel.Browser))
	keys.Record(id)
	mods := ui.Ctrl | ui.Alt
	if err := keys.Capture(settings.Chord{Mods: mods, Key: ui.KeyJ}); err != "" {
		t.Fatalf("rebinding Browser shortcut: %s", err)
	}
	app.Notify()
	press(ui.Cmd, ui.KeyT, 2)
	press(mods, ui.KeyJ, 3)
	keys.Record(id)
	keys.Clear()
	app.Notify()
	press(mods, ui.KeyJ, 3)
}

func TestBrowserCommandRepeatsAndFailedNavigation(t *testing.T) {
	assembly := shell.Assemble(Register)
	s := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly).Panel
	s.New(panel.Browser)
	page := ui.NewSignal(panel.BrowserPage{Address: "https://example.test/first"})
	var mounts, reloads, picks, inspections int
	s.BrowserActions = &panel.BrowserActions{
		Page:    func(string) panel.BrowserPage { return page.Get() },
		View:    func(*ui.Context, string) bool { mounts++; return true },
		Reload:  func(string) { reloads++ },
		Pick:    func(string) { picks++ },
		Inspect: func(string) { inspections++ },
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, i18n.New(assembly.Locales...))
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { panel.View(c, s, nil, nil) })
	}, 700, 400)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	// Only the translated controls should follow a locale change.
	tt.Frame()
	if mounts != 1 {
		t.Fatalf("initial web view mounts=%d", mounts)
	}
	tt.SetLocale("en")
	tt.Frame()
	if mounts != 1 {
		t.Fatalf("initial localized web view mounts=%d", mounts)
	}
	address := i18n.In("en", "browser_address")
	if !tt.Focused(address) {
		t.Fatal("address field did not take focus")
	}
	press := func(mods ui.Modifiers, key ui.Key) {
		tt.KeyPress(mods, key)
		tt.KeyRepeat(mods, key)
		tt.KeyRelease(mods, key)
	}
	press(ui.Cmd, ui.KeyR)
	press(ui.Cmd|ui.Shift, ui.KeyC)
	press(ui.Cmd|ui.Shift, ui.KeyI)
	if reloads != 1 || picks != 1 || inspections != 1 {
		t.Fatalf("reloads=%d picks=%d inspections=%d", reloads, picks, inspections)
	}
	before := len(tt.Remakes())
	page.Set(panel.BrowserPage{Address: "https://example.test/redirect"})
	tt.Frame()
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() {
			t.Fatalf("redirect rebuilt browser controls: %+v", r)
		}
	}
	if mounts != 1 {
		t.Fatalf("redirect mounted the web view %d times", mounts)
	}
	// Keep the address field distinct from the error subtitle.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("draft")
	previous := ""
	for _, url := range []string{"https://example.test/failed-one", "https://example.test/failed-two"} {
		page.Set(panel.BrowserPage{Address: url, Error: "browser_unavailable"})
		tt.Frame()
		field, ok := tt.AccessByRole(ui.RoleTextField, address)
		if !ok || !field.Focused || field.Value != "draft" || !tt.HasExactText(url) || previous != "" && tt.HasExactText(previous) {
			t.Fatalf("failed navigation to %q: field=%+v texts=%q", url, field, tt.Texts())
		}
		previous = url
	}

	// A tool can navigate the tab while its menu is open.
	page.Set(panel.BrowserPage{})
	tt.Frame()
	if err := tt.Click(i18n.In("en", "more")); err != nil {
		t.Fatal(err)
	}
	inspector := func(disabled bool) ui.AccessInfo {
		t.Helper()
		tt.Advance(time.Second)
		tt.Frame()
		for _, item := range tt.AccessAll() {
			if item.Role == ui.RoleMenuItem && !item.Offscreen && strings.HasPrefix(item.Name, i18n.In("en", "browser_inspect")) {
				if item.Disabled != disabled {
					t.Fatalf("inspector disabled=%v, want %v", item.Disabled, disabled)
				}
				return item
			}
		}
		t.Fatal("missing browser inspector menu item")
		return ui.AccessInfo{}
	}
	inspector(true)
	page.Set(panel.BrowserPage{Address: "https://example.test/tool"})
	item := inspector(false)
	tt.ClickAt(item.Bounds.Center())
	if inspections != 2 {
		t.Fatalf("inspector actions=%d, want one shortcut and one menu click", inspections)
	}
}

func TestLiveBrowserAddressAcrossNavigationAndTabs(t *testing.T) {
	const host = "http://127.0.0.1:8080"
	s := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, shell.Assemble(Register)).Panel
	s.New(panel.Browser)
	first := s.Active
	second := s.AddBrowser(false)
	pages := map[string]panel.BrowserPage{
		first.ID:  {Address: host + "/first", Title: "First page"},
		second.ID: {Address: host + "/second", Title: "Second page"},
	}
	attempts := 0
	revision := ui.NewSignal(0)
	s.BrowserActions = &panel.BrowserActions{
		Page:   func(id string) panel.BrowserPage { revision.Get(); return pages[id] },
		View:   func(*ui.Context, string) bool { return true },
		Reload: func(string) { t.Fatal("the address field reloaded the page") },
		Navigate: func(id, address string) bool {
			attempts++
			if id != first.ID {
				t.Fatalf("submitted on tab %q, want %q", id, first.ID)
			}
			if address == "custom://rejected" {
				return false
			}
			if address != host+"/submit" {
				t.Fatalf("navigation to %q, want %q", address, host+"/submit")
			}
			pages[id] = panel.BrowserPage{Address: address, Loading: true}
			return true
		},
	}
	tester := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { panel.View(c, s, nil, nil) })
	}, 700, 400, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tester.Close)
	tester.SetLocale("en")
	field := func(want string) ui.AccessInfo {
		t.Helper()
		revision.Set(revision.Peek() + 1)
		tester.Frame()
		for _, info := range tester.AccessAll() {
			if info.Role == ui.RoleTextField && info.Name == i18n.In("en", "browser_address") {
				if info.Value != want {
					t.Fatalf("address field = %q, want %q", info.Value, want)
				}
				return info
			}
		}
		t.Fatal("browser address field missing")
		return ui.AccessInfo{}
	}
	typeAddress := func(text string) {
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(text)
	}
	field(host + "/first")
	if active, _ := tester.TextInputActive(); !active {
		t.Fatal("the new browser's address field did not take focus")
	}
	typeAddress("127.0.0.1:8080/submit")
	tester.Key(0, ui.KeyEnter)
	field(host + "/submit")
	pages[first.ID] = panel.BrowserPage{Address: host + "/redirected", Title: "Redirected"}
	field(host + "/redirected")
	if active, _ := tester.TextInputActive(); !active {
		t.Fatal("the redirect took focus from the address field")
	}

	const draft = "custom://rejected"
	tester.Key(ui.Cmd, ui.KeyA)
	pages[first.ID] = panel.BrowserPage{Address: host + "/redirected#typing", Title: "Typing route"}
	tester.Type(draft)
	tester.Key(0, ui.KeyEnter)
	field(draft)
	pages[first.ID] = panel.BrowserPage{Address: host + "/redirected#active", Title: "Active route"}
	field(draft)
	s.Show(second)
	field(host + "/second")
	pages[first.ID] = panel.BrowserPage{Address: host + "/redirected#background", Title: "Background route"}
	field(host + "/second")
	if title := s.Title(nil, first); title != "Background route" {
		t.Fatalf("the background tab is titled %q", title)
	}
	s.Show(first)
	info := field(draft)
	tester.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
	tester.Key(0, ui.KeyEscape)
	field(host + "/redirected#background")
	if attempts != 2 {
		t.Fatalf("the address field submitted %d navigations, want 2", attempts)
	}
}

func TestPanelAddMenuAndModulePageShortcutOpenMultipleBrowsers(t *testing.T) {
	const modPage shell.Page = "module-browser-test"
	assembly := shell.Assemble(Register, func(a *shell.Assembly) {
		a.WorkspacePages = append(a.WorkspacePages, shell.NativePage{
			Page:    modPage,
			Feature: shell.Feature{ID: string(modPage), Label: "Module", Icon: icons.Web},
			BindWindow: func(shell.WindowContext) shell.WindowBinding {
				return shell.WindowBinding{
					Render: func(c *ui.Context) {
						ui.Box().Key("mod-body").Style(style.Width(style.Fill), style.Height(style.Fill))
					},
					Slots: func() shell.WorkspaceSlots {
						return shell.WorkspaceSlots{PanelScope: func() string { return "scope-1" }}
					},
				}
			},
		})
	})
	assembly.EnableProjects = true
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly)
	app.BindWindow(t.Context())
	app.Panel.BrowserActions = &panel.BrowserActions{
		Page: func(string) panel.BrowserPage { return panel.BrowserPage{} },
		View: func(*ui.Context, string) bool { return true },
	}
	app.Navigate(modPage)
	app.SyncNativePages()

	tester := ui.NewTester(func() { app.View(ui.Current()) }, 1280, 800)

	t.Cleanup(tester.Close)
	tester.SetLocale("en")
	tester.Advance(time.Second)
	tester.Frame()

	// Cmd+T on a module panel page opens the first browser tab without leaving the page.
	tester.Key(ui.Cmd, ui.KeyT)
	tester.Advance(time.Second)
	tester.Frame()
	if app.Page != modPage || !app.PanelOpen || len(app.Panel.Tabs) != 1 || app.Panel.Active.Kind != panel.Browser {
		t.Fatalf("first Cmd+T on module page: page=%q open=%v tabs=%v active=%v", app.Page, app.PanelOpen, app.Panel.Tabs, app.Panel.Active)
	}
	first := app.Panel.Active

	// Clicking the right-panel "+" menu -> Browser opens a second distinct browser tab.
	plus, ok := tester.AccessByRole(ui.RoleMenuButton, i18n.In("en", "details"))
	if !ok {
		t.Fatal("right-panel + button not found")
	}
	tester.ClickAt(ui.Point{X: plus.Bounds.X + plus.Bounds.W/2, Y: plus.Bounds.Y + plus.Bounds.H/2})
	tester.Frame()
	browserLabel := i18n.In("en", "resource_browser")
	chosen := false
	for _, info := range tester.AccessAll() {
		if info.Name == browserLabel && info.Bounds.W > 0 &&
			(info.Role == ui.RoleMenuItem || info.Role == ui.RoleMenuItemCheckBox || info.Role == ui.RoleMenuItemRadio) {
			tester.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
			chosen = true
			break
		}
	}
	tester.Frame()
	if !chosen || len(app.Panel.Tabs) != 2 || app.Panel.Active == first || app.Panel.Active.Kind != panel.Browser {
		t.Fatalf("+ menu Browser click (chosen=%v): tabs=%v active=%v", chosen, app.Panel.Tabs, app.Panel.Active)
	}
	second := app.Panel.Active

	// Pressing Cmd+T again while Browser is active (even without MyGo focus in panelPane) opens a third browser tab.
	tester.Key(ui.Cmd, ui.KeyT)
	tester.Frame()
	if app.Page != modPage || len(app.Panel.Tabs) != 3 || app.Panel.Active == second || app.Panel.Active.Kind != panel.Browser {
		t.Fatalf("second Cmd+T on module page: page=%q tabs=%v active=%v", app.Page, app.Panel.Tabs, app.Panel.Active)
	}
}
