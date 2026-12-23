package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

var testCatalog = i18n.New(Locales)

func TestConnectionRelayLabelsOnlyShowMeasuredLatency(t *testing.T) {
	var relay int
	var address string
	millis := uint64(41)
	choices := []settings.RelayChoice{
		{LabelKey: "pairing_relay_direct"},
		{Label: "China (Tencent Cloud)", Millis: &millis},
		{LabelKey: "pairing_relay_custom", Custom: true},
		{Label: "Pending relay", Pending: true},
	}
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Style(style.Padding(24)).Children(func() {
			connectionRelayFields(c, &settings.Model{}, &relay, &address, &choices, false, true)
		})
	}, 420, 320, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	if texts := tt.Texts(); !slices.Contains(texts, "Direct only (LAN)") {
		t.Fatalf("closed selector does not show the plain name: %q", texts)
	}
	trigger, ok := tt.AccessByRole(ui.RoleMenuButton, testCatalog.In("en", "pairing_relay_server"))
	if !ok {
		t.Fatal("connection server selector is missing")
	}
	tt.ClickAt(trigger.Bounds.Center())
	tt.Advance(250 * time.Millisecond)
	if _, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, "Direct only (LAN)"); !ok {
		t.Errorf("selected menu option does not show the plain name: %q", tt.Texts())
	}
	for _, label := range []string{"China (Tencent Cloud)  41 ms", "Custom", "Pending relay"} {
		if _, ok := tt.AccessByRole(ui.RoleMenuItem, label); !ok {
			t.Errorf("missing menu option %q: %q", label, tt.Texts())
		}
	}
	custom, _ := tt.AccessByRole(ui.RoleMenuItem, "Custom")
	tt.ClickAt(custom.Bounds.Center())
	tt.Advance(time.Second)
	field, ok := tt.AccessByRole(ui.RoleTextField, testCatalog.In("en", "pairing_relay_address"))
	if !ok || relay != 2 {
		t.Fatal("custom relay did not reveal its address")
	}
	tt.ClickAt(field.Bounds.Center())
	tt.Type("https://")
	tt.Frame()
	tt.Type("example.test")
	tt.Frame()
	if address != "https://example.test" {
		t.Fatalf("relay address lost focus: %q", address)
	}

}

func TestConnectionHostUpdateEntry(t *testing.T) {
	state := settings.New()
	state.Devices = []viewmodel.Device{{ID: "remote", Name: "Builder", Execution: true, Online: true}, {ID: "phone", Name: "Mobile"}}
	checks, prompts := 0, 0
	state.ConnectionActions = &settings.ConnectionActions{
		HostUpdate: func(id string) settings.HostUpdateRow {
			if id != "remote" {
				t.Fatal(id)
			}
			return settings.HostUpdateRow{Phase: "available", Current: "1.2.3", Target: "1.2.4"}
		},
		CheckHosts:    func() { checks++ },
		RunHostUpdate: func(string, settings.HostUpdateRow) { t.Fatal("update without confirmation") },
	}
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		theme.Apply(c, "", theme.Dark)
		kit.BindConfirmations(c, func(prompt kit.Confirmation, answer func(int)) { prompts++ })
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Style(style.Padding(24)).Children(func() { Page().Render(c, state) })
	}, 720, 780, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
	for _, key := range []string{"host_update_check_all", "host_update"} {
		if err := tt.Click(testCatalog.In("en", key)); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	if checks != 1 || prompts != 1 {
		t.Fatal(checks, prompts, tt.Texts())
	}
}

