package node

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type serviceTestModule string

func (module serviceTestModule) ID() string             { return string(module) }
func (serviceTestModule) ReplacesPlugins() []string     { return nil }
func (serviceTestModule) Catalog() []moduleapi.ToolMeta { return nil }
func (serviceTestModule) ToolsForTurn(context.Context, moduleapi.Host, *store.AgentInvocation) ([]engine.Tool, error) {
	return nil, nil
}

type serviceTestSSH struct {
	closed  atomic.Int32
	execute func(context.Context, protocol.NodeID, protocol.Request) (protocol.Output, error)
}

func (*serviceTestSSH) Call(context.Context, protocol.NodeID, protocol.RequestID, protocol.NativeModuleCall) (json.RawMessage, error) {
	return nil, moduleUnavailable("ssh")
}
func (service *serviceTestSSH) Execute(ctx context.Context, caller protocol.NodeID, request protocol.Request) (protocol.Output, error) {
	if service.execute != nil {
		return service.execute(ctx, caller, request)
	}
	return protocol.Output{}, errors.New("external SSH execution is not configured for this fixture")
}
func (*serviceTestSSH) OnCommandCommitted(protocol.Command) {}
func (service *serviceTestSSH) Close() error                { service.closed.Add(1); return nil }

type serviceTestSSHHandler struct {
	serviceTestModule
	open func(context.Context, moduleapi.Host) (*serviceTestSSH, error)
}

func (serviceTestSSHHandler) RegisteredCommands() map[string]moduleapi.CommandPolicy {
	return map[string]moduleapi.CommandPolicy{
		"check_ssh":            {},
		"install_host":         {},
		"update_ssh_host":      {},
		"browse_ssh_directory": {},
		"download_ssh_file":    {},
		"stage_ssh_upload":     {},
		"finish_ssh_upload":    {},
		"modify_ssh_file":      {},
		"run_ssh":              {},
		"transfer_ssh":         {},
		"cancel_ssh":           {},
		"open_ssh_terminal":    {},
	}
}

func (m serviceTestSSHHandler) OpenModuleService(ctx context.Context, _ string) (moduleapi.ModuleService, error) {
	host, _, _ := moduleapi.ModuleCallEnvironment(ctx)
	if m.open != nil {
		return m.open(ctx, host)
	}
	return &serviceTestSSH{}, nil
}

func (m serviceTestSSHHandler) ExecuteCommand(ctx context.Context, host moduleapi.Host, caller protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, error) {
	raw, ok := moduleapi.ServiceFor(host, m.ID())
	if !ok {
		return protocol.Output{}, nil, moduleUnavailable("ssh")
	}
	svc := raw.(*serviceTestSSH)
	out, err := svc.Execute(ctx, caller, request)
	return out, nil, err
}

type serviceTestTerminal struct {
	mu    sync.Mutex
	node  protocol.NodeID
	items map[protocol.TerminalID]protocol.TerminalInfo
}

func newServiceTestTerminal(node protocol.NodeID) *serviceTestTerminal {
	return &serviceTestTerminal{node: node, items: map[protocol.TerminalID]protocol.TerminalInfo{}}
}

func (*serviceTestTerminal) Call(context.Context, protocol.NodeID, protocol.RequestID, protocol.NativeModuleCall) (json.RawMessage, error) {
	return nil, moduleUnavailable("terminal")
}

func (s *serviceTestTerminal) RegisteredTopics() []string { return []string{"terminal"} }

func (s *serviceTestTerminal) SubscribeTopic(_ context.Context, _ protocol.NodeID, topic protocol.Topic) (link.Subscription, error) {
	if _, err := terminalTopicID(topic); err != nil {
		return nil, err
	}
	return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "terminal subscription unavailable in fixture"}
}

func (s *serviceTestTerminal) BeforeProjectRemoved(_ context.Context, plan store.ProjectRemoval) (bool, error) {
	closed := false
	for _, terminal := range plan.Terminals {
		if _, err := s.CloseTerminal(terminal.Worktree, terminal.ID); err != nil {
			var failure *protocol.Fault
			if errors.As(err, &failure) && failure.Code == protocol.ErrorCodeNotFound {
				continue
			}
			return closed, err
		}
		closed = true
	}
	return closed, nil
}

func (s *serviceTestTerminal) Start(id protocol.TerminalID, worktree protocol.WorktreeID) protocol.TerminalInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.items[id]; ok {
		return existing
	}
	var wt *protocol.WorktreeID
	if worktree != (protocol.WorktreeID{}) {
		wid := worktree
		wt = &wid
	}
	title := "shell"
	info := protocol.TerminalInfo{
		ID:       id,
		Worktree: wt,
		Title:    &title,
		Status:   protocol.TerminalStatus{Kind: "running"},
		Revision: 1,
	}
	s.items[id] = info
	return info
}

