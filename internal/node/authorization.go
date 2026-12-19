package node

import (
	"context"
	"database/sql"
	"reflect"
	"strings"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type accessPolicy uint8

const (
	accessResource accessPolicy = iota + 1
	accessCollection
	accessPersonal
	accessMachine
	accessDevice
	accessCreateProject
	accessManageProject
	accessDirectSync
)

const (
	ordinaryCommand    = false
	configurationWrite = true
)

type commandPolicy struct {
	access             accessPolicy
	configurationWrite bool
}

// Policies are an explicit protocol allowlist. A new command must choose its
// authorization boundary before it can reach any specialized dispatcher.
var commandPolicies = func() map[string]commandPolicy {
	values := map[string]commandPolicy{}
	add := func(access accessPolicy, configurationWrite bool, kinds string) {
		for _, kind := range strings.Fields(kinds) {
			if _, ok := values[kind]; ok {
				panic("duplicate command policy: " + kind)
			}
			values[kind] = commandPolicy{access: access, configurationWrite: configurationWrite}
		}
	}
	add(accessResource, ordinaryCommand, protocol.CallNativeModule)
	add(accessResource, ordinaryCommand, protocol.CallPackageSource)
	add(accessResource, ordinaryCommand, "stop_project_task")
	add(accessDirectSync, ordinaryCommand, "configuration_sync check_project_task_follow_up queue_project_task_follow_up read_project_task_follow_up")
	add(accessCreateProject, ordinaryCommand, `create_project register_project`)
	add(accessManageProject, ordinaryCommand, `update_project remove_project`)
	// A configuration transfer is personal; its machine settings are included
	// and applied only for a machine administrator.
	add(accessPersonal, ordinaryCommand, `call_host_handler export_configuration read_ai_settings run_ai`)
	add(accessPersonal, configurationWrite, "save_ai_settings")
	add(accessPersonal, configurationWrite, `import_configuration`)
	add(accessCollection, ordinaryCommand, `snapshot read_project_catalog read_resource_catalog read_activity_catalog list_associated_sessions list_project_task_work read_usage`)
	add(accessMachine, ordinaryCommand, `browse_files manage_files read_power_settings save_power_settings read_telemetry_settings save_telemetry_settings reset_telemetry_identity send_diagnostics report_diagnostic read_network_settings save_network_settings probe_network list_network_presets read_sandbox_settings save_sandbox_settings read_hooks save_hooks read_personal_instructions save_personal_instructions read_python_settings save_python_settings read_local_models read_local_model_settings save_local_model_settings register_local_model install_local_model delete_local_model refresh_local_model cancel_local_model list_backups clean_storage read_backup_settings save_backup_settings export_backup upload_backup download_backup restore_backup restore_backup_file inspect_host update_host read_host_metrics stop_host_process install_host read_host_install install_wsl_host read_wsl_host_install cancel_wsl_host_install list_wsl_distributions read_computer_permissions request_computer_permission read_computer_settings save_computer_settings decide`)
	add(accessPersonal, ordinaryCommand, `read_bot_memory read_bot_catalog list_market_sources read_role_skills`)
	add(accessPersonal, configurationWrite, `save_bot_memory undo_bot_memory install_team_template install_market_bot put_role_skill remove_role_skill set_role_skill_enabled install_role_skill`)
	add(accessPersonal, ordinaryCommand, `identity configuration_follow list_standing_approvals create_standing_approval revoke_standing_approval preconnect_model list_providers read_provider_directory list_credentials read_provider_key discover_models resolve_model request_provider_http run_plugin_program execute_provider_http read_model_catalog refresh_model_catalog read_model_versions list_channel_presets search_models list_roles list_teams read_team_settings read_compaction_settings read_media_settings list_media_models use_media list_ssh save_ssh remove_ssh check_ssh trust_ssh run_ssh browse_ssh_directory download_ssh_file modify_ssh_file transfer_ssh stage_ssh_upload finish_ssh_upload update_ssh_host list_databases save_database remove_database check_database test_database browse_database query_database list_connections list_connector_types probe_connection read_plugin_connection inspect_connector_cli list_plugins read_plugin read_plugin_version read_plugin_view read_plugin_callback cancel_plugin_call call_plugin generate_plugin_text request_plugin_http read_plugin_settings read_plugin_secret read_plugin_mcp check_plugin_mcp inspect_plugin_source inspect_plugin_upload search_plugin_catalog read_catalog_plugin read_catalog_plugin_info check_plugin_update check_plugin_updates discover_skills discover_local_skills discover_registry_skill discover_skill_upload search_skill_catalog read_skill_document read_plugin_value write_plugin_value write_indexed_plugin_value remove_plugin_value list_plugin_keys search_plugin_values read_plugin_conversation_value write_plugin_conversation_value remove_plugin_conversation_value plugin_transaction dispatch stop_dispatch_turn list_plugin_models resolve_plugin_model list_knowledge_collections create_knowledge_collection update_knowledge_collection delete_knowledge_collection pause_knowledge_collection rebuild_knowledge_collection query_knowledge read_knowledge_citation read_plugin_memory read_search_settings test_search_driver read_terminal_settings save_terminal_settings list_shells read_external_browser_settings save_external_browser_settings read_memory_catalog read_memory_entry save_memory_entry delete_memory_entry save_memory_settings read_provider_account_usage list_scheduled_tasks read_scheduled_task save_scheduled_task remove_scheduled_task run_scheduled_task read_scheduled_task_runtime read_scheduled_task_history cancel_scheduled_task_job stop_scheduled_task_job list_reminders read_reminder save_reminder remove_reminder read_reminder_history deliver_reminder`)
	add(accessPersonal, configurationWrite, `put_provider save_provider remove_provider begin_provider_login complete_provider_login cancel_provider_login put_role remove_role put_team remove_team save_team_settings save_compaction_settings save_media_settings update_connection set_connection_enabled remove_connection disconnect_connection start_connector_login submit_connector_input confirm_connector_consent cancel_connector_login save_plugin_settings save_plugin_mcp set_plugin_mcp_allowed set_plugin_enabled remove_plugin install_plugin install_plugin_source install_catalog_plugin set_plugin_pinned install_plugin_upload install_bundled_plugin install_mcp upload_plugin install_skill install_registry_skill install_skill_upload save_search_settings`)
	add(accessDevice, ordinaryCommand, `inspect_request count_feature synthesize_speech complete_browser read_installations dismiss_installation cancel_database cancel_ssh cancel_port cancel_file_transfer finish_file_upload finish_attachment_upload cancel_web_fetch cancel_web_search`)
	add(accessResource, ordinaryCommand, `start_project_task resume_controller_login retry_child_turn apply_changes apply_git_hunk apply_turn_hunk archive_sessions claim_terminal close_ssh_terminal close_terminal compact_context continue_turn copy_entry copy_entry_to create_directory create_git_branch create_git_commit create_managed_worktree create_session create_session_at create_terminal create_worktree delete_file delete_git_branch deliver_background discard_attachment dismiss_notifications dismiss_read_notifications download_attachment download_file download_image edit_file edit_notebook edit_queued_turn fetch_web find_files fork_conversation fork_conversation_at guide_queued_turn guide_turn import_session input_terminal inspect_git inspect_terminal list_artifact_revisions list_artifacts list_commands list_conversation_assets list_directory list_file_checkpoints list_git_branches list_git_changes list_git_remote_tags list_ssh_terminals list_terminal_tools list_terminals list_worktrees mark_notification_read mark_notifications_read merge_git_branch move_conversation move_entry_to move_file move_queued_turn open_port open_ssh_terminal open_terminal open_tool_terminal publish_notification queue_turn read_activity read_artifact read_attachment read_command read_command_page read_conversation read_conversation_run read_conversation_runs read_file read_file_lines read_git_blame read_git_change read_git_commit read_git_context read_git_diff read_git_head read_git_log read_git_output read_git_show read_git_stash read_image read_notebook read_office read_queued_turn read_session read_tool_detail read_tool_output read_turn read_turn_capture read_turn_diff read_turn_hunks read_worktree_catalog register_worktree remove_queued_turn remove_session remove_sessions remove_worktree rename_entry rename_git_branch rename_session replace_turn resize_terminal resolve_approval resolve_git_revision resolve_question restore_file_checkpoint rewind_conversation run_command run_git_action search_conversation search_files search_web send_queued_turn set_queue_paused set_session_archived set_session_config set_session_member_model set_session_order set_session_read set_session_roles set_session_team set_terminal_appearance start_queued_turn start_session stop_command stop_commands stop_turn submit_task submit_turn switch_git_branch trash_entry trash_file update_git_index upload_attachment upload_file withdraw_guidance write_artifact write_command write_file use_browser use_external_browser`)
	return values
}()

const resourceAccessDenied = "resource access is unavailable"

func permissionDenied() error {
	return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: resourceAccessDenied}
}

