package composer

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// serviceOwner records the services a composer opens.
type serviceOwner struct {
	Actions
	opened []int
}

func (o *serviceOwner) OpenService(port int) { o.opened = append(o.opened, port) }

// longCommand is a command far wider than any capsule it could show in.
var longCommand = "npx vite --host 0.0.0.0 --strictPort --config " + strings.Repeat("configs/very/deep/", 12) + "vite.config.ts"

func serviceChipName(port int) string {
	return i18n.In("en", "port_mappings") + ": " + strconv.Itoa(port)
}

// serviceChips lists individual port buttons in window order.
func serviceChips(tester *ui.Tester) []ui.AccessInfo {
	var chips []ui.AccessInfo
	for _, e := range tester.AccessAll() {
		if e.Role == ui.RoleButton && strings.HasPrefix(e.Name, i18n.In("en", "port_mappings")+": ") {
			chips = append(chips, e)
		}
	}
	return chips
}

func pressAt(tester *ui.Tester, e ui.AccessInfo) {
	tester.ClickAt(e.Bounds.Center())
	tester.Advance(time.Second)
	tester.Frame()
}

func pressService(t *testing.T, tester *ui.Tester, port int) ui.AccessInfo {
	t.Helper()
	e, ok := tester.AccessByRole(ui.RoleButton, serviceChipName(port))
	if !ok {
		t.Fatalf("no capsule for %d: %q", port, tester.Texts())
	}
	pressAt(tester, e)
	return e
}

// One distinct port stays a direct capsule however many commands serve it; a press opens
// its service at once, showing no command, which only assistive technology
// reads; a busy or offline port opens nothing.
func TestComposerServicesOpenOnOnePress(t *testing.T) {
	uitest.Parallel(t)
	s := New("")
	owner := &serviceOwner{}
	connected, busy := true, map[int]bool{}
	s.ActivityCallbacks = &ActivityCallbacks{ServiceBusy: func(port int) bool { return busy[port] }}
	running := []Command{
		{ID: "a", Command: longCommand, Ports: []int{5173}},
		{ID: "b", Command: "go run ./cmd/api", Ports: []int{5173}},
	}
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(20), style.Gap(8), style.Align(style.Start)).Children(func() {
			ui.Dynamic(func() { s.observe(ActivityPart); s.services(c, running, connected, owner) })
		})
	}, 600, 200, "en")

	if chips := serviceChips(tester); len(chips) != 1 {
		t.Fatalf("one port shows %d capsules: %q", len(chips), tester.Texts())
	}
	if tester.HasText(longCommand) || tester.HasText("go run ./cmd/api") {
		t.Fatalf("a port capsule shows its command: %q", tester.Texts())
	}
	chip := pressService(t, tester, 5173)
	if chip.Bounds.H != 28 {
		t.Errorf("a port capsule is %v high, not one strip line", chip.Bounds.H)
	}
	if chip.Description != longCommand {
		t.Errorf("the capsule describes %q, not its command", chip.Description)
	}
	if len(owner.opened) != 1 || owner.opened[0] != 5173 {
		t.Fatalf("one press opened %v, not 5173", owner.opened)
	}
	if tester.HasText(longCommand) {
		t.Errorf("opening a service expands its command: %q", tester.Texts())
	}

	busy[5173] = true
	s.Refresh(ActivityPart)
	tester.Frame()
	pressService(t, tester, 5173)
	connected, busy = false, map[int]bool{}
	s.Refresh(ActivityPart)
	tester.Frame()
	pressService(t, tester, 5173)
	if len(owner.opened) != 1 {
		t.Errorf("a busy or offline port opened a service: %v", owner.opened)
	}
}

