package live

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"

	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Projection fixtures exercise the shared Node services and live adapters, not
// a product's agent tools. Select those services without changing Harness defaults.
func panelProjectionHost() moduleapi.Assembly {
	assembly := hostassembly.Harness()
	assembly.Modules = append(assembly.Modules,
		projectionRepositoryModule{projectionServiceModule("projection-repository")},
		projectionTerminalModule{projectionServiceModule("terminal")},
	)
	return assembly
}

type projectionRepositoryModule struct{ projectionServiceModule }

func (projectionRepositoryModule) BindWorkspace(*moduleapi.WorkspaceRuntime) (moduleapi.WorkspaceBindings, error) {
	return moduleapi.WorkspaceBindings{
		RepositoryWatch: &moduleapi.RepositoryWatch{
			Open: func(context.Context, string) (moduleapi.RepositoryWatchFilter, []string, error) {
				return projectionWatchFilter{}, nil, nil
			},
			Invalidate: func(string) {},
		},
		Commands: map[string]moduleapi.WorkspaceCommand{
			"inspect_git": {Run: func(_ context.Context, scope moduleapi.WorkspaceCommandScope, _ protocol.Command) (protocol.Output, error) {
				status, err := panelFixtureChanges(scope.Root())
				return protocol.Output{Kind: "git_status", Data: status}, err
			}},
		},
	}, nil
}

type projectionWatchFilter struct{}

func (projectionWatchFilter) Changed([]string) bool           { return true }
func (projectionWatchFilter) ReferencesChanged([]string) bool { return false }

func panelFixtureChanges(root string) (protocol.GitStatus, error) {
	status := protocol.GitStatus{Kind: protocol.RepositoryKindDirectory, Entries: []protocol.GitEntry{}}
	anchor, err := os.OpenRoot(root)
	if err != nil {
		return status, err
	}
	defer anchor.Close()
	body, err := anchor.ReadFile("README.md")
	if errors.Is(err, os.ErrNotExist) {
		return status, nil
	}
	if err != nil {
		return status, err
	}
	added, fixture := strings.CutPrefix(string(body), "# Panel\n")
	if !fixture {
		return status, nil
	}
	branch, head := "main", strings.Repeat("0", 40)
	status.Kind, status.Branch, status.Head = protocol.RepositoryKindReady, &branch, &head
	if added != "" {
		modified := protocol.GitChangeKindModified
		status.Entries = append(status.Entries, protocol.GitEntry{Path: "README.md", Unstaged: &modified, Diff: protocol.GitLineStats{Additions: uint64(strings.Count(added, "\n"))}})
	}
	return status, nil
}

type projectionTerminalModule struct{ projectionServiceModule }

func (projectionTerminalModule) RegisteredCommands() map[string]moduleapi.CommandPolicy {
	return map[string]moduleapi.CommandPolicy{
		"create_terminal":         {},
		"open_tool_terminal":      {},
		"open_terminal":           {},
		"list_terminal_tools":     {},
		"close_terminal":          {},
		"list_terminals":          {},
		"inspect_terminal":        {},
		"claim_terminal":          {},
		"input_terminal":          {},
		"resize_terminal":         {},
		"set_terminal_appearance": {},
		"read_terminal_settings":  {},
		"save_terminal_settings":  {},
		"list_shells":             {},
		"close_ssh_terminal":      {},
		"list_ssh_terminals":      {},
	}
}

func (projectionTerminalModule) OpenModuleService(ctx context.Context, _ string) (moduleapi.ModuleService, error) {
	host, _, _ := moduleapi.ModuleCallEnvironment(ctx)
	return &projectionTerminalService{node: host.LocalNodeID(), items: map[protocol.TerminalID]protocol.TerminalInfo{}}, nil
}

