package node

import (
	"github.com/sailry/sailry-harness/internal/link"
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

func sshProfileCommand(kind string) bool {
	switch kind {
	case "list_ssh", "save_ssh", "remove_ssh", "trust_ssh", "read_host_install":
		return true
	}
	return false
}

func (node *Node) moduleWritesConfiguration(command protocol.Command) bool {
	if command.Kind == protocol.CallNativeModule {
		// checkCommandModule has already verified the call and its registration.
		call := command.Data.(*protocol.NativeModuleCall)
		service, _ := (nodeModuleHost{node: node}).ModuleService(call.Module)
		policies, ok := service.(moduleapi.CommandPolicies)
		return ok && policies.RegisteredCommands()[call.Action].ConfigurationWrite
	}
	return node.modules.CommandWritesConfiguration(command.Kind)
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
	return moduleapi.DeclaresRuntime(node.modules, m)
}

// ToolsForTurn predates static catalogs. Allow a legacy module to supply
// turn-dependent tools without advertising an unregistered runtime service.
func (node *Node) moduleToolsEnabled(m moduleapi.Module) bool {
	switch m.(type) {
	case moduleapi.WorkspaceExtension, moduleapi.CommandHandler:
		return node.moduleActive(m)
	}
	return true
}

func (node *Node) hasModuleCommand(kind string) bool {
	owner, handler := node.modules.CommandModuleFor(kind)
	return handler != nil && node.moduleActive(owner)
}

func (node *Node) checkCommandModule(command protocol.Command) error {
	kind := command.Kind
	if !knowledgeAvailable && knowledgeCommand(kind) {
		return moduleUnavailable("knowledge")
	}
	if kind == protocol.CallNativeModule {
		call, ok := command.Data.(*protocol.NativeModuleCall)
		if !ok || call == nil {
			return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid native module call"}
		}
		if svc, ok := (nodeModuleHost{node: node}).ModuleService(call.Module); !ok || svc == nil {
			return moduleUnavailable(call.Module)
		}
	}
	all := node.modules.DisableManagementRoutes
	if all || !hooksAvailable || node.modules.DisableHooks {
		if kind == "read_hooks" || kind == "save_hooks" {
			return moduleUnavailable("hooks")
		}
	}
	if !link.RemoteAvailable {
		switch kind {
		case "install_host", "update_ssh_host", "read_host_install", "install_wsl_host", "read_wsl_host_install", "cancel_wsl_host_install":
			return moduleUnavailable("remote")
		}
	}
	if all || !link.RemoteAvailable || node.modules.DisableConnectionManagement {
		switch kind {
		case "identity":
			if action, ok := command.Data.(*protocol.IdentityCommand); ok {
				switch action.Kind {
				case "read_host_directory", "sponsor_device", "revoke_device", "confirm_sponsorship":
					return moduleUnavailable("connections")
				}
			}
		case "read_network_settings", "save_network_settings", "list_network_presets", "probe_network":
			return moduleUnavailable("connections")
		}
	}
	switch kind {
	case "inspect_host", "update_host", "read_host_metrics", "stop_host_process":
		if !node.modules.DeviceManagementEnabled() || node.hostSampler == nil {
			return moduleUnavailable("device")
		}
	}
	if all || node.modules.DisableRuntimeManagement {
		switch kind {
		case "read_python_settings", "save_python_settings", "install_host", "update_ssh_host", "read_host_install", "list_wsl_distributions", "install_wsl_host", "read_wsl_host_install", "cancel_wsl_host_install":
			return moduleUnavailable("runtime")
		}
	}
	// Stored profile operations run inside the Node's transaction. Their
	// providers register the corresponding execution command, not the CRUD
	// commands themselves. All delegated operations require their own handler.
	switch {
	case databaseProfileCommand(kind):
		if !node.hasModuleCommand("query_database") {
			return moduleUnavailable("databases")
		}
	case sshProfileCommand(kind):
		if !node.hasModuleCommand("check_ssh") {
			return moduleUnavailable("ssh")
		}
	case databaseCommand(kind), sshResourceCommand(kind), terminalCommand(kind),
		kind == "check_ssh", kind == "install_host", kind == "update_ssh_host":
		if !node.hasModuleCommand(kind) {
			return moduleUnavailable(kind)
		}
	}
	// Opening a remote shell is handled by SSH. Listing and closing it are
	// handled by the terminal provider. Both endpoints must be configured.
	switch kind {
	case "open_ssh_terminal", "close_ssh_terminal", "list_ssh_terminals":
		if !node.hasModuleCommand("check_ssh") {
			return moduleUnavailable("ssh")
		}
		if !node.hasModuleCommand("create_terminal") {
			return moduleUnavailable("terminal")
		}
	}
	if draft, ok := command.Data.(*protocol.ProjectsDraft); ok && kind == "create_project" && draft.Source.Kind != "local" && node.workspace.ProjectSources[draft.Source.Kind] == nil {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "project source is unavailable"}
	}
	if input, ok := command.Data.(*protocol.ConversationCheckpointHunkSelection); ok && input.Operation != protocol.ConversationCheckpointHunkOperationReject && node.workspace.StageTurnHunk == nil {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "hunk staging is unavailable"}
	}
	return nil
}