type capturedDispatchKey struct{}

// dispatchCaptured retains the verified actor of admitted in-process callbacks.
// The original device remains the ledger caller after its trust is revoked.
func (node *Node) dispatchCaptured(ctx context.Context, caller protocol.NodeID, request protocol.Request) (link.Admission, error) {
	if _, ok := store.UserFromContext(ctx); !ok {
		return link.Admission{}, permissionDenied()
	}
	return node.Dispatch(context.WithValue(ctx, capturedDispatchKey{}, true), caller, request)
}

func (node *Node) authorizeCommand(ctx context.Context, caller protocol.NodeID, request protocol.Request) (context.Context, error) {
	verified, err := node.authorizeCommandRaw(ctx, caller, request)
	return verified, nodeFault(err)
}

func (node *Node) authorizeCommandRaw(ctx context.Context, caller protocol.NodeID, request protocol.Request) (context.Context, error) {
	ctx = node.pluginContext(ctx)
	var verified context.Context
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var user protocol.User
		var err error
		// Only the private callback entry point can retain an admitted principal.
		// Public peers always resolve current membership, including revocation.
		captured, _ := ctx.Value(capturedDispatchKey{}).(bool)
		if caller == node.ID() || captured {
			user, err = store.CurrentUser(ctx, db)
		} else {
			user, err = store.CallerUser(ctx, db, node.ID(), caller)
		}
		if err != nil {
			return err
		}
		verified = store.WithUser(ctx, user)
		if request.Command.Durable() {
			storage, err := store.CapturedUser(verified, db)
			if err != nil {
				return err
			}
			verified = store.WithCapturedUser(verified, storage)
		}
		return node.authorizeCommandDB(verified, db, caller, request)
	})
	return verified, err
}

