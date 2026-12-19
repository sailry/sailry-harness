package hostui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/protocol"
	"go.yaml.in/yaml/v3"
)

func TestBuildMenuItemsStructureAndLocalization(t *testing.T) {
	t.Parallel()
	empty := BuildMenuItems(MenuState{
		Language:         "zh-CN",
		AppName:          "Sailry Host",
		AutostartEnabled: false,
		ShowPermissions:  true,
		PermissionsReady: 1,
		PermissionsTotal: 3,
	})
	if len(empty) == 0 || empty[1].Label != "暂无已配对主机" || !empty[1].Disabled {
		t.Fatalf("unexpected empty host menu items: %+v", empty)
	}

	rtt := uint64(12)
	idOnline := protocol.NodeID{1, 2, 3, 4}
	idRelay := protocol.NodeID{5, 6, 7, 8}
	idOffline := protocol.NodeID{9, 10, 11, 12}

	var removed protocol.NodeID
	var shared, openedPerms, quitCalled bool
	var toggledAutostart *bool

	items := BuildMenuItems(MenuState{
		Language: "zh-CN",
		AppName:  "Sailry Host",
		Peers: []PeerStatus{
			{ID: idOnline, Name: "MacBook Pro", Online: true, Route: "lan", RTTMS: &rtt},
			{ID: idRelay, Name: "Studio Workstation", Online: true, Route: "relay"},
			{ID: idOffline, Online: false},
		},
		AutostartEnabled:   true,
		ShowPermissions:    true,
		PermissionsReady:   2,
		PermissionsTotal:   3,
		IncludeStatusIcons: true,
		OnShare:            func() { shared = true },
		OnPermissions:      func() { openedPerms = true },
		OnToggleAutostart:  func(next bool) { toggledAutostart = &next },
		OnRemovePeer:       func(id protocol.NodeID) { removed = id },
		OnQuit:             func() { quitCalled = true },
	})

	byID := map[string]*mygo.MenuItem{}
	for _, it := range items {
		if it.ID != "" {
			byID[it.ID] = it
		}
	}

	onlineRow := byID["peer-"+idOnline.String()]
	if onlineRow == nil || onlineRow.Label != "MacBook Pro" || onlineRow.Icon == nil || onlineRow.Badge != "12 ms" {
		t.Fatalf("unexpected online host row: %+v", onlineRow)
	}
	if len(onlineRow.Submenu) != 4 || onlineRow.Submenu[0].Label != "协议: LAN" || onlineRow.Submenu[1].Label != "延迟: 12 ms" {
		t.Fatalf("unexpected online host submenu: %+v", onlineRow.Submenu)
	}
	onlineRow.Submenu[3].Click(onlineRow.Submenu[3], nil)
	if removed != idOnline {
		t.Fatalf("remove callback got %v, want %v", removed, idOnline)
	}

	relayRow := byID["peer-"+idRelay.String()]
	if relayRow == nil || relayRow.Submenu[0].Label != "协议: 中继" || relayRow.Submenu[1].Label != "延迟: —" {
		t.Fatalf("unexpected relay host submenu: %+v", relayRow)
	}

	offlineRow := byID["peer-"+idOffline.String()]
	if offlineRow == nil || offlineRow.Submenu[0].Label != "协议: 离线" || offlineRow.Submenu[1].Label != "延迟: —" {
		t.Fatalf("unexpected offline host submenu: %+v", offlineRow)
	}

	if shareItem := byID["share"]; shareItem == nil || shareItem.Label != "分享" {
		t.Fatalf("missing share menu item: %+v", shareItem)
	} else {
		shareItem.Click(shareItem, nil)
	}
	if permItem := byID["permissions"]; permItem == nil || permItem.Label != "权限引导 (2/3)" {
		t.Fatalf("missing permissions menu item: %+v", permItem)
	} else {
		permItem.Click(permItem, nil)
	}
	if autoItem := byID["autostart"]; autoItem == nil || autoItem.Type != mygo.MenuItemCheckbox || !autoItem.Checked || autoItem.Label != "开机启动" {
		t.Fatalf("missing autostart menu item: %+v", autoItem)
	} else {
		autoItem.Click(nil, nil)
	}
	if quitItem := byID["quit"]; quitItem == nil || !strings.HasPrefix(quitItem.Label, "退出 ") {
		t.Fatalf("missing quit menu item: %+v", quitItem)
	} else {
		quitItem.Click(quitItem, nil)
	}

	if !shared || !openedPerms || toggledAutostart == nil || *toggledAutostart || !quitCalled {
		t.Fatalf("callbacks not invoked properly: shared=%v perms=%v autostart=%v quit=%v", shared, openedPerms, toggledAutostart, quitCalled)
	}
}