func TestComposerServicesCountSharesActivityRow(t *testing.T) {
	uitest.Parallel(t)
	const locale = "zh-CN"
	s := New("")
	owner := &serviceOwner{}
	ctx := &Context{Activity: Activity{
		Connected: true,
		Progress:  []conversation.Step{{State: conversation.StepCompleted}, {State: conversation.StepCompleted}, {}, {}},
		Commands:  []Command{{ID: "a", Ports: []int{8800}}, {ID: "b", Ports: []int{8801, 8800}}},
	}}
	ctx.MaxWidth = 415
	tester := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(140, 0, 0, 0)).Children(func() { View(c, s, ctx, owner) })
	}, 415, 480, 2, locale, uitest.Quiet)
	tester.Frame()
	names := []string{
		i18n.In(locale, "task_progress"),
		i18n.In(locale, "background_count", "count", 2) + ": " + i18n.In(locale, "chat_running"),
		i18n.In(locale, "port_count", "count", 2),
	}
	buttons := func() []ui.AccessInfo {
		t.Helper()
		var chips []ui.AccessInfo
		for _, name := range names {
			chip, ok := tester.AccessByRole(ui.RoleButton, name)
			if !ok {
				t.Fatalf("missing %q: %q", name, tester.Texts())
			}
			chips = append(chips, chip)
		}
		return chips
	}
	chips := buttons()
	if !tester.HasText(names[2]) || tester.HasText("8800") || tester.HasText("8801") {
		t.Fatalf("expected only the localized port count: %q", tester.Texts())
	}
	for i, chip := range chips {
		b := chip.Bounds
		t.Logf("%s: %+v", chip.Name, b)
		if b.Y != chips[0].Bounds.Y || b.H != 28 || b.X+b.W > 415-16 {
			t.Errorf("%q not on the activity line: %v", chip.Name, b)
		}
		if i > 0 {
			prev := chips[i-1].Bounds
			if gap := b.X - (prev.X + prev.W); gap != 8 {
				t.Errorf("gap before %q = %v, want 8", chip.Name, gap)
			}
		}
	}
	inputY := func() float32 {
		t.Helper()
		field, ok := tester.AccessByRole(ui.RoleTextField, i18n.In(locale, "composer"))
		if !ok {
			t.Fatal("missing composer input")
		}
		return field.Bounds.Y
	}
	wideY := inputY()
	choose := func(trigger ui.AccessInfo, width float32, port int) {
		t.Helper()
		pressAt(tester, trigger)
		var rows []ui.AccessInfo
		for _, n := range []string{"8800", "8801"} {
			row, ok := tester.AccessByRole(ui.RoleButton, i18n.In(locale, "port_mappings")+": "+n)
			if !ok || !tester.HasText(n) {
				t.Fatalf("missing port %s in popover: %q", n, tester.Texts())
			}
			b := row.Bounds
			t.Logf("width %v port %s: %+v", width, n, b)
			if b.X < 0 || b.X+b.W > width || b.W <= 0 || b.H <= 0 || b.Y+b.H > trigger.Bounds.Y {
				t.Errorf("port %s outside popover above trigger %v: %v", n, trigger.Bounds, b)
			}
			rows = append(rows, row)
		}
		if a, b := rows[0].Bounds, rows[1].Bounds; a.X != b.X || b.Y < a.Y+a.H {
			t.Errorf("expected a list of ports, got %v and %v", a, b)
		}
		pressAt(tester, rows[port-8800])
		if tester.HasText("8800") || tester.HasText("8801") {
			t.Fatal("port list stayed open after selection")
		}
	}
	choose(chips[2], 415, 8800)
	tester.Resize(280, 480)
	tester.Frame()
	tester.Frame()
	if y := inputY(); y != wideY {
		t.Errorf("narrow activity moved the input from %v to %v", wideY, y)
	}
	tester.Scroll(ui.Point{X: 120, Y: chips[0].Bounds.Y + 14}, 1000, 0)
	tester.Advance(time.Second)
	tester.Frame()
	narrow := buttons()[2]
	b := narrow.Bounds
	t.Logf("narrow %s: %+v", narrow.Name, b)
	if b.Y != chips[0].Bounds.Y || b.X < 16 || b.X+b.W > 280-16 || b.W != chips[2].Bounds.W || b.H != 28 {
		t.Errorf("port count not fully visible on the scrolled activity line: %v", b)
	}
	choose(narrow, 280, 8801)
	if len(owner.opened) != 2 || owner.opened[0] != 8800 || owner.opened[1] != 8801 {
		t.Fatalf("port presses opened %v", owner.opened)
	}
}

