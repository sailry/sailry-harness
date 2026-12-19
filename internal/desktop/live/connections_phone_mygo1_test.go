//go:build mygo1

package live

import (
	"net/url"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/assembly/desktop"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPhoneInvitationRotatesBothCredentialsTogether(t *testing.T) {
	const origin = "https://relay.example"
	for _, code := range []string{"000123", "987651"} {
		state := link.ShareState{Kind: "ready", Code: code}
		phone := connectionShareView(link.PairingRemote, origin, state)
		qr, err := url.Parse(phone.PhoneQR)
		if err != nil || qr.Scheme != "sailry" || qr.Host != "pair" || qr.Query().Get("role") != "remote" || qr.Query().Get("origin") != origin || qr.Query().Get("code") != code || phone.Code != code {
			t.Fatalf("inconsistent invitation for %q: %+v", code, phone)
		}
		if executor := connectionShareView(link.PairingHost, origin, state); executor.PhoneQR != "" || executor.Code != code {
			t.Fatalf("executor credential %+v", executor)
		}
	}
	for _, state := range []link.ShareState{{Kind: "checking", Code: "123456"}, {Kind: "failed", Code: "123456"}, {Kind: "ready", Code: "bad123"}, {Kind: "closed", Code: "123456"}} {
		if share := connectionShareView(link.PairingRemote, origin, state); share.PhoneQR != "" || share.Code != "" || share.Kind == "ready" {
			t.Fatalf("stale or invalid credential %+v", share)
		}
	}
}

func TestInvitationRestoresRouteWithoutLeakingAddress(t *testing.T) {
	saved := protocol.NetworkSelection{Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: []string{"/dns4/primary.example/tcp/4001/p2p/QmS3zcG7LhYZYSJMhyRZvTddvbNUqtt8BJpaSs6mi1K5Va"}}}
	named := protocol.NetworkPreset{ID: "region", Label: protocol.PluginDesktopNavigation{Label: "Region"}, Selection: saved}
	r := &Runtime{ctx: t.Context(), connections: &connectionState{}, App: shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, desktop.Harness())}
	model := r.App.Settings.Model
	r.App.Settings.ConnectPhone()
	picker := r.newConnectionPicker(nil, nil, &saved)
	t.Cleanup(picker.close)
	tt := uitest.New(func(c *ui.Context) {
		ui.OnFrame(func(ui.Frame) bool {
			r.connectionPickerFrame(c, picker)
			return true
		})
	}, 480, 640, 1, "", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	check := func(name string) {
		t.Helper()
		tt.Frame()
		index, addr := picker.draft(model)
		actual, err := picker.draftSelection(index, addr)
		if err != nil || addr != "" || picker.custom(index) || !sameConnectionNetwork(&actual, &saved) {
			t.Fatalf("changed route or displayed address, index=%d, address=%q, value=%+v, err=%v", index, addr, actual, err)
		}
		choice := model.ConnectionRelays[index]
		if choice.Label != name || name == "" && choice.LabelKey != "pairing_relay_selected" {
			t.Fatalf("unexpected server label %+v", choice)
		}
	}
	check("")
	r.acceptConnectionCatalog(picker, nil)
	check("")
	r.acceptConnectionCatalog(picker, []protocol.NetworkPreset{named})
	check("Region")
	r.acceptConnectionCatalog(picker, nil)
	check("")
	picker.setDraft(model, len(picker.choices)-1, "manual.example:4001")
	r.acceptConnectionCatalog(picker, []protocol.NetworkPreset{named})
	if index, addr := picker.draft(model); !picker.custom(index) || addr != "manual.example:4001" {
		t.Fatal("lost explicit custom input during refresh")
	}
}