func TestConnectionsDeviceMonitor(t *testing.T) {
	for _, device := range []viewmodel.Device{
		{ID: "remote", Name: "Remote computer", Execution: true},
		{ID: "phone", Name: "Mobile controller"},
	} {
		t.Run(device.ID, func(t *testing.T) {
			state := settings.New()
			state.Devices = []viewmodel.Device{device}
			inspected := ""
			state.ConnectionActions = &settings.ConnectionActions{Inspect: func(value viewmodel.Device) { inspected = value.ID }}
			tt := uitest.New(func(c *ui.Context) {
				i18n.Bind(c, testCatalog)
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Style(style.Padding(24)).Children(func() { Page().Render(c, state) })
			}, 900, 1000, 1, "en", ui.TesterOptions{})
			t.Cleanup(tt.Close)
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			info, ok := tt.AccessByRole(ui.RoleMenuButton, testCatalog.In("en", "more"))
			if !ok {
				t.Fatal("device has no More menu")
			}
			tt.ClickAt(info.Bounds.Center())
			tt.Advance(250 * time.Millisecond)
			monitor, offered := tt.AccessByRole(ui.RoleMenuItem, testCatalog.In("en", "workspace_host"))
			if offered != device.Execution {
				t.Fatalf("monitor offered for execution=%v: %q", device.Execution, tt.Texts())
			}
			if !device.Execution {
				return
			}
			tt.ClickAt(monitor.Bounds.Center())
			tt.Advance(250 * time.Millisecond)
			if inspected != device.ID {
				t.Fatalf("monitor targeted %q, want %q", inspected, device.ID)
			}
		})
	}
}

// Trusting a host's key leaves the connection pending; canceling the
// prompt ends it. A network save under way keeps its editor.
func TestConnectionPrompts(t *testing.T) {
	state := settings.New()
	m := state.Model
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		Page().Render(c, state)
	}, 900, 700, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	answer := func(key string) (confirmed bool) {
		t.Helper()
		m.ConnectionPending = true
		m.HostTrust = &settings.HostTrust{Host: "example.com:22", Algorithm: "ssh-ed25519", Fingerprint: "SHA256:abc", Confirm: func() { confirmed = true }}
		m.Refresh()
		tt.Frame()
		tt.Advance(time.Second)
		button, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", key))
		if !ok {
			t.Fatalf("no %s: %q", key, tt.Texts())
		}
		tt.ClickAt(button.Bounds.Center())
		tt.Frame()
		tt.Advance(time.Second)
		return confirmed
	}
	if !answer("ssh_trust") || m.HostTrust != nil || !m.ConnectionPending {
		t.Errorf("trusted: prompt %v, pending %v", m.HostTrust, m.ConnectionPending)
	}
	if answer("settings_cancel") || m.HostTrust != nil || m.ConnectionPending {
		t.Errorf("canceled: prompt %v, pending %v", m.HostTrust, m.ConnectionPending)
	}
	m.NetworkEditor = &settings.NetworkEditor{Pending: true}
	m.Refresh()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if m.NetworkEditor == nil {
		t.Fatal("Escape dropped the network editor while it saved")
	}
	m.NetworkEditor.Pending = false
	m.Refresh()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if m.NetworkEditor != nil {
		t.Error("Escape kept an idle network editor")
	}
}

