package protocol

import (
	"time"

	"github.com/google/uuid"
)

const RequestRetention = 7 * 24 * time.Hour

// NewRequest captures one command identity for dispatch and later reconciliation.
func NewRequest(target NodeID, command Command) Request {
	return Request{Version: VERSION, ID: RequestID(uuid.Must(uuid.NewV7())), Target: target, Command: command}
}

// CreatedAt reports the capture time encoded in new request identifiers.
// Opaque identifiers remain valid for dispatch and exact replay.
func (id RequestID) CreatedAt() (time.Time, bool) {
	value := uuid.UUID(id)
	if value.Variant() != uuid.RFC4122 || value.Version() != 7 {
		return time.Time{}, false
	}
	return time.Unix(value.Time().UnixTime()), true
}

// Durable follows the v1 admission classification shared by Node and controllers.
func (command Command) Durable() bool {
	if ProjectTaskFollowUpResource(command.Kind) {
		return false
	} // The resource channel returns a turn keyed by task and delivery, not a request receipt.
	if command.Kind == "call_host_handler" {
		call, ok := HostHandlerPayload(command)
		return !ok || !call.ReadOnly
	}
	if command.Kind == CallPackageSource {
		switch call := command.Data.(type) {
		case *PackageSourceCall:
			return call == nil || call.Operation != "bindings"
		case PackageSourceCall:
			return call.Operation != "bindings"
		}
		return true
	}
	if command.Kind == CallNativeModule {
		switch call := command.Data.(type) {
		case NativeModuleCall:
			return !call.ReadOnly
		case *NativeModuleCall:
			return call == nil || !call.ReadOnly
		}
		return true
	}
	if command.Kind == "identity" {
		switch action := command.Data.(type) {
		case IdentityCommand:
			return !action.ReadOnly()
		case *IdentityCommand:
			return action == nil || !action.ReadOnly()
		}
		return true
	}
	if command.Kind == "configuration_follow" {
		var action ConfigurationFollowCommand
		switch value := command.Data.(type) {
		case ConfigurationFollowCommand:
			action = value
		case *ConfigurationFollowCommand:
			if value != nil {
				action = *value
			}
		}
		return action.Action != "read" && action.Action != "manifest" && action.Action != "cache_package" && action.Action != "package_state" && action.Action != "kv_pending" && action.Action != "snapshot_state" && action.Action != "apply_page"
	}
	if command.Kind == "dispatch" {
		var action DispatchCommand
		switch payload := command.Data.(type) {
		case CommandDispatchPayload:
			action = payload.Action
		case *CommandDispatchPayload:
			if payload != nil {
				action = payload.Action
			}
		}
		switch action.Kind {
		case "list_handlers", "list_schedules", "list_jobs", "read_job", "read_result":
			return false
		}
		return true
	}
	switch command.Kind {
	case "complete_browser",
		"snapshot",
		"read_artifact",
		"list_artifacts",
		"list_artifact_revisions",
		"read_project_catalog",
		"read_resource_catalog",
		"read_activity_catalog",
		"read_worktree_catalog",
		"open_port",
		"cancel_port",
		"read_host_install",
		"list_wsl_distributions",
		"read_wsl_host_install",
		"browse_ssh_directory",
		"download_ssh_file",
		"stage_ssh_upload",
		"list_ssh",
		"list_ssh_terminals",
		"list_databases",
		"list_plugins",
		"list_connector_types",
		"inspect_connector_cli",
		"list_connections",
		"read_skill_document",
		"discover_skills",
		"discover_registry_skill",
		"discover_skill_upload",
		"discover_local_skills",
		"search_plugin_catalog",
		"search_skill_catalog",
		"read_catalog_plugin",
		"read_catalog_plugin_info",
		"inspect_plugin_source",
		"check_plugin_update",
		"check_plugin_updates",
		"upload_plugin",
		"inspect_plugin_upload",
		"read_plugin_callback",
		"read_plugin",
		"read_plugin_version",
		"read_plugin_settings",
		"read_plugin_mcp",
		"read_plugin_value",
		"read_plugin_conversation_value",
		"list_plugin_keys",
		"search_plugin_values",
		"list_plugin_models",
		"resolve_plugin_model",
		"read_plugin_connection",
		"read_plugin_view",
		"list_roles",
		"list_teams",
		"read_compaction_settings",
		"read_team_settings",
		"read_bot_memory",
		"read_bot_catalog",
		"read_role_skills",
		"list_providers",
		"read_provider_directory",
		"read_provider_key",
		"list_channel_presets",
		"refresh_model_catalog",
		"read_model_catalog",
		"request_provider_http",
		"run_plugin_program",
		"discover_models",
		"read_conversation",
		"read_conversation_runs",
		"read_conversation_run",
		"read_session",
		"list_associated_sessions",
		"list_project_task_work",
		"read_usage",
		"read_activity",
		"read_turn_capture",
		"read_turn",
		"read_tool_detail",
		"search_conversation",
		"list_conversation_assets",
		"list_file_checkpoints",
		"read_turn_diff",
		"read_turn_hunks",
		"read_queued_turn",
		"list_terminals",
		"list_terminal_tools",
		"list_commands",
		"read_command",
		"read_command_page",
		"read_tool_output",
		"read_terminal_settings",
		"read_power_settings",
		"read_telemetry_settings",
		"send_diagnostics",
		"read_network_settings",
		"list_network_presets",
		"probe_network",
		"read_sandbox_settings",
		"list_standing_approvals",
		"read_search_settings",
		"read_backup_settings",
		"export_configuration",
		"configuration_sync",
		"list_backups",
		"download_backup",
		"upload_backup",
		"read_python_settings",
		"dismiss_installation",
		"read_installations",
		"decide",
		"read_local_model_settings",
		"read_local_models",
		"refresh_local_model",
		"cancel_local_model",
		"list_shells",
		"read_plugin_secret",
		"list_media_models",
		"read_media_settings",
		"synthesize_speech",
		"count_feature",
		"search_models",
		"read_model_versions",
		"resolve_model",
		"query_knowledge",
		"read_knowledge_citation",
		"list_knowledge_collections",
		"inspect_terminal",
		"input_terminal",
		"resize_terminal",
		"set_terminal_appearance",
		"inspect_request",
		"list_credentials",
		"browse_database",
		"test_database",
		"inspect_host",
		"read_host_metrics",
		"read_plugin_memory",
		"read_computer_permissions",
		"request_computer_permission",
		"list_directory",
		"browse_files",
		"read_file",
		"search_code",
		"outline_code",
		"graph_code",
		"cancel_code_index_query",
		"fetch_web",
		"cancel_web_fetch",
		"search_web",
		"cancel_web_search",
		"test_search_driver",
		"read_code_index_settings",
		"read_hooks",
		"read_personal_instructions",
		"read_computer_settings",
		"read_external_browser_settings",
		"read_suggestion_settings",
		"read_memory_catalog",
		"read_memory_entry",
		"read_provider_account_usage",
		"list_scheduled_tasks",
		"read_scheduled_task",
		"read_scheduled_task_runtime",
		"read_scheduled_task_history",
		"list_reminders",
		"read_reminder",
		"read_reminder_history",
		"read_file_lines",
		"read_image",
		"find_files",
		"read_office",
		"read_notebook",
		"download_file",
		"upload_file",
		"upload_attachment",
		"read_attachment",
		"download_attachment",
		"download_image",
		"cancel_file_transfer",
		"search_files",
		"inspect_git",
		"read_git_head",
		"list_git_branches",
		"resolve_git_revision",
		"list_worktrees",
		"read_git_stash",
		"read_git_output",
		"list_git_remote_tags",
		"read_git_log",
		"read_git_commit",
		"read_git_show",
		"list_git_changes",
		"read_git_change",
		"read_git_context",
		"read_git_blame",
		"read_git_diff":
		return false
	default:
		return true
	}
}
