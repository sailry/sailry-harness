package node

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const mcpInventoryLost = "MCP inventory response is unavailable"

// mcpSlots lists the credential slot names of a standalone MCP definition.
func mcpSlots(definition protocol.PluginMcpDefinition) []string {
	if value, stdio := dispatchPayload[protocol.PluginMcpDefinitionStdioPayload](definition.Data); stdio {
		return value.Env
	}
	if value, http := dispatchPayload[protocol.PluginMcpDefinitionStreamableHttpPayload](definition.Data); http {
		return value.Headers
	}
	if value, sse := dispatchPayload[protocol.PluginMcpDefinitionSsePayload](definition.Data); sse {
		return value.Headers
	}
	return nil
}

func mcpManagerSummary(info protocol.PluginInfo) map[string]any {
	servers := []any{}
	for _, server := range info.Mcp {
		servers = append(servers, map[string]any{"name": server.Name, "transport": server.Transport})
	}
	slots := []string{}
	if info.McpSource != nil {
		slots = append(slots, mcpSlots(*info.McpSource)...)
	}
	return map[string]any{"name": info.Summary.Name, "revision": info.Summary.Revision, "enabled": info.Summary.Enabled,
		"standalone": info.McpSource != nil, "servers": servers, "credential_slots": slots}
}

// A definition contains only slot names. Older manually entered command
// lines and endpoint queries may nevertheless embed credentials. Never
// return a partially masked definition that could be applied as an update.
func mcpPublicDefinition(definition protocol.PluginMcpDefinition) bool {
	if local, ok := dispatchPayload[protocol.PluginMcpDefinitionStdioPayload](definition.Data); ok {
		for _, arg := range local.Args {
			lower := strings.ToLower(arg)
			for _, marker := range []string{"token", "password", "passwd", "secret", "api-key", "apikey", "api_key", "authorization", "bearer ", "credential", "--key", "--auth", "--header", "--env", "msy_", "sk-"} {
				if strings.Contains(lower, marker) {
					return false
				}
			}
			if strings.Contains(arg, "://") && strings.ContainsAny(arg, "@?") {
				return false
			}
		}
		return true
	}
	if http, ok := dispatchPayload[protocol.PluginMcpDefinitionStreamableHttpPayload](definition.Data); ok {
		return !strings.Contains(http.Url, "?")
	}
	sse, ok := dispatchPayload[protocol.PluginMcpDefinitionSsePayload](definition.Data)
	return ok && !strings.Contains(sse.Url, "?")
}