func TestConnectionRows(t *testing.T) {
	local, remote, mobile := strings.Repeat("325e9373", 8), strings.Repeat("c48e0d55", 8), strings.Repeat("5e6f7a8b", 8)
	state := settings.New()
	m := state.Model
	m.Devices = []viewmodel.Device{
		{ID: local, Name: "MacBook Pro", Platform: "macos", Execution: true, Online: true, Local: true, OS: "27.2", Version: "0.1.6"},
		{ID: remote, Name: "build-server", Platform: "linux", Execution: true, Online: true, Route: "p2p", RTT: 18, OS: "24.04", Version: "0.1.6"},
		{ID: strings.Repeat("a1b2c3d4", 8), Name: "Studio PC", Platform: "windows", Execution: true},
		{ID: mobile, Name: "iPhone", Platform: "ios", Online: true, Route: "relay", RTT: 64, Version: "0.1.6"},
	}
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { ui.Column().Style(style.Padding(24, 24)).Children(func() { Page().Render(c, state) }) })
	}, 900, 900, 1, "zh-CN", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.Frame()
	if tt.HasText("MacBook Pro") {
		t.Fatal("the local desktop appeared in the executor list")
	}
	for _, line := range []string{"Sailry 0.1.6", testCatalog.In("zh-CN", "connections_sync_pending"), "iOS"} {
		if !tt.HasText(line) {
			t.Fatalf("no %q: %q", line, tt.Texts())
		}
	}
	if tt.HasText(local) || tt.HasText(remote) || tt.HasText(mobile) {
		t.Fatalf("a row shows a whole Node ID: %q", tt.Texts())
	}
	// A row's status is CrychicUI's ConnectionStatus, named by its
	// label: this computer, the route of a device that is reachable, and
	// offline, each once here.
	for _, key := range []string{"connection_route_p2p", "connection_route_relay", "connections_offline"} {
		label := testCatalog.In("zh-CN", key)
		status, ok := tt.AccessByRole(ui.RoleStatus, label)
		if text, shown := tt.Find(label); !ok || !shown || text.Y < status.Bounds.Y || text.Y+text.H > status.Bounds.Y+status.Bounds.H {
			t.Fatalf("no status %q holding its label: %+v, %q", label, status, tt.Texts())
		}
	}
	// For review: $SAILRY_SNAPSHOTS/settings-connections-status-<mode>.png at 2x.
	if os.Getenv("SAILRY_SNAPSHOTS") != "" {
		for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
			sheet := uitest.New(func(c *ui.Context) {
				i18n.Bind(c, testCatalog)
				theme.Apply(c, "", mode)
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Style(style.Padding(24)).Style(style.Dynamic(func() style.Attr { return style.Background(theme.Of(c).Background) })).Children(func() { Page().Render(c, state) })
			}, 760, 620, 2, "en", ui.TesterOptions{Dark: mode == theme.Dark, Preferences: ui.Preferences{ReduceTransparency: true}})
			t.Cleanup(sheet.Close)
			sheet.Frame()
			sheet.Advance(time.Second)
			sheet.Frame()
			name := map[theme.Mode]string{theme.Light: "light", theme.Dark: "dark"}[mode]
			snapshot(t, "settings-connections-status-"+name, sheet)
		}
	}
	snapshot(t, "connections-rows-zh-CN", tt)
	// Every row keeps its ID in its native menu.
	for name, want := range map[string]struct {
		id   string
		menu []string
	}{
		"build-server": {remote, []string{"复制 ID"}},
		"iPhone":       {mobile, []string{"复制 ID"}},
	} {
		if err := tt.RightClick(name); err != nil {
			t.Fatal(err)
		}
		if menu := tt.Menu(); !slices.Equal(menu, want.menu) {
			t.Fatalf("%s menu: %q", name, menu)
		}
		if err := tt.ChooseMenuItem("复制 ID"); err != nil || tt.Clipboard() != want.id {
			t.Fatalf("%s copied %q: %v", name, tt.Clipboard(), err)
		}
	}
	// A pairing being removed shows it in place of its menu.
	hasRemoval := func() bool {
		return slices.ContainsFunc(tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Name == testCatalog.In("zh-CN", "live_revoke") })
	}
	if hasRemoval() {
		t.Fatal("an idle row shows a removal")
	}
	m.SetConnectionStatus(settings.ConnectionStatus{Revoking: map[string]bool{remote: true}})
	m.Refresh()
	tt.Frame()
	if !hasRemoval() {
		t.Fatal("a row whose pairing is being removed does not show it")
	}
}

