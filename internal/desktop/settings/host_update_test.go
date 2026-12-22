package settings

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

type hostUpdateFixture struct {
	model                  *Model
	row                    HostUpdateRow
	view                   *ui.Tester
	calls, checks, prompts int
	prompt                 kit.Confirmation
	answer                 func(int)
	version                string
}

func newHostUpdateFixture(t *testing.T, row HostUpdateRow) *hostUpdateFixture {
	f := &hostUpdateFixture{row: row}
	const id = "12345678-full-id"
	m := &Model{Devices: []viewmodel.Device{
		{ID: "local", Execution: true, Local: true}, {ID: "phone"}, {ID: "controller", Controller: true, Execution: true},
		{ID: id, Execution: true, Online: true, Name: "Builder", Version: "1.0"},
	}}
	f.model = m
	m.ConnectionActions = &ConnectionActions{
		HostUpdate: func(key string) HostUpdateRow {
			if key != id {
				t.Fatalf("unexpected lookup %q", key)
			}
			return f.row
		},
		RunHostUpdate: func(key string, got HostUpdateRow) {
			if key != id || got != f.row {
				t.Fatalf("wrong target %q: %+v", key, got)
			}
			f.calls++
		},
		CheckHosts: func() { f.checks++ },
	}
	f.view = ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, nil)
		theme.Apply(c, "", theme.Light)
		kit.BindConfirmations(c, func(prompt kit.Confirmation, answer func(int)) {
			f.prompts++
			f.prompt, f.answer = prompt, answer
		})
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			m.CheckHostsButton(c)
			for _, d := range m.Devices {
				ui.Effect(func() { m.observe(); f.version = m.HostUpdateVersion(c, d) })
				m.HostUpdateButton(c, d)
			}
		})
	}, 720, 500)
	t.Cleanup(f.view.Close)
	f.view.SetLocale("en")
	f.view.Frame()
	return f
}

func (f *hostUpdateFixture) click(t *testing.T, key string) {
	t.Helper()
	if err := f.view.Click(i18n.In("en", key)); err != nil {
		t.Fatal(err)
	}
	f.view.Frame()
}

func TestHostUpdateConfirmation(t *testing.T) {
	for _, phase := range []string{"available", "retry"} {
		for _, busy := range []bool{false, true} {
			f := newHostUpdateFixture(t, HostUpdateRow{Phase: phase, Target: "2.0", Busy: busy})
			f.click(t, f.row.updateAction())
			key := "host_update_confirm"
			if busy {
				key = "host_update_confirm_busy"
			}
			if f.prompts != 1 || f.calls != 0 || !strings.Contains(f.prompt.Title, "Builder") || !strings.Contains(f.prompt.Message, i18n.In("en", key)) || !strings.Contains(f.prompt.Message, "1.0 → 2.0") || f.version != "1.0 → 2.0" {
				t.Fatalf("wrong confirmation: %+v", f)
			}
			f.answer(1)
			f.view.Frame()
			f.view.Frame()
			if f.prompts != 1 || f.calls != 1 {
				t.Fatalf("not a single authorized call: %+v", f)
			}
		}
	}
}

func TestHostUpdateRejectsChangedSnapshotAndCancel(t *testing.T) {
	for _, change := range []func(*HostUpdateRow){
		nil,
		func(r *HostUpdateRow) { r.Target = "3.0" },
		func(r *HostUpdateRow) { r.Busy = true },
		func(r *HostUpdateRow) { r.Offline = true },
		func(r *HostUpdateRow) { r.Stage = "live_update_verifying" },
		func(r *HostUpdateRow) { r.Phase = "applying" },
	} {
		f := newHostUpdateFixture(t, HostUpdateRow{Phase: "available", Current: "1.0", Target: "2.0"})
		f.click(t, "host_update")
		if f.answer == nil {
			t.Fatal("no prompt")
		}
		if change != nil {
			change(&f.row)
			f.answer(1)
		} else {
			f.answer(0)
		}
		f.view.Frame()
		if f.prompts != 1 || f.calls != 0 {
			t.Fatalf("stale or canceled confirmation: %+v", f)
		}
	}
}