func (node *Node) authorizeCommandDB(ctx context.Context, db *sql.Conn, caller protocol.NodeID, request protocol.Request) error {
	if err := node.checkCommandModule(request.Command); err != nil {
		return err
	}
	policy, ok := commandPolicies[request.Command.Kind]
	if !ok {
		return permissionDenied()
	}
	user, err := store.CurrentUser(ctx, db)
	if err != nil {
		return err
	}
	if user.State != "active" {
		return permissionDenied()
	}
	if policy.configurationWrite || node.moduleWritesConfiguration(request.Command) {
		managed, err := store.HasConfigurationSource(ctx, db, user)
		if err != nil {
			return err
		}
		if node.headless || managed {
			return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "change executor settings on the paired desktop"}
		}
	}
	if request.Command.Kind == "update_host" {
		captured, _ := ctx.Value(capturedDispatchKey{}).(bool)
		if request.Plugin != nil || captured {
			return permissionDenied()
		}
	}
	if request.Plugin != nil && (request.Command.Kind == "start_project_task" || request.Command.Kind == "stop_project_task" || request.Command.Kind == "list_project_task_work") {
		return permissionDenied()
	}
	if task, ok := dispatchPayload[protocol.StartProjectTaskInput](request.Command.Data); ok && task.HasSourceSettings() {
		if task.ExecutionNode == nil || *task.ExecutionNode != node.ID() || user.Controller == nil || *user.Controller != caller {
			return permissionDenied()
		}
		if _, err := store.SyncPeer(ctx, db, node.ID(), caller, "source"); err != nil {
			return err
		}
	}
	if request.Command.Kind == "create_standing_approval" || request.Command.Kind == "revoke_standing_approval" {
		// Standing approval grants can only be created or revoked directly by
		// the local user from Desktop UI — never by plugins, modules, models,
		// captured dispatch callbacks, or remote users.
		captured, _ := ctx.Value(capturedDispatchKey{}).(bool)
		if request.Plugin != nil || captured || !user.Local {
			return permissionDenied()
		}
	}
	if request.Command.Kind == "list_standing_approvals" && (request.Plugin != nil || !user.Local) {
		return permissionDenied()
	}
	if request.Command.Kind == protocol.CallPackageSource {
		// Only a Node-authenticated callback owns this source binding.
		if caller != node.ID() {
			return permissionDenied()
		}
		_, err := packageSourceProject(ctx, db, request.Plugin)
		return err
	}
	if request.Command.Kind == protocol.CallNativeModule {
		// Module JSON is opaque to the core. Authorize the typed outer project
		// (or opt-in profile scope for cross-project native services) and keep
		// scoped plugin callers on their existing, capability-checked APIs.
		input, ok := request.Command.Data.(*protocol.NativeModuleCall)
		if request.Plugin != nil || !ok || input == nil {
			return permissionDenied()
		}
		switch input.Scope {
		case "":
			if input.ProjectID == (protocol.ProjectID{}) {
				return permissionDenied()
			}
			_, err := moduleProjectPath(ctx, db, input.ProjectID)
			return err
		case protocol.NativeModuleScopeProfile:
			svc, found := nodeModuleHost{node: node}.ModuleService(input.Module)
			profileSvc, allowed := svc.(moduleapi.ProfileModuleService)
			if !found || !allowed || !profileSvc.AllowProfileScope() {
				return permissionDenied()
			}
			if input.ProjectID == (protocol.ProjectID{}) {
				return nil
			}
			_, err := moduleProjectPath(ctx, db, input.ProjectID)
			return err
		default:
			return permissionDenied()
		}
	}
	if input, ok := request.Command.Data.(*protocol.StartProjectTaskInput); ok && input.ExecutionNode != nil {
		if request.Plugin != nil || *input.ExecutionNode == (protocol.NodeID{}) {
			return permissionDenied()
		}
		if *input.ExecutionNode != node.ID() {
			if !user.Local || node.headless {
				return permissionDenied()
			}
			_, err := store.SyncPeer(ctx, db, node.ID(), *input.ExecutionNode, "executor")
			return err // The executor authorizes its own project and worktree.
		}
		if !user.Local {
			if _, err := store.SyncPeer(ctx, db, node.ID(), caller, "source"); err != nil {
				return err
			}
		}
	}
	if request.Command.UsesDraftAttachment() {
		storage, captured := store.CapturedUserFromContext(ctx)
		if request.Plugin != nil || captured && storage != user.ID {
			return permissionDenied()
		}
		// The transfer service and the draft table check the authenticated user
		// and device in place of worktree membership.
		return nil
	}
	switch policy.access {
	case accessDirectSync:
		// Only the direct peer resource channel admits this command.
		return permissionDenied()
	case accessMachine:
		if !user.Administrator {
			return permissionDenied()
		}
		// These machine settings affect all users on this execution Node.
		if request.Plugin != nil {
			switch request.Command.Kind {
			case "read_hooks", "save_hooks", "read_personal_instructions", "save_personal_instructions":
				return permissionDenied()
			}
		}
	case accessPersonal:
		// Personal stores apply their own canonical ownership checks. Resource
		// references inside a scoped plugin request remain an independent boundary.
	case accessCreateProject:
		var path string
		switch input := request.Command.Data.(type) {
		case *protocol.ProjectsDraft:
			path = input.Path
		case *protocol.CommandRegisterProjectPayload:
			path = input.Path
		}
		var id string
		err := db.QueryRowContext(ctx, "SELECT id FROM projects WHERE path=?1", path).Scan(&id)
		if err == nil {
			parsed, err := protocol.ParseProjectID(id)
			if err != nil {
				return err
			}
			if err = store.CheckProjectAccess(ctx, db, parsed, true); err != nil {
				return err
			}
		} else if err != sql.ErrNoRows {
			return err
		}
	case accessManageProject:
		switch input := request.Command.Data.(type) {
		case *protocol.CommandUpdateProjectPayload:
			return store.CheckProjectAccess(ctx, db, input.Expected.ID, true)
		case *protocol.CommandRemoveProjectPayload:
			return store.CheckProjectAccess(ctx, db, input.Expected.ID, true)
		default:
			return permissionDenied()
		}
	}
	if input, ok := request.Command.Data.(*protocol.CommandCreateSessionAtPayload); ok && input.Target != node.ID() {
		// Destination IDs belong to the remote host, which authenticates and checks
		// them. The forwarding service checks the local provider separately.
		if !user.Local {
			return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "only the local controller can forward configuration to another Node"}
		}
		return nil
	}
	if policy.access == accessResource {
		switch input := request.Command.Data.(type) {
		case *protocol.TerminalLaunch:
			if input.Worktree == (protocol.WorktreeID{}) {
				if request.Plugin != nil || !user.Administrator {
					return permissionDenied()
				}
				return nil
			}
		case *protocol.CommandCloseTerminalPayload:
			if input.Worktree == (protocol.WorktreeID{}) {
				if err := store.CheckTerminalAccess(ctx, db, input.Terminal); err != nil {
					return err
				}
				if request.Plugin != nil {
					return authorizeResourceValue(ctx, db, reflect.ValueOf(request.Plugin))
				}
				return nil
			}
		}
		if err := authorizeResourceValue(ctx, db, reflect.ValueOf(request.Command.Data)); err != nil {
			return err
		}
	}
	if request.Plugin != nil {
		return authorizeResourceValue(ctx, db, reflect.ValueOf(request.Plugin))
	}
	return nil
}