// The Add host dialog offers the methods this computer can act on, sends
// one step at a time, and checks an uncertain installation instead of
// sending another.
func TestAddHostFromSettings(t *testing.T) {
	system := hostOS
	t.Cleanup(func() { hostOS = system })
	hostOS = "linux"
	en := func(key string) string { return testCatalog.In("en", key) }
	state := settings.New()
	state.SetNativePages([]settings.NativePage{Page()})
	state.Open(settings.Connections)
	m := state.Model
	var added []settings.ConnectionDraft
	checks := 0
	m.ConnectionActions = &settings.ConnectionActions{
		Add: func(draft settings.ConnectionDraft, _ func(bool)) {
			added, m.ConnectionPending = append(added, draft), true
		},
		CheckStatus: func(func(bool)) { checks, m.ConnectionPending = checks+1, true },
	}
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		settings.Page(c, state, nil, settings.Look{})
	}, 900, 1000, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	click := func(text string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click(text); err != nil {
			t.Fatalf("%s: %v in %q", text, err, tt.Texts())
		}
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	shot := func(name string) { snapshot(t, name, tt) }
	alpha, beta := settings.ProjectChoice{ID: "a", Name: "Alpha"}, settings.ProjectChoice{ID: "b", Name: "Beta"}
	add, found := tt.AccessByRole(ui.RoleButton, en("connections_add_executor"))
	if !found {
		t.Fatal("missing button")
	}
	tt.Press(add.Bounds.Center(), 0)
	tt.Frame()
	m.Devices = slices.Clone(m.Devices)
	start := len(tt.Remakes())
	for range 4 {
		m.Refresh()
		tt.Frame()
	}
	for _, change := range tt.Remakes()[start:] {
		if change.Retired > 0 {
			t.Fatalf("unchanged page replaced controls: %+v", change)
		}
	}
	tt.Release(add.Bounds.Center())
	tt.Frame()
	if !m.Adding() {
		t.Fatal("refresh dropped Add host press")
	}
	m.SetConnectionStatus(settings.ConnectionStatus{Projects: []settings.ProjectChoice{alpha, beta}})
	m.Refresh()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if tt.HasText(en("host_wsl")) || !tt.HasText(en("host_pairing_mode")) || !tt.HasText(en("host_add")) {
		t.Fatalf("pairing mode or platform options: %q", tt.Texts())
	}
	// SSH installation selects the network it advertises and omits SSH Agent and sharing scope.
	click(en("host_ssh_mode"))
	if !tt.HasText(en("pairing_relay_server")) || !tt.HasText(en("ssh_authentication")) {
		t.Fatalf("SSH installation fields: %q", tt.Texts())
	}
	if tt.HasText(en("ssh_agent_short")) || tt.HasText(en("connection_scope")) {
		t.Fatalf("SSH installation should not offer SSH Agent or sharing scope: %q", tt.Texts())
	}
	click(en("host_pairing_mode"))
	if !tt.HasText(en("host_pairing_mode")) || !tt.HasText(en("pairing_connect")) {
		t.Fatalf("returning to pairing mode: %q", tt.Texts())
	}
	click(en("host_ssh_mode"))
	click(en("ssh_key_file"))
	if m.ConnectionDraft().Method != settings.ByKeyFile {
		t.Fatalf("key file method %d: %q", m.ConnectionDraft().Method, tt.Texts())
	}
	shot("connections-add-keyfile-en")
	click(en("host_install"))
	if len(added) != 1 || added[0].Method != settings.ByKeyFile || added[0].Scope != settings.ScopePrivate {
		t.Fatalf("key file install: %+v", added)
	}
	// The step under way cannot start again, and locks its draft.
	click(en("host_install"))
	click(en("ssh_private_key"))
	if len(added) != 1 || m.ConnectionDraft().Method != settings.ByKeyFile {
		t.Fatalf("pending dialog acted: %d installs, method %d", len(added), m.ConnectionDraft().Method)
	}
	// An installation under way lists its steps.
	m.ConnectionStage = "host_install_installing"
	m.Refresh()
	tt.Frame()
	for _, key := range []string{"host_step_connect", "host_install_detecting", "host_install_installing", "host_step_pair"} {
		if !tt.HasText(en(key)) {
			t.Fatalf("no %q step under way: %q", key, tt.Texts())
		}
	}
	shot("connections-add-progress-en")
	// A failed one says why in the dialog, until the next attempt.
	m.ConnectionPending, m.ConnectionStage = false, ""
	m.ConnectionFailure = &settings.ConnectionFailure{Tone: kit.Negative, Title: "host_install_failed", Detail: "permission denied (publickey)"}
	m.Refresh()
	tt.Frame()
	if !slices.Contains(tt.Texts(), en("host_install_failed")+"\npermission denied (publickey)") || tt.HasText(en("host_step_connect")) {
		t.Fatalf("the failure is not in the dialog: %q", tt.Texts())
	}
	shot("connections-add-failed-en")
	click(en("host_install"))
	if m.ConnectionFailure != nil || len(added) != 2 {
		t.Fatalf("another attempt kept the failure %+v, %d installs", m.ConnectionFailure, len(added))
	}
	added = added[:1]
	// An uncertain installation is checked, never sent again.
	m.ConnectionPending = false
	m.SetConnectionStatus(settings.ConnectionStatus{Recovery: true, Projects: []settings.ProjectChoice{alpha, beta}})
	m.Refresh()
	tt.Frame()
	if tt.HasText(en("host_install")) || !tt.HasText(en("host_check_status")) {
		t.Fatalf("uncertain installation: %q", tt.Texts())
	}
	shot("connections-add-check-en")
	click(en("ssh_private_key"))
	click(en("host_check_status"))
	click(en("host_check_status"))
	if checks != 1 || len(added) != 1 || m.ConnectionDraft().Method != settings.ByKeyFile {
		t.Fatalf("%d checks, %d installs, method %d", checks, len(added), m.ConnectionDraft().Method)
	}
	// A secret left blank keeps the one saved for the same method.
	m.ConnectionPending = false
	m.SetConnectionStatus(settings.ConnectionStatus{Saved: settings.ByPrivateKey})
	m.Refresh()
	click(en("ssh_private_key"))
	if !tt.HasText(en("ssh_keep_credential")) {
		t.Fatalf("no hint for the saved credential: %q", tt.Texts())
	}
	shot("connections-add-key-en")
	click(en("ssh_key_file"))
	if tt.HasText(en("ssh_keep_credential")) {
		t.Fatal("another method offers to keep the saved credential")
	}
	// Windows offers WSL instead of the agent, with the distributions
	// the Node found.
	hostOS = "windows"
	state.AddHost()
	m.SetConnectionStatus(settings.ConnectionStatus{DistributionsLoaded: true})
	m.Refresh()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText(en("host_wsl")) || tt.HasText(en("ssh_agent_short")) {
		t.Fatalf("methods on Windows: %q", tt.Texts())
	}
	click(en("host_wsl"))
	if !tt.HasText(en("host_wsl_empty")) || tt.HasText(en("connection_scope")) {
		t.Fatalf("WSL without distributions: %q", tt.Texts())
	}
	click(en("host_install"))
	if len(added) != 1 {
		t.Fatalf("installed without a distribution: %+v", added)
	}
	m.SetConnectionStatus(settings.ConnectionStatus{DistributionsLoaded: true, Distributions: []string{"Ubuntu", "Debian"}})
	m.Refresh()
	tt.Frame()
	shot("connections-add-wsl-en")
	click(en("host_install"))
	if len(added) != 2 || added[1].Method != settings.ByWSL || added[1].Distribution != "Ubuntu" {
		t.Fatalf("WSL install: %+v", added)
	}
	state.AddHost()
	m.ConnectionForm().Method = settings.ByWSL
	m.SetConnectionStatus(settings.ConnectionStatus{WSLUnavailable: true})
	m.Refresh()
	tt.Frame()
	if tt.HasText(en("host_wsl")) || !tt.HasText(en("host_ssh_mode")) || m.ConnectionDraft().Method != settings.ByPairing || !tt.HasText(en("pairing_connect")) {
		t.Fatalf("without a Host feed, WSL should fall back to pairing and leave SSH available: %q", tt.Texts())
	}

	// Without an SSH module (stock Harness), Install via SSH is hidden and
	// an SSH method draft falls back to pairing.
	hostOS = "darwin"
	state.AddHost()
	m.ConnectionForm().Method = settings.ByPassword
	m.SetConnectionStatus(settings.ConnectionStatus{SSHUnavailable: true})
	m.Refresh()
	tt.Frame()
	if tt.HasText(en("host_ssh_mode")) {
		t.Fatalf("SSH installation tab shown when SSHUnavailable: %q", tt.Texts())
	}
	if m.ConnectionDraft().Method != settings.ByPairing || !tt.HasText(en("pairing_connect")) {
		t.Fatalf("method did not fall back to pairing when SSHUnavailable: method=%d texts=%q", m.ConnectionDraft().Method, tt.Texts())
	}
}