func TestPermissionGuideWindowUI(t *testing.T) {
	var authorized permissionflow.Permission
	var revealed, closed bool

	model := &PermissionGuideModel{
		AppName: "Sailry Host",
		Items:   DefaultPermissionItems(),
		OnAuthorize: func(p permissionflow.Permission) {
			authorized = p
		},
		OnRevealApp: func() { revealed = true },
		OnClose:     func() { closed = true },
	}
	model.Items[0].Granted = true

	pc := &PermissionController{model: *model}
	tt := uitest.New(pc.mount, 720, 740, 1, "zh-CN", ui.TesterOptions{})
	if closer, ok := any(tt).(interface{ Close() }); ok {
		t.Cleanup(closer.Close)
	}
	tt.Frame()

	for _, expected := range []string{
		"开启执行端系统权限",
		"已就绪 1 / 3",
		"完全磁盘访问权限",
		"辅助功能",
		"屏幕录制",
		"已授权",
		"待授权",
		"在 Finder 中显示应用",
		"稍后设置",
	} {
		if !tt.HasText(expected) {
			t.Fatalf("Permission Guide missing zh-CN text %q", expected)
		}
	}

	if err := tt.Click("去授权"); err != nil {
		t.Fatalf("Click 去授权: %v", err)
	}
	if authorized != permissionflow.Accessibility {
		t.Fatalf("expected Accessibility authorization click, got %q", authorized)
	}
	if err := tt.Click("在 Finder 中显示应用"); err != nil {
		t.Fatalf("Click 在 Finder 中显示应用: %v", err)
	}
	if !revealed {
		t.Fatal("expected Reveal in Finder click")
	}

	// Simulate closed-loop live permission grant completion across dark & light modes.
	tt.SetDark(true)
	pc.model.Items[1].Granted = true
	pc.model.Items[2].Granted = true
	pc.invalidate()
	tt.Frame()

	for _, expected := range []string{
		"核心权限已全部就绪",
		"已就绪 3 / 3",
		"完成并进入后台",
	} {
		if !tt.HasText(expected) {
			t.Fatalf("Permission Guide completion missing text %q", expected)
		}
	}
	if err := tt.Click("完成并进入后台"); err != nil {
		t.Fatalf("Click 完成并进入后台: %v", err)
	}
	if !closed {
		t.Fatal("expected finish button to close window")
	}

	// Verify English locale as well.
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("All Host Permissions Ready") || !tt.HasText("Ready 3 / 3") {
		t.Fatal("Permission Guide missing English localized strings")
	}
}

func TestPermissionControllerLiveRefresh(t *testing.T) {
	t.Parallel()
	grants := map[permissionflow.Permission]permissionflow.Status{
		permissionflow.FullDiskAccess:  permissionflow.Granted,
		permissionflow.Accessibility:   permissionflow.Denied,
		permissionflow.ScreenRecording: permissionflow.Denied,
	}
	var observedReady, observedTotal int
	pc := NewPermissionController(
		t.Context(),
		"Sailry Host",
		PermissionProbe{
			GOOS:       "darwin",
			Executable: "/Applications/Sailry.app/Contents/MacOS/sailry-host",
			Check: func(p permissionflow.Permission) (permissionflow.Status, error) {
				return grants[p], nil
			},
			Authorize: func(_ context.Context, p permissionflow.Permission) (permissionflow.Status, error) {
				grants[p] = permissionflow.Granted
				return permissionflow.Granted, nil
			},
		},
		func(ready, total int) {
			observedReady, observedTotal = ready, total
		},
		nil,
	)

	ready, total := pc.Refresh()
	if ready != 1 || total != 3 || observedReady != 1 || observedTotal != 3 {
		t.Fatalf("initial Refresh = %d/%d (observed %d/%d), want 1/3", ready, total, observedReady, observedTotal)
	}
	grants[permissionflow.Accessibility] = permissionflow.Granted
	grants[permissionflow.ScreenRecording] = permissionflow.Granted
	ready, total = pc.Refresh()
	if ready != 3 || total != 3 {
		t.Fatalf("updated Refresh = %d/%d, want 3/3", ready, total)
	}
	if got := AppRevealTarget("/Applications/Sailry.app/Contents/MacOS/sailry-host"); got != "/Applications/Sailry.app" {
		t.Fatalf("AppRevealTarget(.app) = %q", got)
	}
}