// Walk typed resource identifiers, including optional and nested launches and
// every member of a batch. Text and numeric identifiers are never guessed.
func authorizeResourceValue(ctx context.Context, db *sql.Conn, v reflect.Value) error {
	if !v.IsValid() {
		return nil
	}
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	if v.CanInterface() {
		switch id := v.Interface().(type) {
		case protocol.ProjectID:
			return store.CheckProjectAccess(ctx, db, id, false)
		case protocol.WorktreeID:
			return store.CheckWorktreeAccess(ctx, db, id)
		case protocol.SessionID:
			return store.CheckSessionAccess(ctx, db, id)
		case protocol.TerminalID:
			return store.CheckTerminalAccess(ctx, db, id)
		case protocol.TurnID:
			return store.CheckTurnAccess(ctx, db, id)
		case protocol.ArtifactID:
			return store.CheckArtifactAccess(ctx, db, id)
		case protocol.NotificationID:
			return store.CheckNotificationAccess(ctx, db, id)
		case protocol.ApprovalID:
			return store.CheckChildAccess(ctx, db, "approval", id.String())
		case protocol.QuestionID:
			return store.CheckChildAccess(ctx, db, "question", id.String())
		case protocol.CheckpointID:
			return store.CheckChildAccess(ctx, db, "checkpoint", id.String())
		case protocol.AttachmentID:
			return store.CheckChildAccess(ctx, db, "attachment", id.String())
		}
	}
	switch v.Kind() {
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[protocol.ConversationInput]() {
			return nil
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				if err := authorizeResourceValue(ctx, db, v.Field(i)); err != nil {
					return err
				}
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := authorizeResourceValue(ctx, db, v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Map:
		iter := v.MapRange()
		for iter.Next() {
			if err := authorizeResourceValue(ctx, db, iter.Value()); err != nil {
				return err
			}
		}
	}
	return nil
}

func userFromContext(ctx context.Context) protocol.User {
	user, _ := store.UserFromContext(ctx)
	return user
}