// mcpManager declares manage_mcp over the installed inventory and the durable
// standalone MCP installer. Arguments carry credential slot names only.
func (node *Node) mcpManager(inv *store.AgentInvocation) agentTool {
	plan := inv.Turn.Config.Mode == protocol.WorkModePlan
	read := func(ctx context.Context, name string) (protocol.PluginInfo, error) {
		info, found, err := node.agentPlugin(ctx, inv, name, mcpInventoryLost)
		if err == nil && !found {
			err = connectionFault(protocol.ErrorCodeInvalidRequest, "expected an MCP package")
		}
		return info, err
	}
	standalone := func(info protocol.PluginInfo, revision uint64) (protocol.PluginMcpDefinition, error) {
		if info.McpSource == nil {
			return protocol.PluginMcpDefinition{}, connectionFault(protocol.ErrorCodePermissionDenied, "only standalone MCP packages can be managed by this tool")
		}
		if revision == 0 || info.Summary.Revision != revision {
			return protocol.PluginMcpDefinition{}, connectionFault(protocol.ErrorCodeRevisionConflict, "MCP server changed; reload its revision")
		}
		return *info.McpSource, nil
	}
	prepare := func(ctx context.Context, arguments json.RawMessage) (protocol.Command, error) {
		var input struct {
			Action           *string                       `json:"action"`
			Name             string                        `json:"name"`
			ExpectedRevision uint64                        `json:"expected_revision"`
			Definition       *protocol.PluginMcpDefinition `json:"definition"`
			ClearCredentials []string                      `json:"clear_credentials"`
		}
		if err := agentArguments(arguments, &input); err != nil {
			return protocol.Command{}, err
		}
		if input.Action == nil {
			return protocol.Command{}, connectionFault(protocol.ErrorCodeInvalidRequest, "MCP action is required")
		}
		if !slices.Contains([]string{"list", "inspect", "install", "update", "uninstall"}, *input.Action) {
			return protocol.Command{}, connectionFault(protocol.ErrorCodeInvalidRequest, "unknown MCP action")
		}
		if plan && *input.Action != "list" && *input.Action != "inspect" {
			return protocol.Command{}, connectionFault(protocol.ErrorCodePermissionDenied, "MCP mutations are unavailable in Plan mode")
		}
		switch *input.Action {
		case "inspect":
			if !strings.HasPrefix(input.Name, "mcp-") || !plugins.ValidateName(input.Name) {
				return protocol.Command{}, connectionFault(protocol.ErrorCodeInvalidRequest, "expected a standalone MCP name")
			}
			return protocol.Command{Kind: "read_plugin", Data: &protocol.CommandReadPluginPayload{Name: input.Name}}, nil
		case "install", "update":
			var previous protocol.PluginMcpDefinition
			if *input.Action == "update" {
				info, err := read(ctx, input.Name)
				if err != nil {
					return protocol.Command{}, err
				}
				previous, err = standalone(info, input.ExpectedRevision)
				if err != nil {
					return protocol.Command{}, err
				}
			} else if input.Definition == nil || input.ExpectedRevision != 0 || len(input.ClearCredentials) != 0 {
				return protocol.Command{}, connectionFault(protocol.ErrorCodeInvalidRequest, "MCP install requires a definition and no prior revision or credentials")
			}
			definition := previous
			if input.Definition != nil {
				definition = *input.Definition
			}
			// Only exact matches within a transport may retain a binding.
			// The store also checks command, arguments and URL before reuse.
			secrets := map[string]protocol.PluginSettingsSecretUpdate{}
			retained := mcpSlots(previous)
			for _, slot := range mcpSlots(definition) {
				kind := "clear"
				if previous.Kind == definition.Kind && slices.Contains(retained, slot) {
					kind = "keep"
				}
				secrets[slot] = protocol.PluginSettingsSecretUpdate{Kind: kind}
			}
			for _, slot := range input.ClearCredentials {
				if secrets[slot].Kind != "keep" {
					return protocol.Command{}, connectionFault(protocol.ErrorCodeInvalidRequest, "expected an existing, retained credential slot only once")
				}
				secrets[slot] = protocol.PluginSettingsSecretUpdate{Kind: "clear"}
			}
			return protocol.Command{Kind: "install_mcp", Data: &protocol.CommandInstallMcpPayload{Name: input.Name, ExpectedRevision: input.ExpectedRevision, Definition: definition, Secrets: secrets}}, nil
		case "uninstall":
			info, err := read(ctx, input.Name)
			if err != nil {
				return protocol.Command{}, err
			}
			if _, err := standalone(info, input.ExpectedRevision); err != nil {
				return protocol.Command{}, err
			}
			return protocol.Command{Kind: "remove_plugin", Data: &protocol.CommandRemovePluginPayload{Name: input.Name, ExpectedRevision: input.ExpectedRevision}}, nil
		}
		return protocol.Command{Kind: "list_plugins"}, nil
	}
	project := func(ctx context.Context, output protocol.Output) (any, error) {
		if entries, listed := dispatchPayload[[]protocol.PluginSummary](output.Data); listed && output.Kind == "plugins" {
			servers := []any{}
			for _, entry := range entries {
				info, err := read(ctx, entry.Name)
				if err != nil {
					return nil, err
				}
				if len(info.Mcp) != 0 {
					servers = append(servers, mcpManagerSummary(info))
				}
			}
			return map[string]any{"servers": servers}, nil
		}
		if info, found := dispatchPayload[protocol.PluginInfo](output.Data); found && output.Kind == "plugin" {
			if info.McpSource == nil {
				return nil, connectionFault(protocol.ErrorCodeInvalidRequest, "expected a standalone MCP package")
			}
			result := mcpManagerSummary(info)
			if mcpPublicDefinition(*info.McpSource) {
				result["definition"] = info.McpSource
			} else {
				result["definition_hidden"] = true
			}
			// Settings contain field IDs, not their secret values. A concurrent
			// settings edit must not turn an already applied mutation into a failure.
			if slots := mcpSlots(*info.McpSource); len(slots) != 0 && info.Settings != nil {
				ref := plugins.PackageReference(info)
				settings, err := node.agentCommand(ctx, inv, protocol.Command{Kind: "read_plugin_settings", Data: &protocol.CommandReadPluginSettingsPayload{Package: ref}}, mcpInventoryLost)
				if state, ok := dispatchPayload[protocol.PluginSettingsState](settings.Data); err == nil && ok && state.Package == ref {
					missing := slices.Clone(slots)
					for _, key := range state.Configured {
						if title := info.Settings.Properties[key].Title; title != nil {
							if i := slices.Index(missing, *title); i >= 0 {
								missing = slices.Delete(missing, i, i+1)
							}
						}
					}
					result["unconfigured_slots"] = missing
				}
			}
			return result, nil
		}
		return nil, connectionFault(protocol.ErrorCodeInvalidRequest, "unexpected MCP management result")
	}
	text := map[string]any{"type": "string"}
	slots := map[string]any{"type": "array", "items": text, "uniqueItems": true, "description": "Credential names only, never values"}
	definition := map[string]any{"oneOf": []any{
		objectSchema(map[string]any{"type": map[string]any{"const": "stdio"}, "command": text, "args": map[string]any{"type": "array", "items": text}, "env": slots}, "type", "command", "args", "env"),
		objectSchema(map[string]any{"type": map[string]any{"enum": []any{"streamable-http", "sse"}}, "url": text, "headers": slots}, "type", "url", "headers"),
	}}
	name := map[string]any{"type": "string", "pattern": "^mcp-.+"}
	revision := map[string]any{"type": "integer", "minimum": 1}
	parameters := actionSchema([]string{"list", "inspect", "install", "update", "uninstall"}, []map[string]any{
		objectSchema(map[string]any{}),
		objectSchema(map[string]any{"name": name}, "name"),
		objectSchema(map[string]any{"name": name, "definition": definition}, "name", "definition"),
		objectSchema(map[string]any{"name": name, "expected_revision": revision, "definition": definition, "clear_credentials": slots}, "name", "expected_revision"),
		objectSchema(map[string]any{"name": name, "expected_revision": revision}, "name", "expected_revision"),
	})
	return agentTool{
		name:        "manage_mcp",
		description: "Manage MCP on this execution Node. List servers or inspect a standalone name for its definition and revision (also in Plan). Install, update or uninstall standalone servers. Update uses expected_revision and an optional complete replacement definition, including transport, args and all env/header names. Omitted slots are removed. New, renamed or transport-switched slots start empty. Matching credentials stay bound to their original command, args or URL. Use clear_credentials only to intentionally discard retained values. For unconfigured_slots or hidden definitions, direct the user to configure the server in Settings > Connectors. Never put secrets in chat, tool arguments, URLs or command lines. OAuth is interactive. Changes apply to future turns. Do not replay uncertain mutations.",
		parameters:  parameters, readOnly: plan, lost: mcpInventoryLost, prepare: prepare, project: project,
	}
}
