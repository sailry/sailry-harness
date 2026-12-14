package node

import (
	"context"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type partialCommandModule struct {
	serviceTestModule
	commands map[string]moduleapi.CommandPolicy
}

func (m partialCommandModule) RegisteredCommands() map[string]moduleapi.CommandPolicy {
	return m.commands
}
func (partialCommandModule) ExecuteCommand(context.Context, moduleapi.Host, protocol.NodeID, protocol.Request) (protocol.Output, []protocol.Event, error) {
	panic("unregistered command was executed")
}

func TestModuleCommandRegistrationIsExact(t *testing.T) {
	commands := map[string]moduleapi.CommandPolicy{"query_database": {}, "check_ssh": {}, "create_terminal": {}}
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{
		partialCommandModule{"custom-executor", commands}, partialCommandModule{"unbound", nil},
		serviceTestModule("placeholder"),
	}})
	if got := n.pluginRuntime().Modules; !slices.Equal(got, []string{"custom-executor"}) {
		t.Fatalf("runtime contributions %v", got)
	}
	for _, kind := range []string{"query_database", "check_ssh", "create_terminal", "list_ssh", "list_databases"} {
		if err := n.checkCommandModule(protocol.Command{Kind: kind}); err != nil {
			t.Errorf("missing declared capability for %s: %v", kind, err)
		}
	}
	// Core profile support does not imply registration of the other actions.
	for _, command := range []protocol.Command{
		{Kind: "read_terminal_settings"},
		{Kind: "cancel_ssh", Data: protocol.CommandCancelSshPayload{Request: protocol.NewRequestID()}},
		{Kind: "cancel_database", Data: protocol.CommandCancelDatabasePayload{Request: protocol.NewRequestID()}},
		{Kind: "list_ssh_terminals", Data: protocol.CommandListSshTerminalsPayload{Profile: protocol.NewSshID()}},
	} {
		req := protocol.NewRequest(n.ID(), command)
		requireValidModuleRequest(t, req)
		admitted, err := n.Dispatch(t.Context(), n.ID(), req)
		requireModuleUnavailable(t, err)
		if admitted.Completion != nil {
			t.Fatalf("unregistered command %s was admitted", command.Kind)
		}
	}
}

type dynamicToolModule struct {
	serviceTestModule
	called *bool
}

func (m dynamicToolModule) ToolsForTurn(context.Context, moduleapi.Host, *store.AgentInvocation) ([]engine.Tool, error) {
	*m.called = true
	return nil, nil
}

type emptyToolModule struct{ serviceTestModule }

func (emptyToolModule) Catalog() []moduleapi.ToolMeta { return []moduleapi.ToolMeta{{}} }
func (emptyToolModule) ReplacesPlugins() []string     { return []string{""} }
func (emptyToolModule) ProvidesDiscussionTools() bool { return false }

func TestRuntimeContributionsDoNotDependOnProductNames(t *testing.T) {
	var called bool
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{
		dynamicToolModule{"dynamic", &called}, catalogProductModule{"ssh"}, pluginProductModule("files"), emptyToolModule{"empty"},
	}})
	if got := n.pluginRuntime().Modules; !slices.Equal(got, []string{"ssh"}) {
		t.Fatalf("runtime contributions %v", got)
	}
	requireModuleUnavailable(t, n.checkCommandModule(protocol.Command{Kind: "list_ssh"}))
	if _, err := n.moduleTools(t.Context(), &store.AgentInvocation{}); err != nil || !called {
		t.Fatalf("legacy dynamic tools were not consulted: %v", err)
	}
}