func TestDevicePairingEntryRoles(t *testing.T) {
	s := settings.New()
	s.Live = true
	s.Devices = []viewmodel.Device{
		{ID: "executor", Name: "Executor", Execution: true, SyncStatus: "failed", SyncError: "package missing", CachedPlugins: 3},
		{ID: "desktop", Name: "Controller desktop", Controller: true},
		{ID: "phone", Name: "Phone"},
	}
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { Page().Render(c, s) })
	}, 480, 640, 1, "en", ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	frame := func() { s.Refresh(); tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	frame()
	if !tt.HasText("Sync failed: package missing · 3 cached plugins") {
		t.Fatalf("executor sync failure: %q", tt.Texts())
	}
	if tt.HasText("Controller desktop") || !tt.HasText("Phone") {
		t.Fatalf("phone list contained incorrect devices: %q", tt.Texts())
	}
	s.JoinExecutor()
	s.Share = settings.ShareState{Kind: "ready", Code: "001234"}
	frame()
	var digits []string
	for _, label := range tt.Texts() {
		if len(label) == 1 && label[0] >= '0' && label[0] <= '9' {
			digits = append(digits, label)
		}
	}
	if !s.Sharing() || tt.HasText("001234") || strings.Join(digits, "") != "001234" {
		t.Fatalf("no executor share code: %q", tt.Texts())
	}
	if err := tt.Click(testCatalog.In("en", "menu_copy")); err != nil || tt.Clipboard() != "001234" {
		t.Fatal("copy code including leading zeroes", err)
	}
	tt.SetLocale("zh-CN")
	frame()
	snapshot(t, "executor-pin", tt)
	tt.Resize(300, 640)
	s.Share.Code = "123456"
	frame()
	bounds, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("zh-CN", "menu_copy"))
	if !ok {
		t.Fatal("narrow invitation has no copy button")
	}
	previous := bounds.Bounds.X
	for _, digit := range []string{"1", "2", "3", "4", "5", "6"} {
		rect, found := tt.Find(digit)
		if !found || rect.X < previous || rect.X+rect.W > bounds.Bounds.X+bounds.Bounds.W || rect.X+rect.W > 300 {
			t.Fatalf("narrow invitation digit %s at %+v, button %+v", digit, rect, bounds.Bounds)
		}
		previous = rect.X + rect.W
	}
	tt.Resize(480, 640)
	tt.SetLocale("en")
	s.ConnectPhone()
	s.Share = settings.ShareState{Kind: "ready", Code: "001234", PhoneQR: "sailry://pair?role=remote&code=001234"}
	frame()
	if !s.Sharing() || tt.HasText("001234") || !tt.HasText(testCatalog.In("en", "pairing_refresh_hint")) {
		t.Fatalf("unexpected phone invitation: %q", tt.Texts())
	}
	if !tt.HasText(testCatalog.In("en", "pairing_phone_scan_hint")) || !tt.HasText("0") || !tt.HasText("4") {
		t.Fatalf("phone code and scan option must appear together: %q", tt.Texts())
	}
	tt.SetClipboard("")
	if err := tt.Click(testCatalog.In("en", "menu_copy")); err != nil || tt.Clipboard() != "001234" {
		t.Fatalf("copy phone pairing code: %q, %v", tt.Clipboard(), err)
	}
	tt.SetLocale("zh-CN")
	frame()
	snapshot(t, "phone-qr", tt)
	tt.SetLocale("en")
	for _, kind := range []string{"retrying", "checking", "failed"} {
		s.Share.Kind = kind
		frame()
		if tt.HasText("4") || tt.HasText(testCatalog.In("en", "pairing_phone_scan_hint")) || tt.HasText(testCatalog.In("en", "pairing_refresh_hint")) {
			t.Fatalf("stale pairing invitation during %s: %q", kind, tt.Texts())
		}
	}
	s.AddHost()
	frame()
	if s.Sharing() || !tt.HasText(testCatalog.In("en", "host_pairing_mode")) || !tt.HasText(testCatalog.In("en", "pairing_connect")) {
		t.Fatalf("unexpected executor add pairing form: %q", tt.Texts())
	}
}

