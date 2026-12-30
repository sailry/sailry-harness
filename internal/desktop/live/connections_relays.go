package live

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type connectionChoice struct {
	id        string
	selection *protocol.NetworkSelection
	label     protocol.PluginDesktopNavigation
	pending   bool
	millis    *uint64
}

type connectionPicker struct {
	controller *client.Client
	editor     *settings.NetworkEditor
	ctx        context.Context
	cancel     context.CancelFunc
	choices    []connectionChoice
	catalog    *connectionCatalogLoad
	customPin  *protocol.NetworkSelection
	pinAddress string
	lookup     *connectionRelayLookup
}

type connectionCatalogLoad struct {
	done    chan struct{}
	presets []protocol.NetworkPreset
}

type connectionRelayLookup struct {
	key    string
	cancel context.CancelFunc
	ready  bool
	result protocol.NetworkSelection
	err    error
	uses   []func(protocol.NetworkSelection, error)
}

const connectionRelayDebounce = 650 * time.Millisecond

func (picker *connectionPicker) close() {
	picker.cancel()
}

func (r *Runtime) newConnectionPicker(controller *client.Client, editor *settings.NetworkEditor, selected *protocol.NetworkSelection) *connectionPicker {
	parent := r.ctx
	if editor != nil && r.connections.editor != nil {
		parent = r.connections.editor.ctx
	}
	ctx, cancel := context.WithCancel(parent)
	picker := &connectionPicker{
		controller: controller, editor: editor, ctx: ctx, cancel: cancel,
		choices: []connectionChoice{{id: "direct", selection: &protocol.NetworkSelection{Kind: "direct"}}, {id: "custom"}},
	}
	index, address := 0, ""
	if editor == nil && selected != nil && selected.Kind == "custom" {
		// A saved route can match a named preset once the catalog arrives.
		// Keep it usable without ever filling the editable address field.
		picker.choices = append(picker.choices[:1], connectionChoice{id: "saved", selection: selected}, connectionChoice{id: "custom"})
		index = 1
	} else if address = picker.restoreCustom(selected); address != "" {
		index = 1
	}
	picker.setDraft(r.App.Settings.Model, index, address)
	return picker
}

func (picker *connectionPicker) restoreCustom(selected *protocol.NetworkSelection) string {
	picker.customPin, picker.pinAddress = nil, ""
	if selected != nil && selected.Kind == "custom" {
		if payload, ok := detail[protocol.NetworkSelectionCustomPayload](selected.Data); ok && len(payload.Relays) > 0 {
			picker.customPin, picker.pinAddress = selected, link.RelayInputAddress(payload.Relays[0])
		}
	}
	return picker.pinAddress
}

func (picker *connectionPicker) draft(model *settings.Model) (int, string) {
	if picker.editor != nil {
		return picker.editor.Relay, picker.editor.Address
	}
	draft := model.ConnectionDraft()
	return draft.Relay, draft.Address
}

func (picker *connectionPicker) setDraft(model *settings.Model, index int, address string) {
	if picker.editor != nil {
		picker.editor.Relay, picker.editor.Address = index, address
	} else {
		model.SetConnectionNetwork(index, address)
	}
}

func (picker *connectionPicker) custom(index int) bool {
	return index >= 0 && index < len(picker.choices) && picker.choices[index].id == "custom"
}

func (picker *connectionPicker) draftSelection(index int, address string) (protocol.NetworkSelection, error) {
	if index < 0 || index >= len(picker.choices) {
		return protocol.NetworkSelection{}, connectionFault(protocol.ErrorCodeInvalidRequest, "relay network is required")
	}
	if selected := picker.choices[index].selection; selected != nil {
		return *selected, nil
	}
	address = strings.TrimSpace(address)
	if address == "" {
		return protocol.NetworkSelection{}, connectionFault(protocol.ErrorCodeInvalidRequest, "relay network is required")
	}
	if picker.customPin != nil && picker.pinAddress == address {
		return *picker.customPin, nil
	}
	return protocol.NetworkSelection{Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: []string{address}}}, nil
}