func TestComposerServicesListFollowsPortState(t *testing.T) {
	uitest.Parallel(t)
	s := New("")
	owner := &serviceOwner{}
	busy := true
	s.ActivityCallbacks = &ActivityCallbacks{
		ServiceLabel: func(port int) string { return strconv.Itoa(port) + " → " + strconv.Itoa(port+10000) },
		ServiceBusy:  func(port int) bool { return busy && port == 8800 },
	}
	ctx := &Context{Activity: Activity{Connected: true, Commands: []Command{{ID: "a", Ports: []int{8800, 8801}}}}}
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.End)).Children(func() { s.activity(c, ctx, owner) })
	}, 400, 320, "en")
	count := i18n.In("en", "port_count", "count", 2)
	trigger, ok := tester.AccessByRole(ui.RoleButton, count)
	if !ok {
		t.Fatalf("missing %q", count)
	}
	pressAt(tester, trigger)
	if !tester.HasText("8801 → 18801") {
		t.Fatalf("missing forwarded label: %q", tester.Texts())
	}
	pressService(t, tester, 8800)
	busy, ctx.Activity.Connected = false, false
	s.Refresh(ActivityPart)
	tester.Frame()
	pressService(t, tester, 8801)
	if len(owner.opened) != 0 {
		t.Fatalf("busy or offline port opened: %v", owner.opened)
	}
	ctx.Activity.Connected = true
	ctx.Activity.Commands[0].Ports = []int{8801}
	s.Refresh(ActivityPart)
	tester.Frame()
	if tester.HasText(count) || tester.HasText("8800 → 18800") {
		t.Fatal("stale port list after returning to one port")
	}
	pressService(t, tester, 8801)
	if len(owner.opened) != 1 || owner.opened[0] != 8801 {
		t.Fatalf("direct forwarded port opened %v", owner.opened)
	}
}

func TestComposerServicesManyPortsScroll(t *testing.T) {
	uitest.Parallel(t)
	s := New("")
	owner := &serviceOwner{}
	var ports []int
	for port := 5101; port <= 5116; port++ {
		ports = append(ports, port)
	}
	running := []Command{{ID: "a", Command: longCommand, Ports: ports}, {ID: "b", Command: "duplicate", Ports: []int{5101, 5102}}}
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.End)).Children(func() {
			s.activity(c, &Context{Activity: Activity{Commands: running, Connected: true}}, owner)
		})
	}, 400, 440, "en")
	count := i18n.In("en", "port_count", "count", len(ports))
	trigger, ok := tester.AccessByRole(ui.RoleButton, count)
	if !ok || len(serviceChips(tester)) != 0 || !tester.HasText(count) {
		t.Fatalf("expected one count for all distinct ports: %q", tester.Texts())
	}
	pressAt(tester, trigger)
	shown := serviceChips(tester)
	if len(shown) != len(ports) || shown[0].Description != longCommand {
		t.Fatalf("expected one row per port with its first command, got %v", shown)
	}
	for i, chip := range shown {
		if chip.Name != serviceChipName(ports[i]) {
			t.Errorf("unexpected port %d: %q", i, chip.Name)
		}
	}
	if tester.HasText(longCommand) || shown[len(shown)-1].Bounds.H > 0 {
		t.Errorf("expected a bounded list without command text: %q", tester.Texts())
	}
	first := shown[0].Bounds
	tester.Scroll(first.Center(), 0, 1000)
	tester.Advance(time.Second)
	tester.Frame()
	last := pressService(t, tester, ports[len(ports)-1])
	if b := last.Bounds; b.H != first.H || b.Y+b.H > trigger.Bounds.Y {
		t.Errorf("last port outside the popover: %v", b)
	}
	if len(owner.opened) != 1 || owner.opened[0] != ports[len(ports)-1] {
		t.Fatalf("a press on the last port opened %v", owner.opened)
	}
}

// Split composers listing the same ports keep them apart: the strips
// build side by side, and a press on one's port opens only its service.
func TestSplitComposerSamePortsStayApart(t *testing.T) {
	uitest.Parallel(t)
	left, right := New(""), New("")
	leftOwner, rightOwner := &serviceOwner{}, &serviceOwner{}
	running := []Command{{Command: "npm run dev", Ports: []int{5173}}}
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(20), style.Gap(24), style.Align(style.Start)).Children(func() {
			ui.Dynamic(func() {
				left.services(c, running, true, leftOwner)
				right.services(c, running, true, rightOwner)
			})
		})
	}, 900, 200, "en")

	var same []ui.AccessInfo
	for _, chip := range serviceChips(tester) {
		if chip.Name == serviceChipName(5173) {
			same = append(same, chip)
		}
	}
	if len(same) != 2 {
		t.Fatalf("the split shows %d capsules for 5173", len(same))
	}
	pressAt(tester, same[1])
	if len(leftOwner.opened) != 0 || len(rightOwner.opened) != 1 || rightOwner.opened[0] != 5173 {
		t.Fatalf("a press on the right's port opened left %v, right %v", leftOwner.opened, rightOwner.opened)
	}
	pressAt(tester, same[0])
	if len(leftOwner.opened) != 1 || len(rightOwner.opened) != 1 {
		t.Errorf("a press on the left's port opened left %v, right %v", leftOwner.opened, rightOwner.opened)
	}
}