func (m projectionTerminalModule) ExecuteCommand(ctx context.Context, host moduleapi.Host, caller protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, error) {
	raw, ok := moduleapi.ServiceFor(host, m.ID())
	if !ok {
		return protocol.Output{}, nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "terminal module is unavailable"}
	}
	s := raw.(*projectionTerminalService)
	switch request.Command.Kind {
	case "read_terminal_settings":
		settings, err := host.ReadTerminalSettings(ctx)
		return protocol.Output{Kind: "terminal_settings", Data: settings}, nil, err
	case "list_shells":
		return protocol.Output{Kind: "shells", Data: []protocol.TerminalShell(nil)}, nil, nil
	}
	var info protocol.TerminalInfo
	var err error
	switch input := request.Command.Data.(type) {
	case *protocol.TerminalSettings:
		saved, err := host.SaveTerminalSettings(ctx, *input)
		return protocol.Output{Kind: "terminal_settings", Data: saved}, nil, err
	case *protocol.TerminalLaunch:
		info = s.Start(protocol.TerminalID(request.ID), input.Worktree)
	case *protocol.CommandListTerminalToolsPayload:
		return protocol.Output{Kind: "terminal_tools", Data: []protocol.TerminalToolsToolInfo(nil)}, nil, nil
	case *protocol.CommandListSshTerminalsPayload:
		values, err := host.ListSSHTerminals(ctx, input.Profile, caller)
		return protocol.Output{Kind: "terminals", Data: values}, nil, err
	case *protocol.CommandCloseSshTerminalPayload:
		info, err = s.CloseTerminal(nil, input.Terminal)
	case *protocol.CommandListTerminalsPayload:
		values, err := host.ListWorktreeTerminals(ctx, input.Worktree)
		return protocol.Output{Kind: "terminals", Data: values}, nil, err
	case *protocol.CommandOpenToolTerminalPayload:
		info = s.Start(protocol.TerminalID(request.ID), input.Launch.Worktree)
	case *protocol.CommandOpenTerminalPayload:
		info, err = s.Info(input.Terminal)
	case *protocol.CommandInspectTerminalPayload:
		info, err = s.Info(input.Terminal)
		return protocol.Output{Kind: "terminal_snapshot", Data: protocol.TerminalSnapshot{Node: s.node, Info: info}}, nil, err
	case *protocol.CommandClaimTerminalPayload:
		info, err = s.Info(input.Terminal)
	case *protocol.CommandInputTerminalPayload:
		info, err = s.Info(input.Terminal)
		return protocol.Output{Kind: "terminal_input", Data: protocol.OutputTerminalInputPayload{Terminal: info.ID}}, nil, err
	case *protocol.CommandResizeTerminalPayload:
		info, err = s.Info(input.Terminal)
	case *protocol.CommandSetTerminalAppearancePayload:
		info, err = s.Info(input.Terminal)
	case *protocol.CommandCloseTerminalPayload:
		info, err = s.CloseTerminal(&input.Worktree, input.Terminal)
	default:
		return protocol.Output{}, nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "terminal command is invalid"}
	}
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if err := host.SaveTerminal(ctx, info, false); err != nil {
		return protocol.Output{Kind: "terminal", Data: info}, nil, err
	}
	return protocol.Output{Kind: "terminal", Data: info}, nil, nil
}

type projectionTerminalService struct {
	mu    sync.Mutex
	node  protocol.NodeID
	items map[protocol.TerminalID]protocol.TerminalInfo
}

func (*projectionTerminalService) Call(context.Context, protocol.NodeID, protocol.RequestID, protocol.NativeModuleCall) (json.RawMessage, error) {
	return nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "unsupported"}
}

func (*projectionTerminalService) RegisteredTopics() []string { return []string{"terminal"} }

func (*projectionTerminalService) SubscribeTopic(context.Context, protocol.NodeID, protocol.Topic) (link.Subscription, error) {
	return &conversationTestSubscription{updates: make(chan protocol.Update, 1), closed: make(chan struct{})}, nil
}

func (s *projectionTerminalService) Start(id protocol.TerminalID, worktree protocol.WorktreeID) protocol.TerminalInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	var wt *protocol.WorktreeID
	if worktree != (protocol.WorktreeID{}) {
		wid := worktree
		wt = &wid
	}
	title := "shell"
	info := protocol.TerminalInfo{ID: id, Worktree: wt, Title: &title, Status: protocol.TerminalStatus{Kind: "running"}, Revision: 1}
	s.items[id] = info
	return info
}
func (s *projectionTerminalService) Info(id protocol.TerminalID) (protocol.TerminalInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if info, ok := s.items[id]; ok {
		return info, nil
	}
	return protocol.TerminalInfo{}, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "terminal not found"}
}
func (s *projectionTerminalService) CloseTerminal(_ *protocol.WorktreeID, id protocol.TerminalID) (protocol.TerminalInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, ok := s.items[id]
	if !ok {
		return protocol.TerminalInfo{}, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "terminal not found"}
	}
	info.Status = protocol.TerminalStatus{Kind: "closed"}
	info.Revision++
	s.items[id] = info
	return info, nil
}
func (*projectionTerminalService) Close() error { return nil }

type projectionServiceModule string

func (module projectionServiceModule) ID() string         { return string(module) }
func (projectionServiceModule) ReplacesPlugins() []string { return nil }
func (projectionServiceModule) Catalog() []moduleapi.ToolMeta {
	return nil
}
func (projectionServiceModule) ToolsForTurn(context.Context, moduleapi.Host, *store.AgentInvocation) ([]engine.Tool, error) {
	return nil, nil
}