func (r *Runtime) connectionPickerActive(picker *connectionPicker) bool {
	if picker.ctx.Err() != nil || r.connections == nil || !r.connectionsOpen() {
		return false
	}
	if picker.editor == nil {
		model := r.App.Settings.Model
		return r.connections.picker == picker && (model.Sharing() || model.Adding() && model.ConnectionDraft().Method != settings.ByPairing)
	}
	return r.connections.editor != nil && r.connections.editor.picker == picker && r.App.Settings.NetworkEditor == picker.editor
}

func (r *Runtime) connectionPickerFrame(c *ui.Context, picker *connectionPicker) {
	model := r.App.Settings.Model
	index, address := picker.draft(model)
	selected, err := picker.draftSelection(index, address)
	if picker.custom(index) && err == nil {
		lookup := r.startConnectionRelayLookup(picker, selected, connectionRelayDebounce, false)
		if lookup.ready && lookup.err == nil {
			selected = lookup.result
		}
	} else {
		picker.cancelLookup()
	}
	// An installer configures a different machine. Only local editing and
	// sharing can use this desktop's registration, never a draft or a ping.
	var statusKey string
	if picker.editor != nil || model.Sharing() {
		statusKey = connectionRelayStatusKey(r.network.localRelayStatus(), selected)
	}
	choices := make([]settings.RelayChoice, 0, len(picker.choices))
	for i, choice := range picker.choices {
		value := settings.RelayChoice{Label: choice.label.Label, Pending: choice.pending, Millis: choice.millis, Custom: choice.id == "custom"}
		if choice.label.Label == "" {
			value.LabelKey = "pairing_relay_selected"
			if choice.id == "custom" {
				value.LabelKey = "pairing_relay_custom"
			} else if choice.selection != nil && choice.selection.Kind == "direct" {
				value.LabelKey = "pairing_relay_direct"
			}
		} else if translated := choice.label.Locales[i18n.Match(c.Locale())]; translated != "" {
			value.Label = translated
		}
		if i == index && statusKey != "" {
			if value.LabelKey != "" {
				value.Label, value.LabelKey = i18n.T(c, value.LabelKey), ""
			}
			value.Label += "  (" + i18n.T(c, statusKey) + ")"
		}
		choices = append(choices, value)
	}
	if picker.editor != nil {
		picker.editor.Relays = choices
	} else {
		model.ConnectionRelays = choices
	}
}

func connectionRelayStatusKey(status link.RelayStatus, selected protocol.NetworkSelection) string {
	if selected.Kind != "custom" || len(status.Relays) == 0 {
		return ""
	}
	payload, ok := detail[protocol.NetworkSelectionCustomPayload](selected.Data)
	if !ok || len(payload.Relays) != len(status.Relays) {
		return ""
	}
	for _, relay := range status.Relays {
		if !slices.Contains(payload.Relays, relay) {
			return ""
		}
	}
	if status.Registered == 0 {
		return "connection_connecting"
	}
	return "pairing_relay_ready"
}

func (picker *connectionPicker) cancelLookup() {
	if picker.lookup != nil {
		picker.lookup.cancel()
		picker.lookup = nil
		custom := &picker.choices[len(picker.choices)-1]
		custom.pending, custom.millis = false, nil
	}
}

// useConnectionSelection supplies the pin shared with the custom probe, without
// waiting for the probe itself. Named selections and complete multiaddrs only
// need pure validation.
func (r *Runtime) useConnectionSelection(picker *connectionPicker, selected protocol.NetworkSelection, retry bool, use func(protocol.NetworkSelection, error)) {
	_, err := link.NetworkRelayURLs(r.ctx, selected)
	if err == nil {
		use(selected, nil)
		return
	}
	if picker == nil || selected.Kind != "custom" {
		use(protocol.NetworkSelection{}, err)
		return
	}
	index, address := picker.draft(r.App.Settings.Model)
	if !picker.custom(index) {
		use(protocol.NetworkSelection{}, err)
		return
	}
	if current, err := picker.draftSelection(index, address); err != nil || !r.connectionPickerActive(picker) || !sameConnectionNetwork(&current, &selected) {
		use(protocol.NetworkSelection{}, context.Canceled)
		return
	}
	lookup := r.startConnectionRelayLookup(picker, selected, 0, retry)
	if lookup.ready {
		use(lookup.result, lookup.err)
	} else {
		lookup.uses = append(lookup.uses, use)
	}
}