func (s *serviceTestTerminal) Info(id protocol.TerminalID) (protocol.TerminalInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, ok := s.items[id]
	if !ok {
		return protocol.TerminalInfo{}, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "terminal not found"}
	}
	return info, nil
}

func (s *serviceTestTerminal) CloseTerminal(_ *protocol.WorktreeID, id protocol.TerminalID) (protocol.TerminalInfo, error) {
	s.mu.Lock()
	info, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return protocol.TerminalInfo{}, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "terminal not found"}
	}
	info.Status = protocol.TerminalStatus{Kind: "closed"}
	info.Revision++
	s.items[id] = info
	s.mu.Unlock()
	return info, nil
}

func (*serviceTestTerminal) Tools(_ string, env []string) []protocol.TerminalToolsToolInfo {
	var pathVal string
	for _, entry := range env {
		if v, ok := strings.CutPrefix(entry, "PATH="); ok {
			pathVal = v
		}
	}
	var out []protocol.TerminalToolsToolInfo
	for _, dir := range filepath.SplitList(pathVal) {
		if dir == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, "codex")); err == nil && !info.IsDir() {
			out = append(out, protocol.TerminalToolsToolInfo{Tool: protocol.TerminalToolsToolCodex, Available: true})
			break
		}
	}
	return out
}

func (*serviceTestTerminal) Environment(base []string, settings protocol.TerminalSettings) []string {
	out := append([]string(nil), base...)
	for k, v := range settings.Environment {
		out = append(out, k+"="+v)
	}
	return out
}

func (*serviceTestTerminal) Close() error { return nil }

type serviceTestTerminalHandler struct {
	serviceTestModule
	open func(context.Context, moduleapi.Host) (*serviceTestTerminal, error)
}