func snapshot(t *testing.T, name string, tt *ui.Tester) {
	t.Helper()
	dir := os.Getenv("SAILRY_SNAPSHOTS")
	if dir == "" {
		return
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestRelayChoicesNeverUseRawAddressesAsLabels(t *testing.T) {
	for _, addr := range []string{"https://relay.example:4001", "/dns4/relay.example/tcp/4001", "192.0.2.1:4001", "relay.example", "West (relay.example)", "relay.example 33 ms", "[2001:db8::4]:4001"} {
		index, address := 1, ""
		choices := []settings.RelayChoice{{Label: "U.S. West"}, {Label: addr}, {Custom: true}}
		tt := uitest.New(func(c *ui.Context) {
			i18n.Bind(c, testCatalog)
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { connectionRelayFields(c, &settings.Model{}, &index, &address, &choices, false, true) })
		}, 420, 320, 1, "en", ui.TesterOptions{})
		t.Cleanup(tt.Close)
		tt.Frame()
		if tt.HasText(addr) || !tt.HasText(testCatalog.In("en", "pairing_relay_selected")) {
			t.Errorf("raw server visible: %q", tt.Texts())
		}
		trigger, ok := tt.AccessByRole(ui.RoleMenuButton, testCatalog.In("en", "pairing_relay_server"))
		if !ok {
			t.Fatal("missing relay picker")
		}
		tt.ClickAt(trigger.Bounds.Center())
		tt.Advance(time.Second)
		option, ok := tt.AccessByRole(ui.RoleMenuItem, "U.S. West")
		if !ok {
			t.Fatalf("named relay not offered: %q", tt.Texts())
		}
		tt.ClickAt(option.Bounds.Center())
		tt.Advance(time.Second)
		if index != 0 {
			t.Fatal("relay choice did not update")
		}
		tt.Frame()
		if !tt.HasText("U.S. West") {
			t.Errorf("named relay hidden: %q", tt.Texts())
		}
	}
}

func TestConnectionsRenameHost(t *testing.T) {
	state := settings.New()
	state.Devices = []viewmodel.Device{
		{ID: "01234567abcd", Name: "debian", Execution: true},
		{ID: "98765432dcba", Name: "debian", Execution: true},
	}
	var id, alias string
	state.ConnectionActions = &settings.ConnectionActions{RenameHost: func(target, name string) bool {
		id, alias = target, name
		return true
	}}
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Style(style.Padding(24)).Children(func() { Page().Render(c, state) })
	}, 900, 800, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText("debian (01234567)") || !tt.HasText("debian (98765432)") {
		t.Fatal(tt.Texts())
	}
	click := func(role ui.AccessRole, key string) {
		t.Helper()
		info, ok := tt.AccessByRole(role, testCatalog.In("en", key))
		if !ok {
			t.Fatalf("missing %s: %q", key, tt.Texts())
		}
		tt.ClickAt(info.Bounds.Center())
		tt.Advance(250 * time.Millisecond)
	}
	click(ui.RoleMenuButton, "more")
	click(ui.RoleMenuItem, "workspace_rename")
	click(ui.RoleTextField, "settings_name")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("  Build lab  ")
	tt.Frame()
	click(ui.RoleButton, "settings_save")
	if id != "01234567abcd" || alias != "Build lab" {
		t.Fatalf("saved %q for %q", alias, id)
	}
}