func connectionRelayFailureKey(err error) string {
	if faultCode(err) == protocol.ErrorCodeInvalidRequest {
		return "pairing_relay_invalid"
	}
	return "pairing_relay_failed"
}

func (r *Runtime) connectionRelayLookupActive(picker *connectionPicker, lookup *connectionRelayLookup) bool {
	if !r.connectionPickerActive(picker) || picker.lookup != lookup {
		return false
	}
	index, address := picker.draft(r.App.Settings.Model)
	selected, err := picker.draftSelection(index, address)
	return picker.custom(index) && err == nil && lookup.key == encoded(selected)
}

func (r *Runtime) startConnectionRelayLookup(picker *connectionPicker, input protocol.NetworkSelection, delay time.Duration, retry bool) *connectionRelayLookup {
	key := encoded(input)
	if current := picker.lookup; current != nil && current.key == key && (!retry || current.err == nil) {
		return current
	}
	picker.cancelLookup()
	ctx, cancel := context.WithCancel(picker.ctx)
	lookup := &connectionRelayLookup{key: key, cancel: cancel}
	picker.lookup = lookup
	picker.choices[len(picker.choices)-1].pending = true
	catalog := picker.catalog
	r.async(func() {
		if delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
			case <-timer.C:
			}
		}
		var selected protocol.NetworkSelection
		err := ctx.Err()
		if err == nil {
			if _, invalid := link.NetworkRelayURLs(ctx, input); invalid == nil {
				selected = input
			} else {
				var presets []protocol.NetworkPreset
				if catalog != nil {
					select {
					case <-ctx.Done():
					case <-catalog.done:
						presets = catalog.presets
					}
				}
				selected, err = link.ResolveNetworkSelection(ctx, input, presets)
			}
		}
		r.enqueue(func(*ui.Context) {
			if !r.connectionRelayLookupActive(picker, lookup) || ctx.Err() != nil {
				lookup.err = context.Canceled
			} else {
				lookup.result, lookup.err = selected, err
				if err != nil {
					picker.choices[len(picker.choices)-1].pending = false
				} else {
					r.probeConnectionRelayLookup(ctx, picker, lookup, selected)
				}
			}
			lookup.ready = true
			for _, use := range lookup.uses {
				use(lookup.result, lookup.err)
			}
			lookup.uses = nil
		})
	})
	return lookup
}

func (r *Runtime) probeConnectionRelayLookup(ctx context.Context, picker *connectionPicker, lookup *connectionRelayLookup, selected protocol.NetworkSelection) {
	r.async(func() {
		if ctx.Err() != nil {
			return
		}
		millis := connectionProbe(ctx, picker.controller, selected)
		r.enqueue(func(*ui.Context) {
			if r.connectionRelayLookupActive(picker, lookup) && ctx.Err() == nil {
				custom := &picker.choices[len(picker.choices)-1]
				custom.pending, custom.millis = false, millis
			}
		})
	})
}

func (r *Runtime) startConnectionCatalog(picker *connectionPicker) {
	load := &connectionCatalogLoad{done: make(chan struct{})}
	picker.catalog = load
	if !r.async(func() {
		var pending sync.WaitGroup
		limit := make(chan struct{}, 4)
		seen := map[string]bool{}
		probe := func(selected protocol.NetworkSelection) {
			if selected.Kind == "direct" {
				return
			}
			key := encoded(selected)
			if seen[key] {
				return
			}
			seen[key] = true
			r.enqueue(func(*ui.Context) {
				if r.connectionPickerActive(picker) {
					connectionTiming(picker, selected, true, nil)
				}
			})
			pending.Add(1)
			go func() {
				defer pending.Done()
				select {
				case <-picker.ctx.Done():
					return
				case limit <- struct{}{}:
				}
				millis := connectionProbe(picker.ctx, picker.controller, selected)
				<-limit
				r.enqueue(func(*ui.Context) {
					if r.connectionPickerActive(picker) {
						connectionTiming(picker, selected, false, millis)
					}
				})
			}()
		}
		accept := func(listing protocol.NetworkListing) {
			load.presets = listing.Presets
			r.enqueue(func(*ui.Context) {
				if r.connectionPickerActive(picker) {
					r.acceptConnectionCatalog(picker, listing.Presets)
				}
			})
			for _, preset := range listing.Presets {
				probe(preset.Selection)
			}
		}
		if listing, ok := connectionCatalog(picker.ctx, picker.controller, false); ok {
			accept(listing)
		}
		if listing, ok := connectionCatalog(picker.ctx, picker.controller, true); ok {
			accept(listing)
		}
		close(load.done)
		pending.Wait()
	}) {
		close(load.done)
	}
}

