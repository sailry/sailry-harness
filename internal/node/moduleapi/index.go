package moduleapi

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/agent/toolapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// index belongs to one Node. The caller's editable Assembly stays unindexed.
type index struct {
	commands      map[string]commandEntry
	tools         map[string]ToolMeta
	contributions map[string]bool
}
type commandEntry struct {
	owner   Module
	handler CommandHandler
	policy  CommandPolicy
}

// Compile snapshots static command, tool and runtime declarations once after
// ordering the modules. Tool eligibility and authorization are evaluated
// against the current turn and user.
func Compile(a Assembly) (Assembly, error) {
	a.Modules = slices.Clone(a.Modules)
	idx := &index{
		commands:      map[string]commandEntry{},
		tools:         map[string]ToolMeta{},
		contributions: make(map[string]bool, len(a.Modules)),
	}
	owners := map[protocol.AICapability]string{}
	for _, m := range a.Modules {
		if feature, ok := m.(AICapabilityProvider); ok {
			kinds := feature.AICapabilities()
			for _, kind := range kinds {
				if !kind.Valid() {
					return Assembly{}, fmt.Errorf("invalid AI capability in %s", m.ID())
				}
				if owner, dup := owners[kind]; dup {
					return Assembly{}, fmt.Errorf("duplicate AI capability %q in %s and %s", kind, owner, m.ID())
				}
				owners[kind] = m.ID()
			}
			if described, ok := m.(AISpecProvider); ok {
				seen := map[protocol.AICapability]bool{}
				for _, spec := range described.AISpecs() {
					if !slices.Contains(kinds, spec.ID) || seen[spec.ID] || strings.TrimSpace(spec.Label) == "" || len(spec.Label) > 128 || !validPayloadSpec(spec.Input) || !validPayloadSpec(spec.Output) {
						return Assembly{}, fmt.Errorf("invalid AI capability spec %q in %s", spec.ID, m.ID())
					}
					seen[spec.ID] = true
				}
			}
		} else if _, ok := m.(AISpecProvider); ok {
			return Assembly{}, fmt.Errorf("missing AI capability provider in %s", m.ID())
		}
		var commands map[string]CommandPolicy
		if h, ok := m.(CommandHandler); ok {
			commands = h.RegisteredCommands()
			for name, policy := range commands {
				if name == "" {
					return Assembly{}, fmt.Errorf("empty native command in %s", m.ID())
				}
				if old, exists := idx.commands[name]; exists {
					return Assembly{}, fmt.Errorf("duplicate native command %q in %s and %s", name, old.owner.ID(), m.ID())
				}
				idx.commands[name] = commandEntry{m, h, policy}
			}
		}
		tools := m.Catalog()
		idx.contributions[m.ID()] = declaresRuntime(m, commands, tools)
		for _, meta := range tools {
			// Preserve first-match resolution even when an older alias is still
			// advertised by more than one compatibility module.
			for _, name := range meta.names() {
				if _, exists := idx.tools[name]; name != "" && !exists {
					idx.tools[name] = meta
				}
			}
		}
	}
	a.index = idx
	return a, nil
}

// DeclaresRuntime reports a module's static runtime contributions. Workspace
// bindings are checked by the Node after BindWorkspace succeeds. A schema or
// identity alone never advertises a service to installed packages.
func DeclaresRuntime(a Assembly, m Module) bool {
	if a.index != nil {
		return a.index.contributions[m.ID()]
	}
	var commands map[string]CommandPolicy
	if h, ok := m.(CommandHandler); ok {
		commands = h.RegisteredCommands()
	}
	return declaresRuntime(m, commands, m.Catalog())
}

func declaresRuntime(m Module, commands map[string]CommandPolicy, tools []ToolMeta) bool {
	switch m.(type) {
	case AICapabilityProvider, OCRPageProvider, TranscriptionProvider, EmbeddingProvider, DecisionProvider, AIAdapter:
		return true
	case CommandHandler:
		return len(commands) > 0
	case ModuleServiceProvider, ModelContextProvider, DispatchProvider, WakeProvider,
		SkillProvider, PackageSourceProvider, DirectoryDiscussionProvider, ConversationHistoryProvider,
		ProjectWorkDefaultsProvider, ProjectTaskFollowUpPermissionProvider,
		ArtifactViewProvider, DiscussionDocumentProvider:
		return true
	}
	if provider, ok := m.(OCRProvider); ok && provider.ProvidesOCR() {
		return true
	}
	if provider, ok := m.(DiscussionToolProvider); ok && provider.ProvidesDiscussionTools() {
		return true
	}
	return slices.ContainsFunc(tools, func(meta ToolMeta) bool { return meta.Name != "" }) ||
		slices.ContainsFunc(m.ReplacesPlugins(), func(name string) bool { return name != "" })
}

func (m ToolMeta) names() [3]string {
	names := [3]string{m.Name, m.LegacyAlias()}
	if m.LegacyServer != "" {
		name := m.LegacyName
		if name == "" {
			name = m.Name
		}
		names[2] = toolapi.MCPToolName(m.LegacyServer, name)
	}
	return names
}

func (a Assembly) CommandWritesConfiguration(kind string) bool {
	if a.index != nil {
		return a.index.commands[kind].policy.ConfigurationWrite
	}
	h := a.CommandHandlerFor(kind)
	return h != nil && h.RegisteredCommands()[kind].ConfigurationWrite
}

func validPayloadSpec(raw json.RawMessage) bool {
	return len(raw) == 0 || len(raw) <= 16<<10 && json.Valid(raw)
}