func TestInvitationRetainsCopyOnResize(t *testing.T) {
	for _, phone := range []bool{false, true} {
		name := "executor"
		if phone {
			name = "phone"
		}
		t.Run(name, func(t *testing.T) {
			s := settings.New()
			s.Live = true
			if phone {
				s.ConnectPhone()
			} else {
				s.JoinExecutor()
			}
			s.Share = settings.ShareState{Kind: "ready", Code: "001234", PhoneQR: "sailry://pair?role=remote&code=001234"}
			tt := uitest.Fast(func(c *ui.Context) {
				i18n.Bind(c, testCatalog)
				ui.Dynamic(func() {
					joinExecutor(c, s.Model)
					connectPhone(c, s.Model)
				})
			}, 480, 690, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Advance(time.Second)
			copyAt := func() ui.Point {
				t.Helper()
				b, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", "menu_copy"))
				if !ok {
					t.Fatalf("missing copy action: %q", tt.Texts())
				}
				return b.Bounds.Center()
			}
			for _, width := range []float32{470, 310} {
				tt.SetClipboard("")
				tt.Press(copyAt(), 0)
				tt.Resize(width, 690)
				s.Refresh()
				tt.Frame()
				tt.Release(copyAt())
				if tt.Clipboard() != s.Share.Code {
					t.Fatalf("lost pairing code press at width %v: %q", width, tt.Clipboard())
				}
			}
		})
	}
}

func TestHostDialogsRetainCancelOnResize(t *testing.T) {
	for _, dialog := range []string{"add", "network"} {
		t.Run(dialog, func(t *testing.T) {
			s := settings.New()
			if dialog == "add" {
				s.AddHost()
			} else {
				s.NetworkEditor = &settings.NetworkEditor{}
			}
			tt := uitest.Fast(func(c *ui.Context) {
				i18n.Bind(c, testCatalog)
				ui.Dynamic(func() {
					addHost(c, s.Model)
					connectionDialogs(c, s.Model)
				})
			}, 900, 740, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Advance(time.Second)
			cancelAt := func() ui.Point {
				t.Helper()
				b, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", "settings_cancel"))
				if !ok {
					t.Fatalf("missing cancel: %q", tt.Texts())
				}
				return b.Bounds.Center()
			}
			tt.Press(cancelAt(), 0)
			tt.Resize(890, 740)
			s.Refresh()
			tt.Frame()
			tt.Release(cancelAt())
			tt.Frame()
			if s.Adding() || s.NetworkEditor != nil {
				t.Fatal("resize interrupted cancel")
			}
		})
	}
}

func TestRelayMeasurementKeepsAddressFocused(t *testing.T) {
	m := settings.NewLive().Model
	var relay = 1
	var address string
	millis := uint64(30)
	choices := []settings.RelayChoice{{Label: "West", Millis: &millis}, {Custom: true}}
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		ui.Column().Style(style.Width(style.Fill), style.Padding(16)).Children(func() {
			connectionRelayFields(c, m, &relay, &address, &choices, false, false)
		})
	}, 480, 350, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	label := testCatalog.In("en", "pairing_relay_address")
	field, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok {
		t.Fatalf("missing custom relay field: %q", tt.Texts())
	}
	tt.ClickAt(field.Bounds.Center())
	tt.Type("local")
	tt.Frame()
	millis = 54
	m.Refresh()
	tt.Frame()
	tt.Type("host")
	tt.Frame()
	field, ok = tt.AccessByRole(ui.RoleTextField, label)
	if !ok || !field.Focused || address != "localhost" {
		t.Fatalf("measurement interrupted typing: %+v %q", field, address)
	}
	relay = 0
	m.Refresh()
	tt.Frame()
	if _, ok = tt.AccessByRole(ui.RoleTextField, label); ok {
		t.Fatal("preset selection left the custom address visible")
	}
}
