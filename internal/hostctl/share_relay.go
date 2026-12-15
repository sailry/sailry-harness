package hostctl

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var errShareQuit = errors.New("sharing cancelled")

func selectShareRelay(ctx context.Context, controller *client.Client, choice string, input *bufio.Reader, output io.Writer) error {
	out, err := controller.Do(ctx, protocol.Command{Kind: "read_network_settings"})
	if err != nil {
		return err
	}
	settings, err := payload[protocol.NetworkSettings](out.Data)
	if err != nil {
		return err
	}
	if settings.Effective == nil {
		if choice == "" || choice == "direct" {
			_, err := fmt.Fprintln(output, "Using the Host's fixed listener. Start with --internet to enable relay selection.")
			return err
		}
		return errors.New("start the Host with --internet to enable relay selection")
	}
	current, err := link.NetworkRelayURLs(ctx, *settings.Effective)
	if err != nil {
		return err
	}
	var presets []protocol.NetworkPreset
	var timings []*uint64
	if choice != "direct" && !strings.HasPrefix(choice, "/") {
		if _, err := fmt.Fprintln(output, "Loading relay directory..."); err != nil {
			return err
		}
		out, err := controller.Do(ctx, protocol.Command{Kind: "list_network_presets", Data: protocol.CommandListNetworkPresetsPayload{Refresh: true}})
		if err != nil {
			return err
		}
		listing, err := payload[protocol.NetworkListing](out.Data)
		if err != nil {
			return err
		}
		if listing.Unavailable {
			if _, err := fmt.Fprintln(output, "Could not refresh the relay directory."); err != nil {
				return err
			}
		}
		presets = listing.Presets
		if choice == "" || choice == "auto" {
			timings = probeShareRelays(ctx, controller, presets)
		}
	}
	if choice == "" {
		choice, err = promptShareRelay(ctx, input, output, current, presets, timings)
		if err != nil || choice == "current" {
			return err
		}
	}
	selection, err := resolveShareRelay(ctx, choice, presets, timings)
	if err != nil {
		return err
	}
	next, err := link.NetworkRelayURLs(ctx, selection)
	if err != nil {
		return err
	}
	if !slices.Equal(current, next) {
		request := controller.Prepare(protocol.Command{Kind: "save_network_settings", Data: protocol.CommandSaveNetworkSettingsPayload{
			ExpectedRevision: settings.Revision, Selection: selection,
		}})
		if _, err := controller.Settle(ctx, request); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(output, "Host network:", relayDescription(next))
	return err
}

func probeShareRelays(ctx context.Context, controller *client.Client, presets []protocol.NetworkPreset) []*uint64 {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	timings := make([]*uint64, len(presets))
	var pending sync.WaitGroup
	for i, preset := range presets {
		pending.Go(func() {
			out, err := controller.Do(ctx, protocol.Command{Kind: "probe_network", Data: protocol.CommandProbeNetworkPayload{Selection: preset.Selection}})
			if err == nil {
				if latency, err := payload[protocol.NetworkLatency](out.Data); err == nil {
					timings[i] = latency.Millis
				}
			}
		})
	}
	pending.Wait()
	return timings
}

func relayDescription(relays []string) string {
	if len(relays) == 0 {
		return "direct"
	}
	names := make([]string, len(relays))
	for i, addr := range relays {
		names[i] = link.RelayInputAddress(addr)
	}
	return strings.Join(names, ", ")
}

func promptShareRelay(ctx context.Context, input *bufio.Reader, output io.Writer, current []string, presets []protocol.NetworkPreset, timings []*uint64) (string, error) {
	var menu strings.Builder
	fmt.Fprintf(&menu, "  1  Keep current (%s)\n  2  Auto (lowest latency)\n  3  Direct (no relay)\n", relayDescription(current))
	choices := []string{"current", "auto", "direct"}
	for i, preset := range presets {
		latency := "unmeasured"
		if timings[i] != nil {
			latency = fmt.Sprintf("%d ms", *timings[i])
		}
		choices = append(choices, preset.ID)
		fmt.Fprintf(&menu, "  %d  %s (%s)  %s\n", len(choices), preset.Label.Label, preset.ID, latency)
	}
	menu.WriteString("Changes are saved on this Host. Enter a number, relay address or q to quit [1]: ")
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if _, err := io.WriteString(output, menu.String()); err != nil {
		return "", err
	}
	line, err := input.ReadString('\n')
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(line)
	switch value {
	case "":
		return "current", nil
	case "0", "q", "quit":
		return "", errShareQuit
	}
	if n, err := strconv.Atoi(value); err == nil {
		if n < 1 || n > len(choices) {
			return "", errors.New("invalid relay number")
		}
		return choices[n-1], nil
	}
	return value, nil
}

func resolveShareRelay(ctx context.Context, choice string, presets []protocol.NetworkPreset, timings []*uint64) (protocol.NetworkSelection, error) {
	switch choice {
	case "direct":
		return protocol.NetworkSelection{Kind: "direct"}, nil
	case "auto":
		best := -1
		for i, ms := range timings {
			if ms != nil && (best < 0 || *ms < *timings[best]) {
				best = i
			}
		}
		if best < 0 {
			return protocol.NetworkSelection{}, errors.New("no relay responded. Use --relay current or specify a relay address")
		}
		return presets[best].Selection, nil
	}
	for _, preset := range presets {
		if preset.ID == choice {
			return preset.Selection, nil
		}
	}
	if !strings.ContainsAny(choice, ".:/") {
		return protocol.NetworkSelection{}, fmt.Errorf("unknown relay preset %q", choice)
	}
	return link.ResolveNetworkSelection(ctx, protocol.NetworkSelection{Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: []string{choice}}}, presets)
}
