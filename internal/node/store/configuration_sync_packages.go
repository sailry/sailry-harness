package store

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// A package's choices, settings and inventory become visible together. Model
// providers bind the resulting package revision later in the same transaction.
func mirrorPlugins(im *configurationImporter, doc ConfigurationDocument) error {
	ctx, db := im.ctx, im.db
	for _, entry := range doc.Plugins {
		current, err := ReadPlugin(ctx, db, entry.Name)
		if err != nil {
			return err
		}
		var before uint64
		if current != nil {
			before = current.Summary.Revision
		}
		if current == nil || current.Summary.Digest != entry.Digest {
			staged, ok := im.targets.Packages[entry.Name]
			if !ok || staged.Summary.Name != entry.Name || staged.Summary.Digest != entry.Digest {
				return fault(protocol.ErrorCodeNotConfigured, "matching plugin package is unavailable")
			}
			installed, err := InstallPlugin(ctx, db, staged, before, entry.Enabled)
			if err != nil {
				return err
			}
			current = &installed
		}
		info, err := setPluginEnabled(ctx, db, entry.Name, current.Summary.Revision, entry.Enabled, false)
		if err != nil {
			return err
		}
		info, err = SetPluginPinned(ctx, db, entry.Name, info.Summary.Revision, entry.Pinned)
		if err != nil {
			return err
		}
		dispatch, err := im.mirrorPluginSettings(&info, entry)
		if err != nil {
			return err
		}
		if info.Summary.Revision != before {
			im.result.Events = append(im.result.Events, protocol.Event{Kind: "plugin_changed", Data: info.Summary})
		}
		im.result.Events = append(im.result.Events, dispatch...)
	}
	return nil
}

func (im *configurationImporter) mirrorPluginSettings(info *protocol.PluginInfo, entry ConfigurationPlugin) ([]protocol.Event, error) {
	ctx, db := im.ctx, im.db
	stored, err := readStoredPluginSettings(ctx, db, *info)
	if err != nil {
		return nil, err
	}
	raw := entry.MCP
	if len(raw) == 0 {
		raw = json.RawMessage("null")
	}
	if string(raw) != "null" {
		var config protocol.PluginMcpConfiguration
		if err := json.Unmarshal(raw, &config); err != nil {
			return nil, err
		}
		if err := validateMCPConfiguration(*info, config); err != nil {
			return nil, err
		}
	}
	for server := range entry.MCPAllowed {
		if !slices.ContainsFunc(info.Mcp, func(m protocol.PluginMcp) bool { return m.Name == server }) {
			return nil, invalid("MCP permission refers to an unknown server")
		}
	}
	if !bytes.Equal(stored.Mcp, raw) || !maps.Equal(stored.McpAllowed, entry.MCPAllowed) {
		stored.Mcp, stored.McpAllowed = raw, entry.MCPAllowed
		*info, err = persistMCPSettings(ctx, db, *info, stored)
		if err != nil {
			return nil, err
		}
	}
	if info.Settings == nil {
		return nil, nil
	}
	targets, resolved := im.targets.Plugins[entry.Name]
	if !resolved {
		return nil, fault(protocol.ErrorCodeNotConfigured, "the package's settings destinations could not be resolved")
	}
	input := pluginSettingsInput(*info, entry, "clear")
	sameValues := maps.EqualFunc(stored.Values, input.Values, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) })
	if reflect.DeepEqual(stored.Schema, info.Settings) && sameValues && sameMirroredSecrets(stored, info.Settings, entry.Secrets, targets) {
		return nil, nil
	}
	state, err := savePluginSettings(ctx, db, info, input, targets, nil)
	if err != nil {
		return nil, err
	}
	return DispatchSettingsChanged(ctx, db, state.Package, time.Now().UnixMilli())
}

func sameMirroredSecrets(stored storedPluginSettings, schema *protocol.PluginSettingsSchema, secrets map[string]protocol.Secret, targets map[string]string) bool {
	for name, slot := range stored.Slots {
		if slot != nil {
			secret, present := secrets[name]
			if !present || *slot != secret || !sameSettingsBinding(stored, schema, name, targets) {
				return false
			}
		}
	}
	for name := range secrets {
		if stored.Slots[name] == nil {
			return false
		}
	}
	return true
}