func TestHostUpdateDirectAndDisabled(t *testing.T) {
	for _, phase := range []string{"idle", "current", "success", "failed", "waiting"} {
		f := newHostUpdateFixture(t, HostUpdateRow{Phase: phase, Offline: phase == "waiting"})
		key := "live_update_idle"
		if phase == "waiting" {
			key = "host_update_cancel_wait"
		}
		f.click(t, key)
		if f.calls != 1 || f.prompts != 0 {
			t.Fatalf("%s: expected direct action", phase)
		}
	}
	for phase, key := range map[string]string{"checking": "live_update_checking", "applying": "live_update_verifying", "reconnecting": "chat_reconnecting", "unsupported": "live_update_unavailable", "idle": "live_update_unavailable"} {
		r := HostUpdateRow{Phase: phase, Offline: phase == "idle"}
		if phase == "applying" {
			r.Stage = key
		}
		f := newHostUpdateFixture(t, r)
		b, ok := f.view.AccessByRole(ui.RoleButton, i18n.In("en", key))
		if !ok || !b.Disabled {
			t.Fatalf("%s: not disabled: %+v", phase, b)
		}
		if phase == "unsupported" {
			f.view.MoveTo(ui.Point{X: b.Bounds.X + 12, Y: b.Bounds.Y + 12})
			f.view.Frame()
			f.view.Advance(time.Second)
			f.view.Frame()
			if !strings.Contains(b.Description, i18n.In("en", "host_update_unsupported")) || !f.view.HasText(b.Description) {
				t.Fatalf("disabled button did not explain unsupported updates on hover: %q", b.Description)
			}
		}
		_ = f.view.Click(i18n.In("en", key))
		_ = f.view.Click(i18n.In("en", "host_update_check_all"))
		if f.calls != 0 || f.checks != 0 || f.prompts != 0 {
			t.Fatalf("%s: disabled action fired", phase)
		}
	}
}

func TestHostUpdateStatusAndCheckAll(t *testing.T) {
	f := newHostUpdateFixture(t, HostUpdateRow{})
	label := i18n.In("en", "live_update_idle")
	if _, ok := f.view.AccessNamed(label); ok {
		t.Fatal("empty phase exposed an update action")
	}
	f.row = HostUpdateRow{Phase: "success"}
	f.model.Refresh()
	f.view.Frame()
	f.click(t, "host_update_check_all")
	if f.checks != 1 || f.calls != 0 {
		t.Fatal("check all did not stay separate")
	}
	b, _ := f.view.AccessNamed(label)
	if !strings.Contains(b.Description, i18n.In("en", "host_updated")) {
		t.Fatal(b.Description)
	}
	f.view.Advance(4 * time.Second)
	f.view.Frame()
	b, _ = f.view.AccessNamed(label)
	if !strings.Contains(b.Description, i18n.In("en", "live_update_current")) {
		t.Fatal(b.Description)
	}
	for _, key := range []string{"host_update_verify_failed", "host_update_activity_unknown", "host_update_target_changed", "host_update_unsupported", "live_update_failed"} {
		f.row = HostUpdateRow{Phase: "failed", Error: key}
		f.model.Refresh()
		f.view.Frame()
		b, _ = f.view.AccessNamed(label)
		if !strings.Contains(b.Description, i18n.In("en", key)) || strings.Contains(b.Description, key) {
			t.Fatalf("%s: %s", key, b.Description)
		}
	}
}

func TestHostUpdatePressSurvivesUnrelatedDelivery(t *testing.T) {
	f := newHostUpdateFixture(t, HostUpdateRow{Phase: "available", Target: "2.0"})
	b := findButton(t, f.view, i18n.In("en", f.row.updateAction()))
	point := b.Bounds.Center()
	f.view.Press(point, 0)
	f.view.Frame()
	f.model.Refresh()
	f.view.Frame()
	f.view.Release(point)
	f.view.Frame()
	if f.prompts != 1 || f.calls != 0 || len(f.view.Untracked()) != 0 {
		t.Fatalf("prompt count %d, updates %d, untracked %v", f.prompts, f.calls, f.view.Untracked())
	}
}