func TestShareWindowUI(t *testing.T) {
	ms := uint64(18)
	var selectedNode string
	var copied, refreshed bool

	model := &ShareWindowModel{
		AppName:        "Sailry Host",
		SelectedNodeID: "auto",
		Nodes: []ShareNodeOption{
			{ID: "auto", TitleKey: "hostui_share_node_auto", DescKey: "hostui_share_node_auto_desc", LatencyMS: &ms},
			{ID: "direct", TitleKey: "hostui_share_node_direct", DescKey: "hostui_share_node_direct_desc"},
			{ID: "preset/tokyo", Title: "Tokyo Relay", Locales: map[string]string{"zh-CN": "东京中继"}, DescKey: "hostui_share_node_preset_desc", LatencyMS: &ms},
			{ID: "custom", TitleKey: "hostui_share_node_custom", DescKey: "hostui_share_node_custom_desc", Custom: true},
		},
		StateKind:        "ready",
		Code:             "654321",
		RemainingSeconds: 52,
		TotalSeconds:     60,
		OnSelectNode:     func(id string) { selectedNode = id },
		OnCopyCode:       func() { copied = true },
		OnRefreshCode:    func() { refreshed = true },
	}

	sc := &ShareController{model: *model}
	tt := uitest.New(sc.mount, 680, 660, 1, "zh-CN", ui.TesterOptions{})
	if closer, ok := any(tt).(interface{ Close() }); ok {
		t.Cleanup(closer.Close)
	}
	tt.Frame()

	for _, expected := range []string{
		"分享当前执行端",
		"节点选择",
		"智能优选",
		"局域网直连",
		"东京中继",
		"自定义中继",
		"18 ms",
		"配对码",
		"剩余 52 秒有效 · 请在桌面端输入此配对码",
		"复制配对码",
		"刷新配对码",
		"6", "5", "4", "3", "2", "1",
	} {
		if !tt.HasText(expected) {
			t.Fatalf("Share Window missing zh-CN text %q", expected)
		}
	}

	if err := tt.Click("局域网直连"); err != nil {
		t.Fatalf("Click 局域网直连: %v", err)
	}
	if selectedNode != "direct" {
		t.Fatalf("expected node click 'direct', got %q", selectedNode)
	}

	if err := tt.Click("复制配对码"); err != nil {
		t.Fatalf("Click 复制配对码: %v", err)
	}
	if !copied {
		t.Fatal("expected Copy Code button to invoke OnCopyCode")
	}

	if err := tt.Click("刷新配对码"); err != nil {
		t.Fatalf("Click 刷新配对码: %v", err)
	}
	if !refreshed {
		t.Fatal("expected Refresh Code button to invoke OnRefreshCode")
	}

	// Switch to custom relay input view and paired state in dark mode.
	tt.SetDark(true)
	sc.model.SelectedNodeID = "custom"
	sc.model.StateKind = "paired"
	sc.invalidate()
	tt.Frame()
	if !tt.HasText("应用节点") || !tt.HasText("配对成功，设备已加入托盘主机列表") {
		t.Fatal("Share Window missing custom node apply button or paired confirmation")
	}

	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("Share This Host") || !tt.HasText("Node Selection") || !tt.HasText("Executor Pairing Code") {
		t.Fatal("Share Window missing English localized strings")
	}
}

func TestTrayIconAndEnvironmentDetection(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{"darwin", "windows", "linux"} {
		pngBytes, template, err := TrayIconPNG(identity.DefaultDesktop(), goos)
		if err != nil || len(pngBytes) < 64 {
			t.Fatalf("TrayIconPNG(%s) failed: len=%d err=%v", goos, len(pngBytes), err)
		}
		if template != (goos == "darwin") {
			t.Fatalf("TrayIconPNG(%s) template=%v", goos, template)
		}
	}

	env := func(pairs map[string]string) func(string) string {
		return func(k string) string { return pairs[k] }
	}
	if !Available("darwin", env(nil)) {
		t.Fatal("expected darwin GUI session available without SSH_CONNECTION")
	}
	if Available("darwin", env(map[string]string{"SSH_CONNECTION": "1.2.3.4 1234 5.6.7.8 22"})) {
		t.Fatal("expected darwin SSH session to default to headless")
	}
	if Available("windows", env(map[string]string{"SAILRY_HOST_HEADLESS": "1"})) {
		t.Fatal("expected SAILRY_HOST_HEADLESS=1 to disable auto tray")
	}
	if Available("linux", env(nil)) {
		t.Fatal("expected linux without DISPLAY/WAYLAND_DISPLAY to be unavailable")
	}
	if !Available("linux", env(map[string]string{"WAYLAND_DISPLAY": "wayland-0"})) {
		t.Fatal("expected linux with WAYLAND_DISPLAY to be available")
	}
}

