package hostctl

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestHostServiceNetworkOptions(t *testing.T) {
	t.Parallel()
	const peerID = "12D3KooWQK1wnefoLrcVHbbnf5tLzbopUd3K3bFAoJpA7YJgL5pV"
	const tcpRelay = "/ip4/127.0.0.1/tcp/30001/p2p/" + peerID
	const quicRelay = "/ip4/127.0.0.1/udp/30002/quic-v1/p2p/12D3KooWDwTirQce1RRKnasT5fPVFgzXCy6SiRgSwrwPGLC7zE91"
	for _, row := range []struct {
		name string
		args []string
		want *link.NetworkScope
	}{
		{"default is loopback", nil, &link.NetworkScope{Bind: "127.0.0.1:0"}},
		{"explicit bind", []string{"--bind", "[::1]:0"}, &link.NetworkScope{Bind: "[::1]:0"}},
		{"internet is direct", []string{"--internet"}, &link.NetworkScope{Internet: true}},
		{"one relay", []string{"--relay", tcpRelay}, &link.NetworkScope{Relays: []string{tcpRelay}}},
		{"two relays", []string{"--relay", tcpRelay, "--relay", quicRelay}, &link.NetworkScope{Relays: []string{tcpRelay, quicRelay}}},
		{"bind with internet", []string{"--bind", "127.0.0.1:0", "--internet"}, nil},
		{"bind with relay", []string{"--bind", "127.0.0.1:0", "--relay", tcpRelay}, nil},
		{"internet with relay", []string{"--internet", "--relay", tcpRelay}, nil},
		{"missing relay", []string{"--relay"}, nil},
		{"legacy HTTPS relay", []string{"--relay", "https://relay.example"}, nil},
		{"unauthenticated relay address", []string{"--relay", "/ip4/127.0.0.1/tcp/30001"}, nil},
		{"repeated peer identity", []string{"--relay", tcpRelay, "--relay", "/ip4/127.0.0.1/tcp/30003/p2p/" + peerID}, nil},
	} {
		t.Run(row.name, func(t *testing.T) {
			options, help, err := ParseService(row.args)
			if !link.RemoteAvailable && row.want != nil && len(row.want.Relays) > 0 {
				var fault *protocol.Fault
				if help || !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeNotConfigured {
					t.Fatalf("expected relay support to be disabled, got %v", err)
				}
				return
			}
			if help || (err == nil) != (row.want != nil) {
				t.Fatalf("service args=%v err=%v help=%v", row.args, err, help)
			}
			if row.want != nil && !reflect.DeepEqual(options.Network, *row.want) {
				t.Fatalf("network scope = %+v, want %+v", options.Network, *row.want)
			}
		})
	}
}

func TestHostServiceTrayAndHeadlessOptions(t *testing.T) {
	t.Parallel()
	trayOpts, help, err := ParseService([]string{"--tray"})
	if err != nil || help || trayOpts.Tray == nil || !*trayOpts.Tray || !trayOpts.Network.Internet {
		t.Fatalf("ParseService(--tray) = %+v, help=%v, err=%v", trayOpts, help, err)
	}
	loopbackTray, help, err := ParseService([]string{"--bind", "127.0.0.1:0", "--tray"})
	if err != nil || help || loopbackTray.Tray == nil || !*loopbackTray.Tray || loopbackTray.Network.Bind != "127.0.0.1:0" || loopbackTray.Network.Internet {
		t.Fatalf("ParseService(--bind --tray) = %+v, help=%v, err=%v", loopbackTray, help, err)
	}
	headlessOpts, help, err := ParseService([]string{"--headless"})
	if err != nil || help || headlessOpts.Tray == nil || *headlessOpts.Tray {
		t.Fatalf("ParseService(--headless) = %+v, help=%v, err=%v", headlessOpts, help, err)
	}
	if _, _, err := ParseService([]string{"--tray", "--headless"}); err == nil {
		t.Fatal("expected --tray --headless conflict to fail")
	}
}
