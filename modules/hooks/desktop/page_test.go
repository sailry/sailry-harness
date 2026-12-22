package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

var testCatalog = i18n.New(Locales)

func TestHooksUseDesktopWithoutProject(t *testing.T) {
	state := settings.NewLive()
	state.SetNativePages([]settings.NativePage{Page()})
	p := pageFor(state.Model)
	state.Open(settings.Hooks)
	local := settings.HookTarget{Node: "local", Host: "composer_host_local"}
	remote := settings.HookTarget{Node: "remote", Host: "Runner"}
	state.ProviderActions.Hosts = func() []settings.ProviderHost {
		return []settings.ProviderHost{
			{Node: local.Node, Local: true, Connected: true},
			{Node: remote.Node, Name: remote.Host, Connected: true},
		}
	}
	state.HooksContext = func() (settings.HookTarget, bool) {
		if state.ManagedNode == remote.Node {
			return remote, true
		}
		return local, true
	}
	saves := 0
	state.SaveHooks = func(settings.HookSettings) bool { t.Fatal("stale hook action"); return false }
	tester := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		theme.Apply(c, "", theme.Dark)
		settings.Page(c, state, nil, settings.Look{})
	}, 940, 700)
	t.Cleanup(tester.Close)
	defer uitest.CheckSignals(t, tester)
	tester.SetLocale("zh-CN")
	tester.Frame()
	label := testCatalog.In("zh-CN", "project_host")
	if _, found := tester.AccessByRole(ui.RoleMenuButton, label); found || state.ManagedNode != "" || !tester.HasText(testCatalog.In("zh-CN", "hooks_empty")) {
		t.Fatalf("desktop hooks exposed an executor picker or lost their empty state: %q", tester.Texts())
	}
	add, found := tester.AccessByRole(ui.RoleButton, testCatalog.In("zh-CN", "hooks_add"))
	if !found {
		t.Fatal("missing button")
	}
	tester.Press(add.Bounds.Center(), 0)
	tester.Frame()
	state.SaveHooks = func(settings.HookSettings) bool { saves++; return true }
	start := len(tester.Remakes())
	for range 4 {
		state.Refresh()
		tester.Frame()
	}
	for _, change := range tester.Remakes()[start:] {
		if change.Retired > 0 {
			t.Fatalf("unchanged page replaced controls: %+v", change)
		}
	}
	tester.Release(add.Bounds.Center())
	tester.Frame()
	if !p.hook.open || p.hook.binding.target != local {
		t.Fatal("the empty host did not open its own hook editor")
	}
	if !p.hook.binding.save(settings.HookSettings{}) || saves != 1 {
		t.Fatal("new editor did not capture latest action")
	}
	saves = 0
	command := testCatalog.In("zh-CN", "hooks_command")
	field, found := tester.AccessByRole(ui.RoleTextField, command)
	if !found || field.Disabled {
		t.Fatalf("missing enabled input: %+v", field)
	}
	tester.ClickAt(ui.Point{X: field.Bounds.X + 10, Y: field.Bounds.Y + 10})
	tester.Type("ma")
	state.Hooks.Revision++
	state.Refresh()
	tester.Frame()
	tester.Type("ke")
	tester.Frame()
	field, found = tester.AccessByRole(ui.RoleTextField, command)
	if !found || !field.Focused || field.Value != "make" || p.hook.script.Command != "make" {
		t.Fatalf("refresh interrupted editing: %+v", field)
	}
	closeLabel := testCatalog.In("zh-CN", "close")
	var submit ui.AccessInfo
	for _, element := range tester.AccessAll() {
		if element.Name == closeLabel && element.Role == ui.RoleButton && element.Bounds.Y > submit.Bounds.Y {
			submit = element
		}
	}
	if submit.Bounds.W == 0 {
		t.Fatal("the hook editor has no submit button")
	}
	tester.ClickAt(ui.Point{X: submit.Bounds.X + submit.Bounds.W/2, Y: submit.Bounds.Y + submit.Bounds.H/2})
	tester.Frame()
	if saves != 0 || !p.hook.open {
		t.Fatal("the stale hook editor submitted or discarded its draft")
	}
	state.ManagedNode = remote.Node
	state.Refresh()
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleTextField, command); ok || p.hook.open || saves != 0 {
		t.Fatal("old hook editor survived the target switch")
	}
}

func TestHookDraftChecks(t *testing.T) {
	t.Run("hook consent reports the captured Node sandbox capability", func(t *testing.T) {
		m := &settings.Model{HooksSandboxed: func() bool { return false }}
		if got := hookScope(m); got != "hooks_scope_workspace" {
			t.Fatalf("preview scope = %q", got)
		}
		m.Live = true
		if got := hookScope(m); got != "hooks_scope_windows" {
			t.Fatalf("Windows scope = %q", got)
		}
		m.HooksSandboxed = func() bool { return true }
		if got := hookScope(m); got != "hooks_scope_workspace" {
			t.Fatalf("sandbox scope = %q", got)
		}
	})
	e := hookEditor{script: preview.Hook{Command: "make"}, timeout: "x"}
	if e.Check() != "hooks_invalid" {
		t.Error("bad timeout accepted")
	}
	e.timeout = "60001"
	if e.Check() != "hooks_invalid" {
		t.Error("oversized hook timeout accepted")
	}
	e.timeout = "500"
	if e.Check() != "" || e.script.TimeoutMS != 500 {
		t.Errorf("good hook refused: %+v", e.script)
	}
}
