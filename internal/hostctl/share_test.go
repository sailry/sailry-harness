package hostctl

import (
	"bufio"
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestShareMenuAndOptions(t *testing.T) {
	var output bytes.Buffer
	if err := PrintHelp(&output); err != nil || strings.Contains(output.String(), "  link ") || !strings.Contains(output.String(), "  share ") {
		t.Fatalf("unexpected command help %q: %v", output.String(), err)
	}
	if got := menuArguments("share", "/fixture"); !slices.Equal(got, []string{"share", "--data-dir", "/fixture"}) {
		t.Fatalf("menu lost the profile: %v", got)
	}
	output.Reset()
	if code, err := RunCLI(t.Context(), []string{"share", "--help"}, nil, &output, io.Discard, CLIHandlers{}); code != 0 || err != nil || !strings.Contains(output.String(), "--relay") {
		t.Fatalf("share help %q: %v", output.String(), err)
	}
	for _, args := range [][]string{{"share", "123456"}, {"share", "--data-dir", "relative"}, {"share", "--pairing-service", "http://invalid.example"}} {
		if code, err := RunCLI(t.Context(), args, nil, io.Discard, io.Discard, CLIHandlers{}); code == 0 || err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}

func TestShareRelayMenuAndResolution(t *testing.T) {
	if !link.RemoteAvailable {
		t.Skip("remote disabled")
	}
	ctx := t.Context()
	const addr = "/dns4/relay.example/tcp/443/p2p/12D3KooWQK1wnefoLrcVHbbnf5tLzbopUd3K3bFAoJpA7YJgL5pV"
	presets := []protocol.NetworkPreset{{ID: "offline"}, {ID: "slow"}, {ID: "fast"}}
	for i, p := range presets {
		presets[i].Selection = protocol.NetworkSelection{Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: []string{strings.Replace(addr, "relay", p.ID, 1)}}}
	}
	slow, fast := uint64(130), uint64(20)
	timings := []*uint64{nil, &slow, &fast}
	for _, row := range []struct{ in, want string }{{"", "current"}, {"2", "auto"}, {"3", "direct"}, {"4", "offline"}, {"6", "fast"}, {addr, addr}} {
		var menu bytes.Buffer
		got, err := promptShareRelay(ctx, bufio.NewReader(strings.NewReader(row.in+"\n")), &menu, nil, presets, timings)
		if err != nil || got != row.want || !strings.Contains(menu.String(), "20 ms") {
			t.Fatalf("input %q selected %q (%v), menu %q", row.in, got, err, menu.String())
		}
	}
	for _, choice := range []string{"auto", "fast", strings.Replace(addr, "relay", "fast", 1)} {
		sel, err := resolveShareRelay(ctx, choice, presets, timings)
		urls, parseErr := link.NetworkRelayURLs(ctx, sel)
		if err != nil || parseErr != nil || len(urls) != 1 || !strings.Contains(urls[0], "fast.example") {
			t.Fatalf("choice %q: %v, %v, %v", choice, urls, err, parseErr)
		}
	}
	if _, err := resolveShareRelay(ctx, "auto", presets, []*uint64{nil, nil, nil}); err == nil {
		t.Fatal("auto selected a relay without measurements")
	}
	if _, err := resolveShareRelay(ctx, "unknown", presets, nil); err == nil {
		t.Fatal("accepted missing preset")
	}
}

func TestShareOutputRefreshesAndPreservesLeadingZeros(t *testing.T) {
	var output bytes.Buffer
	input := bufio.NewReader(strings.NewReader(`{"kind":"preparing"}
{"kind":"ready","code":"012345","expires_at_ms":60000}
{"kind":"ready","code":"000001","expires_at_ms":120000}
{"kind":"paired"}
`))
	if err := showShare(t.Context(), input, &output, io.Discard); err != nil || !strings.Contains(output.String(), "012345") || !strings.Contains(output.String(), "000001") {
		t.Fatalf("share output %q: %v", output.String(), err)
	}
}
