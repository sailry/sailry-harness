//go:build !sailry_no_remote

package live

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/assembly/desktop"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRelayPickerDistinguishesProbeFromReservation(t *testing.T) {
	const relay = "/dns4/primary.example/tcp/4001/p2p/QmS3zcG7LhYZYSJMhyRZvTddvbNUqtt8BJpaSs6mi1K5Va"
	saved := protocol.NetworkSelection{Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: []string{relay}}}
	r := &Runtime{ctx: t.Context(), network: &Network{}, connections: &connectionState{}, App: shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, desktop.Harness())}
	model := &settings.NetworkEditor{}
	picker := r.newConnectionPicker(nil, model, &saved)
	defer picker.close()
	picker.lookup = &connectionRelayLookup{key: encoded(saved), ready: true, result: saved, cancel: func() {}}
	millis := uint64(23)
	picker.choices[model.Relay].millis = &millis
	var ready, waiting string
	tester := uitest.New(func(c *ui.Context) {
		ui.OnFrame(func(ui.Frame) bool {
			r.connectionPickerFrame(c, picker)
			ready, waiting = i18n.T(c, "pairing_relay_ready"), i18n.T(c, "connection_connecting")
			return true
		})
	}, 800, 600, 1, "", ui.TesterOptions{})
	defer tester.Close()
	check := func(registered int, route string, wantReady, wantWaiting bool) {
		t.Helper()
		r.network.relayStatus = link.RelayStatus{Relays: []string{route}, Registered: registered}
		tester.Frame()
		row := model.Relays[model.Relay]
		if !row.Custom || row.Millis == nil || *row.Millis != millis || strings.Contains(row.Label, ready) != wantReady || strings.Contains(row.Label, waiting) != wantWaiting || strings.Contains(row.Label, "primary.example") {
			t.Fatalf("picker label %q, latency %v, expected ready %v and waiting %v", row.Label, row.Millis, wantReady, wantWaiting)
		}
	}
	check(0, relay, false, true)
	check(1, relay, true, false)
	check(0, relay, false, true)
	check(1, "another route", false, false)
	if got, err := picker.draftSelection(model.Relay, model.Address); err != nil || !sameConnectionNetwork(&got, &saved) {
		t.Fatalf("status update changed the saved selection: %+v, %v", got, err)
	}
}

func TestRelaySaveRequiresPublishedCircuit(t *testing.T) {
	const primary = "/dns4/primary.example/tcp/4001/p2p/QmS3zcG7LhYZYSJMhyRZvTddvbNUqtt8BJpaSs6mi1K5Va"
	const backup = "/dns4/backup.example/tcp/4001/p2p/QmSoLV4Bbm51jM9C4gDYZQ9Cy3U6aXMJDAbzgu2fzaDs64"
	selected := &protocol.NetworkSelection{Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: []string{primary, backup}}}
	settings := protocol.NetworkSettings{Selection: selected, Effective: selected}
	id := protocol.NodeID{1}
	for _, tc := range []struct {
		name, hint string
		want       bool
	}{
		{"LAN only", "/ip4/192.0.2.10/tcp/4001", false},
		{"relay without circuit", primary, false},
		{"other relay", strings.Replace(primary, "primary", "other", 1) + "/p2p-circuit", false},
		{"only backup", backup + "/p2p-circuit", true},
	} {
		hint, err := json.Marshal(struct{ Libp2p string }{tc.hint})
		if err != nil {
			t.Fatal(err)
		}
		settings.Address = encoded(link.EndpointAddress{ID: id, Addrs: []json.RawMessage{hint}})
		if got := connectionNetworkConfirmed(settings, id); got != tc.want || connectionNetworkConfirmed(settings, protocol.NodeID{2}) {
			t.Errorf("%s: confirmed = %v, want %v for the correct target only", tc.name, got, tc.want)
		}
	}
	settings.Effective = &protocol.NetworkSelection{Kind: "direct"}
	if !connectionNetworkConfirmed(settings, id) {
		t.Fatal("direct configuration should not require a relay reservation")
	}
}

func TestDesktopRouteChangesCoalesce(t *testing.T) {
	network := &Network{routeChanges: make(chan struct{}, 1)}
	for range 10 {
		network.NetworkChanged()
	}
	if len(network.routeChanges) != 1 {
		t.Fatal("expected one pending route check")
	}
	<-network.routeChanges
	network.NetworkChanged()
	if len(network.routeChanges) != 1 {
		t.Fatal("a change while a check runs must enqueue another check")
	}
}