func TestLiveShareAndPeerRemoval(t *testing.T) {
	ctx := t.Context()
	type publication struct {
		Ticket  string `json:"ticket"`
		Expires uint64 `json:"expires_at_ms"`
	}
	tickets := make(chan publication, 2)
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/codes":
			var value publication
			if err := json.NewDecoder(r.Body).Decode(&value); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			tickets <- value
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":          "842196",
				"expires_at_ms": value.Expires,
				"cancel_token":  strings.Repeat("b", 64),
			})
		case "/v1/codes/redeem":
			select {
			case ticket := <-tickets:
				_ = json.NewEncoder(w).Encode(ticket)
			default:
				http.NotFound(w, r)
			}
		case "/v1/codes/cancel":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer relay.Close()

	scope := link.NetworkScope{Internet: true}
	hostNode, err := node.StartWithOptions(ctx, filepath.Join(t.TempDir(), "host"), node.Options{
		Headless: true,
		Network:  &scope,
	})
	if err != nil {
		t.Fatalf("start host node: %v", err)
	}
	t.Cleanup(func() { _ = hostNode.Stop(context.Background()) })

	claimantNode, err := node.StartWithOptions(ctx, filepath.Join(t.TempDir(), "claimant"), node.Options{
		Headless: true,
		Network:  &scope,
	})
	if err != nil {
		t.Fatalf("start claimant node: %v", err)
	}
	t.Cleanup(func() { _ = claimantNode.Stop(context.Background()) })

	localCtrl := client.New(link.NewLocal(hostNode.ID(), hostNode.ID(), hostNode))
	t.Cleanup(func() { _ = localCtrl.Close() })

	peers := NewPeerMonitor(ctx, hostNode.Link(), localCtrl, nil)
	t.Cleanup(peers.Close)

	pairedCh := make(chan struct{}, 1)
	share := NewShareController(ctx, "Sailry Host", hostNode.Link(), localCtrl, relay.URL, func() {
		peers.Refresh()
		select {
		case pairedCh <- struct{}{}:
		default:
		}
	}, nil)
	t.Cleanup(share.Destroy)

	var copiedText string
	share.copyClipboard = func(text string) { copiedText = text }
	share.loadNetworkAndShare()

	deadline := time.Now().Add(10 * time.Second)
	var code string
	for time.Now().Before(deadline) {
		share.mu.Lock()
		if share.model.StateKind == "ready" && share.model.Code != "" {
			code = share.model.Code
		}
		share.mu.Unlock()
		if code != "" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if code != "842196" {
		t.Fatalf("expected live pairing code 842196, got %q", code)
	}

	share.copyCode()
	if copiedText != "842196" {
		t.Fatalf("clipboard got %q, want 842196", copiedText)
	}

	if _, err := claimantNode.Link().PairPINForRole(ctx, relay.URL, code, new(link.PairingClaim), link.PairingHost); err != nil {
		t.Fatalf("PairPINForRole: %v", err)
	}

	select {
	case <-pairedCh:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for ShareController onPaired callback")
	}

	var found bool
	for time.Now().Before(time.Now().Add(5 * time.Second)) {
		for _, p := range peers.Snapshot() {
			if p.ID == claimantNode.ID() {
				found = true
				break
			}
		}
		if found {
			break
		}
		peers.discover()
		time.Sleep(50 * time.Millisecond)
	}
	if !found {
		t.Fatalf("paired peer %s missing from PeerMonitor.Snapshot()", claimantNode.ID())
	}

	// Verify RemovePeer revokes trust cleanly via client.RemoveHost + revoke_device.
	removeDone := make(chan error, 1)
	peers.RemovePeer(claimantNode.ID(), func(err error) { removeDone <- err })
	if err := <-removeDone; err != nil {
		t.Fatalf("RemovePeer: %v", err)
	}
	if got := peers.Snapshot(); len(got) != 0 {
		t.Fatalf("expected 0 peers after RemovePeer, got %+v", got)
	}
}

func TestHostUILocaleParity(t *testing.T) {
	t.Parallel()
	enRaw, err := localeFiles.ReadFile("locales/en.yml")
	if err != nil {
		t.Fatalf("read en.yml: %v", err)
	}
	enKeys := map[string]string{}
	if err := yaml.Unmarshal(enRaw, &enKeys); err != nil {
		t.Fatalf("unmarshal en.yml: %v", err)
	}
	for _, lang := range i18n.Languages {
		raw, err := localeFiles.ReadFile("locales/" + lang + ".yml")
		if err != nil {
			t.Fatalf("missing %s.yml: %v", lang, err)
		}
		entries := map[string]string{}
		if err := yaml.Unmarshal(raw, &entries); err != nil {
			t.Fatalf("unmarshal %s.yml: %v", lang, err)
		}
		for key := range enKeys {
			val, ok := entries[key]
			if !ok || strings.TrimSpace(val) == "" {
				t.Errorf("%s.yml missing key %q", lang, key)
				continue
			}
			if key != "hostui_share_custom_placeholder" && (strings.HasSuffix(val, ".") || strings.HasSuffix(val, "。")) {
				t.Errorf("%s.yml key %q has trailing period: %q", lang, key, val)
			}
		}
	}
}
