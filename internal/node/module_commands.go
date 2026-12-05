package node

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func moduleUnavailable(family string) error {
	return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: family + " module is unavailable"}
}

func databaseCommand(kind string) bool {
	switch kind {
	case "test_database", "check_database", "browse_database", "query_database", "cancel_database":
		return true
	}
	return false
}

func databaseProfileCommand(kind string) bool {
	return kind == "list_databases" || kind == "save_database" || kind == "remove_database"
}

func sshResourceCommand(kind string) bool {
	switch kind {
	case "browse_ssh_directory", "download_ssh_file", "stage_ssh_upload", "finish_ssh_upload", "modify_ssh_file", "run_ssh", "transfer_ssh", "cancel_ssh":
		return true
	}
	return false
}

func sshCommand(kind string) bool {
	switch kind {
	case "list_ssh", "save_ssh", "remove_ssh", "trust_ssh", "check_ssh", "install_host", "update_ssh_host", "read_host_install", "cancel_ssh",
		"open_ssh_terminal", "close_ssh_terminal", "list_ssh_terminals":
		return true
	}
	return sshResourceCommand(kind)
}

func (node *Node) moduleWritesConfiguration(command protocol.Command) bool {
	if command.Kind == protocol.CallNativeModule {
		// checkCommandModule has already verified the call and its registration.
		call := command.Data.(*protocol.NativeModuleCall)
		service, _ := (nodeModuleHost{node: node}).ModuleService(call.Module)
		policies, ok := service.(moduleapi.CommandPolicies)
		return ok && policies.RegisteredCommands()[call.Action].ConfigurationWrite
	}
	handler := node.modules.CommandHandlerFor(command.Kind)
	return handler != nil && handler.RegisteredCommands()[command.Kind].ConfigurationWrite
}

func terminalCommand(kind string) bool {
	switch kind {
	case "create_terminal", "open_tool_terminal", "open_terminal", "list_terminal_tools", "close_terminal", "list_terminals", "inspect_terminal", "claim_terminal", "input_terminal", "resize_terminal", "set_terminal_appearance",
		"read_terminal_settings", "save_terminal_settings", "list_shells", "open_ssh_terminal", "close_ssh_terminal", "list_ssh_terminals":
		return true
	}
	return false
}

func (node *Node) moduleActive(m moduleapi.Module) bool {
	if _, ok := m.(moduleapi.WorkspaceExtension); ok {
		return node.boundWorkspaceModules[m.ID()]
	}
	if h, ok := m.(moduleapi.CommandHandler); ok {
		return len(h.RegisteredCommands()) > 0
	}
	switch m.ID() {
	case "databases", "ssh", "terminal", "git", "worktrees":
		return false
	}
	return true
}

func (node *Node) checkCommandModule(command protocol.Command) error {
	kind := command.Kind
	if kind == protocol.CallNativeModule {
		call, ok := command.Data.(*protocol.NativeModuleCall)
		if !ok || call == nil {
			return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid native module call"}
		}
		if svc, ok := (nodeModuleHost{node: node}).ModuleService(call.Module); !ok || svc == nil {
			return moduleUnavailable(call.Module)
		}
	}
	if node.modules.DisableManagementRoutes {
		switch kind {
		case "read_hooks", "save_hooks":
			return moduleUnavailable("hooks")
		case "identity":
			if action, ok := command.Data.(*protocol.IdentityCommand); ok {
				switch action.Kind {
				case "read_host_directory", "sponsor_device", "revoke_device", "confirm_sponsorship":
					return moduleUnavailable("connections")
				}
			}
		case "read_network_settings", "save_network_settings", "list_network_presets", "probe_network":
			return moduleUnavailable("connections")
		case "read_python_settings", "save_python_settings":
			return moduleUnavailable("runtime")
		case "inspect_host", "read_host_metrics", "stop_host_process", "install_host", "update_ssh_host", "read_host_install", "list_wsl_distributions", "install_wsl_host", "read_wsl_host_install", "cancel_wsl_host_install":
			return moduleUnavailable("runtime")
		}
	}
	if (databaseCommand(kind) || databaseProfileCommand(kind)) && node.modules.CommandHandlerFor("query_database") == nil {
		return moduleUnavailable("databases")
	}
	if sshCommand(kind) && node.modules.CommandHandlerFor("check_ssh") == nil {
		return moduleUnavailable("ssh")
	}
	if terminalCommand(kind) && node.modules.CommandHandlerFor("create_terminal") == nil {
		return moduleUnavailable("terminal")
	}
	if draft, ok := command.Data.(*protocol.ProjectsDraft); ok && kind == "create_project" && draft.Source.Kind != "local" && node.workspace.ProjectSources[draft.Source.Kind] == nil {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "project source is unavailable"}
	}
	if input, ok := command.Data.(*protocol.ConversationCheckpointHunkSelection); ok && input.Operation != protocol.ConversationCheckpointHunkOperationReject && node.workspace.StageTurnHunk == nil {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "hunk staging is unavailable"}
	}
	return nil
}