func (serviceTestTerminalHandler) RegisteredCommands() map[string]moduleapi.CommandPolicy {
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

func (m serviceTestTerminalHandler) OpenModuleService(ctx context.Context, _ string) (moduleapi.ModuleService, error) {
	host, _, _ := moduleapi.ModuleCallEnvironment(ctx)
	if m.open != nil {
		return m.open(ctx, host)
	}
	return newServiceTestTerminal(host.LocalNodeID()), nil
}

func (m serviceTestTerminalHandler) ExecuteCommand(ctx context.Context, host moduleapi.Host, caller protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, error) {
	raw, ok := moduleapi.ServiceFor(host, m.ID())
	if !ok {
		return protocol.Output{}, nil, moduleUnavailable("terminal")
	}
	svc := raw.(*serviceTestTerminal)
	switch request.Command.Kind {
	case "read_terminal_settings":
		settings, err := host.ReadTerminalSettings(ctx)
		return protocol.Output{Kind: "terminal_settings", Data: settings}, nil, err
	case "list_shells":
		return protocol.Output{Kind: "shells", Data: []protocol.TerminalShell{{Path: "/bin/sh", Arguments: []string{}}}}, nil, nil
	}
	var info protocol.TerminalInfo
	var err error
	switch input := request.Command.Data.(type) {
	case *protocol.TerminalSettings:
		saved, err := host.SaveTerminalSettings(ctx, *input)
		return protocol.Output{Kind: "terminal_settings", Data: saved}, nil, err
	case *protocol.TerminalLaunch:
		info = svc.Start(protocol.TerminalID(request.ID), input.Worktree)
	case *protocol.CommandListTerminalToolsPayload:
		root, err := host.WorkspaceRoot(ctx, input.Worktree, false)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		settings, err := host.ReadTerminalSettings(ctx)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		return protocol.Output{Kind: "terminal_tools", Data: svc.Tools(root, svc.Environment(host.TerminalEnvironment(), settings))}, nil, nil
	case *protocol.CommandListSshTerminalsPayload:
		values, err := host.ListSSHTerminals(ctx, input.Profile, caller)
		return protocol.Output{Kind: "terminals", Data: values}, nil, err
	case *protocol.CommandCloseSshTerminalPayload:
		info, err = svc.CloseTerminal(nil, input.Terminal)
	case *protocol.CommandListTerminalsPayload:
		values, err := host.ListWorktreeTerminals(ctx, input.Worktree)
		return protocol.Output{Kind: "terminals", Data: values}, nil, err
	case *protocol.CommandOpenToolTerminalPayload:
		info = svc.Start(protocol.TerminalID(request.ID), input.Launch.Worktree)
	case *protocol.CommandOpenTerminalPayload:
		info, err = svc.Info(input.Terminal)
	case *protocol.CommandInspectTerminalPayload:
		info, err = svc.Info(input.Terminal)
		return protocol.Output{Kind: "terminal_snapshot", Data: protocol.TerminalSnapshot{Node: svc.node, Info: info}}, nil, err
	case *protocol.CommandClaimTerminalPayload:
		info, err = svc.Info(input.Terminal)
	case *protocol.CommandInputTerminalPayload:
		info, err = svc.Info(input.Terminal)
		return protocol.Output{Kind: "terminal_input", Data: protocol.OutputTerminalInputPayload{Terminal: info.ID}}, nil, err
	case *protocol.CommandResizeTerminalPayload:
		info, err = svc.Info(input.Terminal)
	case *protocol.CommandSetTerminalAppearancePayload:
		info, err = svc.Info(input.Terminal)
	case *protocol.CommandCloseTerminalPayload:
		info, err = svc.CloseTerminal(&input.Worktree, input.Terminal)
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

func serviceTestNode(t *testing.T, assembly moduleapi.Assembly) *Node {
	t.Helper()
	environment := process.NewEnvironment([]string{"PATH=/usr/bin:/bin"})
	node, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), Options{Assembly: assembly, Environment: &environment, MCP: fixtureMCPOptions()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := node.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return node
}

type serviceTestDatabaseHandler struct {
	serviceTestModule
	execute func(context.Context, store.DatabaseOperation) (protocol.DatabaseOutcome, error)
}

func (m serviceTestDatabaseHandler) RegisteredCommands() map[string]moduleapi.CommandPolicy {
	return map[string]moduleapi.CommandPolicy{
		"test_database":   {},
		"check_database":  {},
		"browse_database": {},
		"query_database":  {},
		"cancel_database": {},
	}
}

func (m serviceTestDatabaseHandler) ExecuteCommand(ctx context.Context, host moduleapi.Host, _ protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, error) {
	if input, ok := request.Command.Data.(*protocol.CommandCancelDatabasePayload); ok {
		return protocol.Output{Kind: "database_cancelled", Data: protocol.OutputDatabaseCancelledPayload{Request: input.Request}}, nil, nil
	}
	prepared, err := host.PrepareDatabaseOperation(ctx, request.Command)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	outcome, err := m.execute(ctx, prepared)
	return protocol.Output{Kind: "database_outcome", Data: outcome}, nil, err
}

func fixtureModuleAssembly(modules ...string) moduleapi.Assembly {
	var assembly moduleapi.Assembly
	for _, id := range modules {
		switch id {
		case "databases":
			assembly.Modules = append(assembly.Modules, serviceTestDatabaseHandler{
				serviceTestModule: serviceTestModule(id),
				execute: func(context.Context, store.DatabaseOperation) (protocol.DatabaseOutcome, error) {
					return protocol.DatabaseOutcome{}, errors.New("external database execution is not configured for this fixture")
				},
			})
			continue
		case "ssh":
			assembly.Modules = append(assembly.Modules, serviceTestSSHHandler{serviceTestModule: serviceTestModule(id)})
			continue
		case "terminal":
			assembly.Modules = append(assembly.Modules, serviceTestTerminalHandler{serviceTestModule: serviceTestModule(id)})
			continue
		}
		assembly.Modules = append(assembly.Modules, serviceTestModule(id))
	}
	return assembly
}

func (m serviceTestModule) SchemaDDL() []string {
	switch string(m) {
	case "terminal":
		return []string{
			`CREATE TABLE IF NOT EXISTS terminals (id TEXT PRIMARY KEY,worktree TEXT REFERENCES worktrees(id) ON DELETE CASCADE,owner TEXT REFERENCES users(id),body BLOB NOT NULL);`,
			`CREATE TABLE IF NOT EXISTS terminal_settings (singleton INTEGER PRIMARY KEY CHECK(singleton=1),body BLOB NOT NULL);`,
		}
	case "ssh":
		return []string{
			`CREATE TABLE IF NOT EXISTS ssh_profiles (id TEXT PRIMARY KEY,user TEXT REFERENCES users(id),body BLOB NOT NULL,credential TEXT NOT NULL);`,
			`CREATE TABLE IF NOT EXISTS terminals (id TEXT PRIMARY KEY,worktree TEXT REFERENCES worktrees(id) ON DELETE CASCADE,owner TEXT REFERENCES users(id),body BLOB NOT NULL);`,
		}
	case "databases":
		return []string{
			`CREATE TABLE IF NOT EXISTS database_profiles (id TEXT PRIMARY KEY,user TEXT REFERENCES users(id),body BLOB NOT NULL,password TEXT NOT NULL,password_target BLOB);`,
		}
	default:
		return nil
	}
}

func moduleFixtureNode(t *testing.T, modules ...string) *Node {
	t.Helper()
	return serviceTestNode(t, fixtureModuleAssembly(modules...))
}