func connectionCatalog(ctx context.Context, controller *client.Client, refresh bool) (protocol.NetworkListing, bool) {
	output, err := controller.Do(ctx, protocol.Command{Kind: "list_network_presets", Data: protocol.CommandListNetworkPresetsPayload{Refresh: refresh}})
	if err != nil || output.Kind != "network_presets" {
		return protocol.NetworkListing{}, false
	}
	return detail[protocol.NetworkListing](output.Data)
}

func connectionProbe(ctx context.Context, controller *client.Client, selected protocol.NetworkSelection) *uint64 {
	if _, err := link.NetworkRelayURLs(ctx, selected); err != nil {
		return nil
	}
	output, err := controller.Do(ctx, protocol.Command{Kind: "probe_network", Data: protocol.CommandProbeNetworkPayload{Selection: selected}})
	if err != nil || output.Kind != "network_latency" {
		return nil
	}
	latency, ok := detail[protocol.NetworkLatency](output.Data)
	if !ok || !sameConnectionNetwork(&latency.Selection, &selected) {
		return nil
	}
	return latency.Millis
}

func connectionTiming(picker *connectionPicker, selected protocol.NetworkSelection, pending bool, millis *uint64) {
	for index := range picker.choices {
		if sameConnectionNetwork(picker.choices[index].selection, &selected) {
			picker.choices[index].pending, picker.choices[index].millis = pending, millis
		}
	}
}

func (r *Runtime) acceptConnectionCatalog(picker *connectionPicker, presets []protocol.NetworkPreset) {
	index, address := picker.draft(r.App.Settings.Model)
	previous := picker.choices
	selected := previous[0]
	if index >= 0 && index < len(previous) {
		selected = previous[index]
	}
	restored := picker.customPin != nil && address == picker.pinAddress
	if selected.id == "custom" && restored {
		selected.selection = picker.customPin
	}
	choices := make([]connectionChoice, 0, len(presets)+2)
	choices = append(choices, previous[0])
	chosen := 0
	for _, preset := range presets {
		if preset.Selection.Kind != "custom" || preset.ID == "direct" || preset.ID == "custom" {
			continue
		}
		if _, err := link.NetworkRelayURLs(picker.ctx, preset.Selection); err != nil {
			continue
		}
		value := preset.Selection
		choice := connectionChoice{id: "preset/" + preset.ID, selection: &value, label: preset.Label}
		for _, old := range previous {
			if sameConnectionNetwork(old.selection, choice.selection) {
				choice.pending, choice.millis = old.pending, old.millis
				break
			}
		}
		if chosen == 0 && (choice.id == selected.id || selected.id == "custom" || selected.id == "saved") && sameConnectionNetwork(choice.selection, selected.selection) {
			chosen = len(choices)
		}
		if restored && sameConnectionNetwork(choice.selection, picker.customPin) {
			// The restored address belongs to a named preset, not the custom draft.
			address = picker.restoreCustom(nil)
			picker.cancelLookup()
		}
		choices = append(choices, choice)
	}
	if chosen == 0 && selected.id != "direct" {
		chosen = len(choices)
		if selected.id != "custom" && picker.editor == nil {
			choices = append(choices, connectionChoice{id: "saved", selection: selected.selection, pending: selected.pending, millis: selected.millis})
		} else if selected.id != "custom" {
			// An unlisted route remains the user's selection, not a new preset.
			address = picker.restoreCustom(selected.selection)
		}
	}
	picker.choices = append(choices, previous[len(previous)-1])
	picker.setDraft(r.App.Settings.Model, chosen, address)
}

func sameConnectionNetwork(first, second *protocol.NetworkSelection) bool {
	return encoded(first) == encoded(second)
}
