//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func main() {
	controller := flag.String("controller", "", "private isolated controller directory")
	ticket := flag.String("ticket-file", "", "private Host bootstrap ticket")
	mode := flag.String("mode", "pair", "pair, control, resume or relay")
	relayConfig := flag.String("relay-config", "", "private local relay fixture JSON")
	bind := flag.String("bind", "", "controller direct TCP and QUIC bind address")
	internet := flag.Bool("internet", false, "controller wildcard direct listeners")
	flag.Parse()
	if err := run(*controller, *ticket, *mode, *relayConfig, link.NetworkScope{Bind: *bind, Internet: *internet}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(directory, ticketPath, mode, relayConfig string, scope link.NetworkScope) error {
	if !filepath.IsAbs(directory) {
		return errors.New("absolute private controller directory is required")
	}
	if mode != "pair" && mode != "control" && mode != "resume" && mode != "relay" {
		return errors.New("mode must be pair, control, resume or relay")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if mode == "relay" {
		return runRelay(ctx, directory, relayConfig)
	}
	desktop, err := node.StartWithOptions(ctx, directory, node.Options{Network: &scope})
	if err != nil {
		return err
	}
	stopped := false
	defer func() {
		if !stopped {
			_ = desktop.Stop(context.Background())
		}
	}()
	controller := desktop.Link()
	if mode == "resume" {
		peers, err := controller.Peers(ctx)
		if err != nil {
			return err
		}
		if len(peers) != 1 {
			return errors.New("one persisted fixture peer expected")
		}
		_, err = execute(ctx, controller.Remote(peers[0]), protocol.Command{Kind: "snapshot"}, "resume_snapshot")
		if err == nil {
			emit(map[string]any{"stage": "process_resume", "target": peers[0].ID.String()})
		}
		return err
	}
	var address link.EndpointAddress
	if mode == "control" {
		peers, err := controller.Peers(ctx)
		if err != nil {
			return err
		}
		if len(peers) != 1 {
			return errors.New("one persisted fixture peer expected")
		}
		address = peers[0]
	} else {
		metadata, err := os.Lstat(ticketPath)
		if err != nil {
			return err
		}
		if !metadata.Mode().IsRegular() || metadata.Mode().Perm()&0o077 != 0 || metadata.Size() > 8192 {
			return errors.New("private bootstrap ticket file expected")
		}
		encoded, err := os.ReadFile(ticketPath)
		if err != nil {
			return err
		}
		address, err = controller.Pair(ctx, string(encoded))
		clear(encoded)
		if err != nil {
			return err
		}
	}
	local, err := controller.Address(ctx)
	if err != nil {
		return err
	}
	emit(map[string]any{"stage": "paired", "controller": local.ID.String(), "target": address.ID.String()})
	remote := controller.Remote(address)
	output, err := execute(ctx, remote, protocol.Command{Kind: "snapshot"}, "initial_snapshot")
	if err != nil {
		return err
	}
	if output.Kind != "snapshot" {
		return errors.New("Host snapshot output expected")
	}
	info, err := controller.Inspect(ctx, address)
	if err != nil {
		return err
	}
	if !info.Execution {
		return errors.New("Host must advertise execution")
	}
	emit(map[string]any{"stage": "inspected", "software_version": info.SoftwareVersion, "protocol": info.Protocol, "execution": info.Execution})
	settings, err := readSettings(ctx, remote, "initial_settings")
	if err != nil {
		return err
	}
	original := settings
	changed := settings
	changed.PreventSleep = !original.PreventSleep
	subscription, err := remote.Subscribe(ctx, protocol.Topic{Kind: "node"})
	if err != nil {
		return err
	}
	defer subscription.Close()
	initial, err := subscription.Next(ctx)
	if err != nil {
		return err
	}
	if initial.Kind != "snapshot" {
		return errors.New("initial Node subscription snapshot expected")
	}
	saveRequest := protocol.NewRequest(remote.Target(), protocol.Command{Kind: "save_power_settings", Data: changed})
	savedOutput, err := executeRequest(ctx, remote, saveRequest, "save_settings")
	if err != nil {
		return err
	}
	saved, err := powerSettings(savedOutput)
	if err != nil || saved.Revision != original.Revision+1 || saved.PreventSleep != changed.PreventSleep {
		return errors.New("revision-checked Host settings mutation was not observed")
	}
	for {
		update, err := subscription.Next(ctx)
		if err != nil {
			return err
		}
		if update.Kind != "event" {
			continue
		}
		envelope, ok := update.Data.(*protocol.EventEnvelope)
		if !ok || envelope.Event.Kind != "power_settings_changed" {
			continue
		}
		event, ok := powerSettingsChanged(envelope.Event.Data)
		if !ok || envelope.Node != address.ID || event.Revision != saved.Revision {
			return errors.New("settings subscription event did not match the mutation")
		}
		emit(map[string]any{"stage": "subscription_observed", "cursor": envelope.Cursor, "revision": event.Revision})
		break
	}
	if err := subscription.Close(); err != nil {
		return err
	}
	stopped = true
	if err := desktop.Stop(ctx); err != nil {
		return err
	}
	reconnectedDesktop, err := node.StartWithOptions(ctx, directory, node.Options{Network: &link.NetworkScope{}})
	if err != nil {
		return err
	}
	defer reconnectedDesktop.Stop(context.Background())
	reconnected := reconnectedDesktop.Link()
	identity, err := reconnected.Address(ctx)
	if err != nil || identity.ID != local.ID {
		return errors.New("persisted controller identity changed")
	}
	peers, err := reconnected.Peers(ctx)
	if err != nil {
		return err
	}
	if len(peers) != 1 || peers[0].ID != address.ID {
		return errors.New("persisted paired Host was not restored")
	}
	remote = reconnected.Remote(peers[0])
	recovered, err := readSettings(ctx, remote, "reconnected_settings")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(saved, recovered) {
		return errors.New("Host state changed across controller reconnect")
	}
	emit(map[string]any{"stage": "reconnected", "controller": identity.ID.String(), "target": peers[0].ID.String(), "revision": recovered.Revision})
	replayedOutput, err := executeRequest(ctx, remote, saveRequest, "replay_saved_request")
	if err != nil {
		return err
	}
	replayed, err := powerSettings(replayedOutput)
	if err != nil || !reflect.DeepEqual(replayed, saved) {
		return errors.New("original saved request did not replay its exact outcome")
	}
	afterReplay, err := readSettings(ctx, remote, "read_after_replay")
	if err != nil || !reflect.DeepEqual(afterReplay, saved) {
		return errors.New("original request replay changed the Host state")
	}
	emit(map[string]any{"stage": "original_request_replayed", "request": saveRequest.ID.String(), "revision": afterReplay.Revision})
	original.Revision = recovered.Revision
	restoredOutput, err := execute(ctx, remote, protocol.Command{Kind: "save_power_settings", Data: original}, "restore_settings")
	if err != nil {
		return err
	}
	restored, err := powerSettings(restoredOutput)
	if err != nil {
		return err
	}
	original.Revision++
	if !reflect.DeepEqual(original, restored) {
		return errors.New("fixture settings were not restored")
	}
	emit(map[string]any{"stage": "restored", "revision": restored.Revision})
	return nil
}

func execute(ctx context.Context, remote *link.Remote, command protocol.Command, stage string) (protocol.Output, error) {
	request := protocol.NewRequest(remote.Target(), command)
	return executeRequest(ctx, remote, request, stage)
}

func executeRequest(ctx context.Context, remote *link.Remote, request protocol.Request, stage string) (protocol.Output, error) {
	admission, err := remote.Dispatch(ctx, request)
	if err != nil {
		return protocol.Output{}, err
	}
	if admission.Receipt.ID != request.ID || admission.Receipt.Durable != request.Command.Durable() {
		return protocol.Output{}, errors.New("Host receipt did not match the request")
	}
	emit(map[string]any{"stage": stage, "received": "receipt", "request": request.ID.String(), "durable": admission.Receipt.Durable})
	select {
	case <-ctx.Done():
		return protocol.Output{}, ctx.Err()
	case response, open := <-admission.Completion:
		if !open {
			return protocol.Output{}, errors.New("Host completion is unavailable")
		}
		if response.Fault != nil {
			return protocol.Output{}, response.Fault
		}
		emit(map[string]any{"stage": stage, "received": "completed", "request": request.ID.String(), "output": response.Output.Kind})
		return response.Output, nil
	}
}

func readSettings(ctx context.Context, remote *link.Remote, stage string) (protocol.PowerSettings, error) {
	output, err := execute(ctx, remote, protocol.Command{Kind: "read_power_settings"}, stage)
	if err != nil {
		return protocol.PowerSettings{}, err
	}
	return powerSettings(output)
}

func powerSettings(output protocol.Output) (protocol.PowerSettings, error) {
	if output.Kind != "power_settings" {
		return protocol.PowerSettings{}, errors.New("power settings output expected")
	}
	switch settings := output.Data.(type) {
	case *protocol.PowerSettings:
		return *settings, nil
	case protocol.PowerSettings:
		return settings, nil
	default:
		return protocol.PowerSettings{}, errors.New("typed power settings output expected")
	}
}

func powerSettingsChanged(data any) (protocol.EventPowerSettingsChangedPayload, bool) {
	switch event := data.(type) {
	case *protocol.EventPowerSettingsChangedPayload:
		return *event, event != nil
	case protocol.EventPowerSettingsChangedPayload:
		return event, true
	default:
		return protocol.EventPowerSettingsChangedPayload{}, false
	}
}

func emit(value map[string]any) {
	_ = json.NewEncoder(os.Stdout).Encode(value)
}
