package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func PluginRequestPackage(ctx context.Context, db *sql.Conn, node, caller protocol.NodeID, request protocol.Request, invocation *protocol.PluginInfo) (protocol.PluginInfo, error) {
	info, _, err := pluginRequestPackage(ctx, db, node, caller, request, invocation)
	return info, err
}

// AuthorizePluginRequest keeps verified dispatch provenance inside the Node.
// Authored plugin contexts cannot grant themselves deferred session creation.
func AuthorizePluginRequest(ctx context.Context, db *sql.Conn, node, caller protocol.NodeID, request protocol.Request, invocation *protocol.PluginInfo) (protocol.PluginInfo, error) {
	info, dispatched, err := pluginRequestPackage(ctx, db, node, caller, request, invocation)
	if err == nil {
		err = checkPluginRequest(ctx, db, request, info, dispatched)
	}
	return info, err
}

func pluginRequestPackage(ctx context.Context, db *sql.Conn, node, caller protocol.NodeID, request protocol.Request, invocation *protocol.PluginInfo) (protocol.PluginInfo, bool, error) {
	scope := request.Plugin
	if scope == nil {
		return protocol.PluginInfo{}, false, fault(protocol.ErrorCodePermissionDenied, "plugin provenance is required")
	}
	if invocation != nil {
		return *invocation, false, nil
	}
	if scope.Invocation != nil {
		return protocol.PluginInfo{}, false, fault(protocol.ErrorCodePermissionDenied, "plugin invocation is unavailable")
	}
	if scope.Turn != nil {
		if caller != node {
			return protocol.PluginInfo{}, false, fault(protocol.ErrorCodePermissionDenied, "plugin turn belongs to the execution Node")
		}
		if _, err := activeAgentRun(ctx, db, *scope.Turn); err != nil {
			return protocol.PluginInfo{}, false, err
		}
		capture, err := readTurnCapture(ctx, db, *scope.Turn)
		if err != nil {
			return protocol.PluginInfo{}, false, err
		}
		session, err := ReadSession(ctx, db, capture.Session)
		if err != nil {
			return protocol.PluginInfo{}, false, err
		}
		if scope.Session == nil || *scope.Session != capture.Session || scope.Worktree == nil || *scope.Worktree != session.Worktree {
			return protocol.PluginInfo{}, false, fault(protocol.ErrorCodePermissionDenied, "plugin does not belong to the captured turn")
		}
		// Compile-time native modules run turn-scoped connection/storage commands
		// on their own execution Node with an empty package reference, preserving
		// sharing, approval-claim and host-key checks without requiring a plugin.
		if scope.Package == (protocol.PluginReference{}) {
			return protocol.PluginInfo{}, false, nil
		}
		if !slices.Contains(capture.Plugins, scope.Package) && !IsNativeStorageReference(scope.Package) {
			return protocol.PluginInfo{}, false, fault(protocol.ErrorCodePermissionDenied, "plugin does not belong to the captured turn")
		}
		info, err := ResolvePluginInfo(ctx, db, scope.Package)
		info.Summary.Enabled = true
		return info, false, err
	}
	claimed, sessionStart, err := dispatchPackage(ctx, db, node, caller, request)
	if err != nil {
		return protocol.PluginInfo{}, false, err
	}
	if claimed != nil {
		claimed.Summary.Enabled = true
		return *claimed, sessionStart, nil
	}
	if info, ok := NativeStorageInfoForReference(scope.Package); ok {
		if caller != node || scope.Invocation != nil {
			return protocol.PluginInfo{}, false, fault(protocol.ErrorCodePermissionDenied, "native module storage is internal to this Node")
		}
		if legacy, err := ReadPlugin(ctx, db, scope.Package.Name); err != nil {
			return protocol.PluginInfo{}, false, err
		} else if legacy != nil {
			return protocol.PluginInfo{}, false, fault(protocol.ErrorCodePermissionDenied, scope.Package.Name+" storage is owned by the installed plugin")
		}
		return info, false, nil
	}
	current, err := ReadPlugin(ctx, db, scope.Package.Name)
	if err != nil {
		return protocol.PluginInfo{}, false, err
	}
	if current == nil {
		return protocol.PluginInfo{}, false, fault(protocol.ErrorCodeNotFound, "plugin is not installed")
	}
	reference := protocol.PluginReference{Name: current.Summary.Name, Digest: current.Summary.Digest, SettingsRevision: current.Summary.SettingsRevision}
	if reference != scope.Package {
		return protocol.PluginInfo{}, false, fault(protocol.ErrorCodeRevisionConflict, "plugin package changed")
	}
	return *current, false, nil
}

func CheckPluginRequest(ctx context.Context, db *sql.Conn, request protocol.Request, info protocol.PluginInfo) error {
	return checkPluginRequest(ctx, db, request, info, false)
}

func checkPluginRequest(ctx context.Context, db *sql.Conn, request protocol.Request, info protocol.PluginInfo, dispatched bool) error {
	scope := request.Plugin
	if scope == nil {
		return nil
	}
	if scope.Turn != nil {
		discussion, err := IsRestrictedDiscussionTurn(ctx, db, *scope.Turn)
		if err != nil {
			return err
		}
		if discussion {
			return fault(protocol.ErrorCodePermissionDenied, "a discussion cannot invoke plugin or connection actions")
		}
	}
	if scope.Turn != nil && scope.Package == (protocol.PluginReference{}) {
		// Native module turn-scoped requests still enforce connection sharing,
		// claimed save approvals, and explicit SSH host-key trust checks.
		if _, allowed, err := PluginConnectionAction(ctx, db, request); err != nil || allowed {
			return err
		}
		if _, allowed, err := pluginExternalBrowserAction(ctx, db, request); err != nil || allowed {
			return err
		}
		return nil
	}
	if info.Summary.Compatibility.Kind != "compatible" || info.Extension == nil {
		return fault(protocol.ErrorCodeNotConfigured, "plugin is incompatible")
	}
	if intrinsic, err := checkPluginConnectorRequest(ctx, db, request); err != nil {
		return err
	} else if intrinsic {
		if !info.Summary.Enabled || plugins.PackageReference(info) != scope.Package {
			return fault(protocol.ErrorCodePermissionDenied, "connector package is unavailable or changed")
		}
		return nil
	}
	action, allowed, err := PluginConnectionAction(ctx, db, request)
	if err != nil {
		return err
	}
	if !allowed {
		action, allowed, err = pluginExternalBrowserAction(ctx, db, request)
		if err != nil {
			return err
		}
	}
	if !allowed {
		action, allowed = pluginAction(request.Command.Kind)
	}
	if !allowed {
		return fault(protocol.ErrorCodePermissionDenied, "command is not exposed to plugin software actions")
	}
	declared := action == "" || slices.Contains(info.Extension.Actions, action)
	if request.Command.Kind == "list_plugin_models" {
		declared = declared || slices.Contains(info.Extension.Actions, protocol.PluginActionReadModels)
	}
	if !declared {
		return fault(protocol.ErrorCodePermissionDenied, "plugin does not declare this software action")
	}
	if scope.Surface.Kind == "permissions" {
		if err := checkPluginPermissionSurface(request, info, action); err != nil {
			return err
		}
	}
	settings := scope.Surface.Kind == "settings"
	if settings && info.Extension.SettingsPage == nil {
		return fault(protocol.ErrorCodePermissionDenied, "plugin has no settings contribution")
	}
	if !info.Summary.Enabled && !(settings && pluginSettingsAccess(request.Command.Kind)) {
		return fault(protocol.ErrorCodeNotConfigured, "plugin is disabled")
	}
	unexposed := fault(protocol.ErrorCodePermissionDenied, "command is not exposed to plugin software actions")
	switch request.Command.Kind {
	case "list_roles", "put_role", "remove_role":
		if scope.Turn == nil && !settings {
			return unexposed
		}
	case "set_session_roles":
		if scope.Turn == nil {
			return unexposed
		}
	case "read_project_catalog", "stop_dispatch_turn":
		// The catalog and a job's turn belong to the whole Node, so a scope
		// captured for one worktree, session or turn does not reach them.
		if scope.Worktree != nil || scope.Session != nil || scope.Turn != nil {
			return unexposed
		}
	case "list_worktrees", "register_worktree", "create_worktree", "create_managed_worktree", "remove_worktree":
		if err := checkPluginWorktreeManagement(ctx, db, request); err != nil {
			return err
		}
	case "read_activity", "read_activity_catalog":
		if scope.Worktree != nil || scope.Session != nil || scope.Turn != nil || scope.Invocation != nil {
			return fault(protocol.ErrorCodePermissionDenied, "activity requires a Node-wide plugin scope")
		}
	case "read_usage":
		if scope.Turn != nil || scope.Invocation != nil || scope.Surface.Kind != "workspace" && !settings {
			return fault(protocol.ErrorCodePermissionDenied, "usage requires a controller plugin scope")
		}
	case "read_code_index_settings", "save_code_index_settings", "read_search_settings", "save_search_settings", "test_search_driver":
		if !scope.ControllerSettings() {
			return fault(protocol.ErrorCodePermissionDenied, "settings require a Node-wide controller settings scope")
		}
	case "read_media_settings", "list_media_models", "save_media_settings", "save_plugin_settings":
		if !settings {
			return fault(protocol.ErrorCodePermissionDenied, "command requires a plugin settings surface")
		}
	case "read_plugin_connection":
		if err := CheckPluginConnectionRequest(request, info); err != nil {
			return err
		}
	case "list_associated_sessions":
		if scope.Turn != nil || scope.Session != nil {
			return fault(protocol.ErrorCodePermissionDenied, "command is not exposed to plugin software actions")
		}
		association := request.Command.Data.(*protocol.CommandListAssociatedSessionsPayload).Association
		if err := validateSessionAssociation(association); err != nil {
			return err
		}
		if association.Namespace != scope.Package.Name {
			return fault(protocol.ErrorCodePermissionDenied, "session association belongs to another package")
		}
	case "start_session":
		if err := checkPluginSessionStart(ctx, db, request, dispatched); err != nil {
			return err
		}
	case "set_session_config":
		input, err := providerPayload[protocol.CommandSetSessionConfigPayload](request.Command)
		if err != nil {
			return err
		}
		session, err := ReadSession(ctx, db, input.Session)
		if err != nil {
			return err
		}
		if err := checkPluginSessionOptions(ctx, db, &session.Config, input.Config, scope.Package); err != nil {
			return err
		}
	}
	if action == protocol.PluginActionReadTerminals || action == protocol.PluginActionControlTerminals {
		if err := checkPluginTerminalRequest(ctx, db, request); err != nil {
			return err
		}
	}
	if !IsNativeStorageReference(scope.Package) && (scope.Turn != nil && (request.Command.Kind == "write_plugin_value" || request.Command.Kind == "write_indexed_plugin_value" || request.Command.Kind == "remove_plugin_value") || request.Command.Kind == "write_plugin_conversation_value" || request.Command.Kind == "remove_plugin_conversation_value") {
		current, err := ReadPlugin(ctx, db, scope.Package.Name)
		if err != nil {
			return err
		}
		if current == nil || !current.Summary.Enabled {
			return fault(protocol.ErrorCodeNotConfigured, "plugin is disabled")
		}
	}
	if err := CheckPluginPlanAction(ctx, db, request, action); err != nil {
		return err
	}
	var target struct {
		Package  *protocol.PluginReference `json:"package"`
		Worktree *protocol.WorktreeID      `json:"worktree"`
		Session  *protocol.SessionID       `json:"session"`
		Turn     *protocol.TurnID          `json:"turn"`
	}
	body, err := json.Marshal(request.Command.Data)
	if err != nil {
		return err
	}
	if len(body) > 0 && body[0] == '{' {
		if err := json.Unmarshal(body, &target); err != nil {
			return err
		}
	}
	// A command addressed by turn names no session, so its turn is confined
	// to the captured session, or to the captured turn for tool output.
	switch request.Command.Kind {
	case "read_tool_output":
		if target.Turn == nil || scope.Turn == nil || *scope.Turn != *target.Turn {
			return fault(protocol.ErrorCodePermissionDenied, "tool output read is outside the captured turn")
		}
	case "run_command", "stop_turn", "start_queued_turn", "edit_queued_turn", "remove_queued_turn", "withdraw_guidance", "send_queued_turn", "read_queued_turn":
		if scope.Session == nil {
			return fault(protocol.ErrorCodePermissionDenied, "plugin has no session scope")
		}
		if target.Turn == nil {
			return invalid("plugin command names no turn")
		}
		if request.Command.Kind == "run_command" && scope.Turn != nil && *scope.Turn != *target.Turn {
			return fault(protocol.ErrorCodePermissionDenied, "command is outside the captured turn")
		}
		run, err := visibleAgentRun(ctx, db, *scope.Session, *target.Turn)
		if err != nil {
			return err
		}
		if run.Origin != nil {
			return fault(protocol.ErrorCodePermissionDenied, "plugin turn belongs to another session")
		}
	}
	switch request.Command.Kind {
	case "start_session":
		// The draft's worktree was confined by checkPluginSessionStart: a
		// Node-wide scope may name any worktree for the session it creates.
		target.Worktree = nil
	case "publish_notification":
		// A notification opens its session, so it names the caller's own.
		var input struct {
			Content struct {
				Session *protocol.SessionID `json:"session"`
			} `json:"content"`
		}
		if err := json.Unmarshal(body, &input); err != nil {
			return err
		}
		target.Session = input.Content.Session
	case "dispatch":
		// A saved handler later runs in its callback scope, which therefore
		// stays inside the scope that saves it.
		var input protocol.CommandDispatchPayload
		if err := json.Unmarshal(body, &input); err != nil {
			return err
		}
		if err := checkPluginDispatchTargets(ctx, db, *scope, input.Action); err != nil {
			return err
		}
		if input.Action.Kind == "save_handler" {
			handler, valid := dispatchValue[protocol.DispatchHandler](input.Action.Data)
			if !valid {
				return invalid("invalid dispatch handler")
			}
			target.Worktree, target.Session = handler.Callback.Scope.Worktree, handler.Callback.Scope.Session
			// Omitting a captured bound would give the later callback broader
			// authority, even though the target checks below accept nil fields.
			if scope.Worktree != nil && !reflect.DeepEqual(target.Worktree, scope.Worktree) ||
				scope.Session != nil && !reflect.DeepEqual(target.Session, scope.Session) {
				return fault(protocol.ErrorCodePermissionDenied, "plugin action is outside the captured resource scope")
			}
			if handler.Callback.Command != nil && handler.Callback.Command.Kind == "start_session" && handler.Callback.Scope.Session != nil {
				if err := checkPluginScheduledStart(ctx, db, *scope, handler.Callback); err != nil {
					return err
				}
			}
		}
	}
	if target.Worktree != nil && !reflect.DeepEqual(target.Worktree, scope.Worktree) {
		sibling, err := pluginProjectWorktree(ctx, db, *scope, request.Command.Kind, *target.Worktree)
		if err != nil {
			return err
		}
		if sibling {
			target.Worktree = nil
		}
	}
	if target.Package != nil && *target.Package != scope.Package || target.Worktree != nil && !reflect.DeepEqual(target.Worktree, scope.Worktree) {
		return fault(protocol.ErrorCodePermissionDenied, "plugin action is outside the captured resource scope")
	}
	if target.Session != nil && !reflect.DeepEqual(target.Session, scope.Session) {
		owned, err := pluginOwnsSession(ctx, db, *scope, *target.Session)
		if err != nil {
			return err
		}
		if !owned {
			return fault(protocol.ErrorCodePermissionDenied, "plugin action is outside the captured resource scope")
		}
	}
	if scope.Session != nil && !pluginSessionIndependent(request.Command) && !(dispatched && request.Command.Kind == "start_session") {
		session, err := ReadSession(ctx, db, *scope.Session)
		if err != nil {
			return err
		}
		if scope.Worktree == nil || session.Worktree != *scope.Worktree {
			return fault(protocol.ErrorCodePermissionDenied, "plugin session belongs to another worktree")
		}
		if scope.Turn == nil && session.Delegation != nil &&
			(action == protocol.PluginActionWriteFiles || action == protocol.PluginActionWriteGit || action == protocol.PluginActionWriteWorktrees) {
			return fault(protocol.ErrorCodePermissionDenied, "child conversation is read-only")
		}
	}
	if request.Command.Kind == "read_plugin_conversation_value" || request.Command.Kind == "write_plugin_conversation_value" || request.Command.Kind == "remove_plugin_conversation_value" {
		required := protocol.PluginActionReadConversation
		if request.Command.Kind != "read_plugin_conversation_value" {
			required = protocol.PluginActionControlConversation
		}
		if scope.Session == nil || !slices.Contains(info.Extension.Actions, required) {
			return fault(protocol.ErrorCodePermissionDenied, "plugin conversation storage is outside its declared actions")
		}
	}
	return nil
}

// checkPluginPermissionSurface confines the permissions surface to what a
// permission contribution names: its check and request callbacks, and inside
// them the software actions the contribution lists.
func checkPluginPermissionSurface(request protocol.Request, info protocol.PluginInfo, action protocol.PluginAction) error {
	scope, entries := request.Plugin, info.Extension.Permissions
	if !info.Summary.Enabled || len(entries) == 0 || scope.Turn != nil || scope.Worktree != nil || scope.Session != nil {
		return fault(protocol.ErrorCodePermissionDenied, "permission contribution is unavailable")
	}
	named := func(handler func(protocol.PermissionsContribution) *string, name string) bool {
		return slices.ContainsFunc(entries, func(entry protocol.PermissionsContribution) bool {
			declared := handler(entry)
			return declared != nil && *declared == name
		})
	}
	allowed := false
	switch request.Command.Kind {
	case "read_plugin_callback":
		input, err := providerPayload[protocol.CommandReadPluginCallbackPayload](request.Command)
		if err != nil {
			return err
		}
		allowed = named(func(entry protocol.PermissionsContribution) *string { return entry.Check }, input.Handler)
	case "call_plugin":
		input, err := providerPayload[protocol.CommandCallPluginPayload](request.Command)
		if err != nil {
			return err
		}
		allowed = named(func(entry protocol.PermissionsContribution) *string { return entry.Request }, input.Handler)
	default:
		allowed = action != "" && slices.ContainsFunc(entries, func(entry protocol.PermissionsContribution) bool {
			return slices.Contains(entry.Actions, action)
		})
	}
	if !allowed {
		return fault(protocol.ErrorCodePermissionDenied, "command is not declared by a permission contribution")
	}
	return nil
}

// pluginSourceWorktree reads the captured checkout with the registered
// worktrees a repository command may name beside it.
func pluginSourceWorktree(ctx context.Context, db *sql.Conn, scope protocol.PluginContext) (protocol.Worktree, []protocol.Worktree, error) {
	if scope.Worktree == nil {
		return protocol.Worktree{}, nil, fault(protocol.ErrorCodePermissionDenied, "repository action requires a worktree")
	}
	entries, err := ReadWorktrees(ctx, db)
	if err != nil {
		return protocol.Worktree{}, nil, err
	}
	for _, entry := range entries {
		if entry.ID == *scope.Worktree {
			return entry, entries, nil
		}
	}
	return protocol.Worktree{}, nil, fault(protocol.ErrorCodeNotFound, "captured worktree is unavailable")
}

// pluginProjectWorktree reports whether a command may name a worktree beside
// the captured one: a turn reads Git anywhere in its project, and worktree
// management removes any worktree of that project.
func pluginProjectWorktree(ctx context.Context, db *sql.Conn, scope protocol.PluginContext, kind string, target protocol.WorktreeID) (bool, error) {
	switch kind {
	case "inspect_git", "read_git_head", "read_git_log", "read_git_show", "read_git_blame", "list_git_changes", "read_git_change", "read_git_context", "read_git_diff":
		if scope.Turn == nil || scope.Worktree == nil {
			return false, nil
		}
	case "remove_worktree":
	default:
		return false, nil
	}
	source, entries, err := pluginSourceWorktree(ctx, db, scope)
	if err != nil {
		return false, err
	}
	return source.Project != nil && slices.ContainsFunc(entries, func(entry protocol.Worktree) bool {
		return entry.ID == target && entry.Project != nil && *entry.Project == *source.Project
	}), nil
}

// checkPluginWorktreeManagement keeps worktree management inside the project
// of the captured checkout.
func checkPluginWorktreeManagement(ctx context.Context, db *sql.Conn, request protocol.Request) error {
	source, _, err := pluginSourceWorktree(ctx, db, *request.Plugin)
	if err != nil {
		return err
	}
	if source.Project == nil {
		return fault(protocol.ErrorCodePermissionDenied, "worktree management requires a project")
	}
	var input struct {
		Project *protocol.ProjectID  `json:"project"`
		Source  *protocol.WorktreeID `json:"source"`
	}
	if err := decodeProviderData(request.Command.Data, &input); err != nil {
		return err
	}
	if input.Project != nil && *input.Project != *source.Project || input.Source != nil && *input.Source != source.ID {
		return fault(protocol.ErrorCodePermissionDenied, "worktree action is outside the captured project")
	}
	return nil
}

func pluginAction(kind string) (protocol.PluginAction, bool) {
	switch kind {
	case "call_plugin", "call_host_handler", "read_plugin_callback", "cancel_plugin_call", "read_plugin_settings", "read_plugin_connection", "plugin_transaction":
		return "", true
	case "save_plugin_settings":
		return "", true
	case "read_plugin_value", "list_plugin_keys", "search_plugin_values", "read_plugin_conversation_value":
		return protocol.PluginActionReadStorage, true
	case "write_plugin_value", "write_indexed_plugin_value", "remove_plugin_value", "write_plugin_conversation_value", "remove_plugin_conversation_value":
		return protocol.PluginActionWriteStorage, true
	case "dispatch", "stop_dispatch_turn", "deliver_reminder":
		return protocol.PluginActionDispatch, true
	case "publish_notification":
		return protocol.PluginActionNotify, true
	case "request_plugin_http", "request_provider_http", "execute_provider_http":
		return protocol.PluginActionHttp, true
	case "run_plugin_program":
		return protocol.PluginActionRunPrograms, true
	case "list_plugin_models", "generate_plugin_text":
		return protocol.PluginActionGenerateText, true
	case "resolve_plugin_model":
		return protocol.PluginActionReadModels, true
	case "search_models", "read_model_versions", "resolve_model", "refresh_local_model", "read_local_models":
		return protocol.PluginActionReadModels, true
	case "decide":
		return protocol.PluginActionRunDecisions, true
	case "register_local_model", "install_local_model", "delete_local_model":
		return protocol.PluginActionInstallModels, true
	case "read_installations", "dismiss_installation":
		return protocol.PluginActionInstallModels, true
	case "read_activity", "read_activity_catalog":
		return protocol.PluginActionReadActivity, true
	case "read_usage":
		return protocol.PluginActionReadUsage, true
	case "list_roles":
		return protocol.PluginActionReadRoles, true
	case protocol.CallPackageSource:
		return protocol.PluginActionWorkSources, true
	case "list_teams":
		return protocol.PluginActionReadTeams, true
	case "put_role", "remove_role", "set_session_roles":
		return protocol.PluginActionWriteRoles, true
	case "read_project_catalog":
		return protocol.PluginActionReadProjects, true
	case "read_worktree_catalog", "list_worktrees":
		return protocol.PluginActionReadWorktrees, true
	case "register_worktree", "create_worktree", "create_managed_worktree", "remove_worktree":
		return protocol.PluginActionWriteWorktrees, true
	case "list_directory", "read_file", "read_file_lines", "read_image", "read_notebook", "find_files", "download_file", "search_files", "read_office":
		return protocol.PluginActionReadFiles, true
	case "upload_file", "write_file", "edit_file", "edit_notebook", "delete_file", "move_file", "apply_changes", "finish_file_upload", "create_directory", "rename_entry", "copy_entry", "copy_entry_to", "move_entry_to", "trash_entry", "trash_file":
		return protocol.PluginActionWriteFiles, true
	case "inspect_git", "read_git_head", "read_git_log", "read_git_show", "read_git_blame", "list_git_changes", "read_git_change", "read_git_context", "read_git_diff", "list_git_branches", "resolve_git_revision", "read_git_commit", "read_git_stash", "read_git_output", "list_git_remote_tags":
		return protocol.PluginActionReadGit, true
	case "update_git_index", "create_git_commit", "create_git_branch", "rename_git_branch", "delete_git_branch", "switch_git_branch", "merge_git_branch", "run_git_action":
		return protocol.PluginActionWriteGit, true
	case "list_commands", "read_command", "read_command_page", "read_tool_output":
		return protocol.PluginActionReadCommands, true
	case "run_command", "stop_commands", "stop_command", "write_command":
		return protocol.PluginActionControlCommands, true
	case "read_session", "read_conversation", "read_conversation_runs", "read_conversation_run", "read_turn_capture", "read_turn", "read_tool_detail", "search_conversation", "list_conversation_assets", "list_associated_sessions", "read_queued_turn":
		return protocol.PluginActionReadConversation, true
	case "queue_turn", "submit_turn", "continue_turn", "set_session_config", "set_session_team", "set_session_member_model", "set_queue_paused", "move_queued_turn", "stop_turn", "start_queued_turn", "edit_queued_turn", "remove_queued_turn", "withdraw_guidance", "send_queued_turn":
		return protocol.PluginActionControlConversation, true
	case "start_session":
		return protocol.PluginActionStartSessions, true
	case "fetch_web", "cancel_web_fetch", "search_web", "cancel_web_search":
		return protocol.PluginActionReadWeb, true
	case "search_code", "outline_code", "graph_code", "cancel_code_index_query":
		return protocol.PluginActionReadCodeIndex, true
	case "query_knowledge", "read_knowledge_citation", "list_knowledge_collections":
		return protocol.PluginActionReadKnowledge, true
	case "create_knowledge_collection", "update_knowledge_collection", "delete_knowledge_collection", "rebuild_knowledge_collection", "pause_knowledge_collection":
		return protocol.PluginActionWriteKnowledge, true
	case "read_search_settings":
		return protocol.PluginActionReadSearchSettings, true
	case "save_search_settings", "test_search_driver":
		return protocol.PluginActionSaveSearchSettings, true
	case "read_code_index_settings":
		return protocol.PluginActionReadCodeIndexSettings, true
	case "save_code_index_settings":
		return protocol.PluginActionSaveCodeIndexSettings, true
	case "read_media_settings", "list_media_models":
		return protocol.PluginActionReadMediaSettings, true
	case "save_media_settings":
		return protocol.PluginActionSaveMediaSettings, true
	case "read_computer_permissions":
		return protocol.PluginActionReadComputer, true
	case "request_computer_permission":
		return protocol.PluginActionControlComputer, true
	case "list_terminals", "list_terminal_tools", "inspect_terminal":
		return protocol.PluginActionReadTerminals, true
	case "create_terminal", "open_tool_terminal", "open_terminal", "close_terminal", "claim_terminal", "input_terminal", "resize_terminal", "set_terminal_appearance":
		return protocol.PluginActionControlTerminals, true
	case "read_artifact", "list_artifacts", "list_artifact_revisions":
		return protocol.PluginActionReadArtifacts, true
	case "write_artifact":
		return protocol.PluginActionWriteArtifacts, true
	default:
		return "", false
	}
}

func pluginSettingsAccess(kind string) bool {
	switch kind {
	case "list_roles", "list_teams", "list_associated_sessions", "read_project_catalog", "put_role", "remove_role",
		"list_plugin_models", "search_models", "read_model_versions", "resolve_model", "refresh_local_model", "read_local_models",
		"decide", "register_local_model", "install_local_model", "read_installations", "dismiss_installation",
		"read_plugin_settings", "read_plugin_value", "list_plugin_keys", "search_plugin_values", "write_plugin_value",
		"write_indexed_plugin_value", "remove_plugin_value", "plugin_transaction", "save_plugin_settings",
		"read_code_index_settings", "save_code_index_settings", "read_search_settings", "save_search_settings", "test_search_driver",
		"read_media_settings", "list_media_models", "save_media_settings", "read_computer_permissions", "request_computer_permission":
		return true
	}
	return false
}

// checkPluginConnectorRequest reports whether the command is a connector
// command every package may use without a declared action: its own public
// connection state and its own browser login. The lists are filtered to the
// calling package where they are answered; connection management stays with
// the controller.
func checkPluginConnectorRequest(ctx context.Context, db *sql.Conn, request protocol.Request) (bool, error) {
	scope := request.Plugin
	denied := func() error {
		return fault(protocol.ErrorCodePermissionDenied, "connector belongs to another package or surface")
	}
	switch request.Command.Kind {
	case "list_connector_types", "list_connections":
		return true, nil
	// The login owner binds input and cancellation to its original caller.
	case "submit_connector_input", "cancel_connector_login":
		return true, nil
	case "start_connector_login":
		input, err := providerPayload[protocol.CommandStartConnectorLoginPayload](request.Command)
		if err != nil {
			return false, err
		}
		if input.Package != scope.Package || scope.Turn != nil || scope.Invocation != nil || input.Input.Registration || len(input.Input.Secrets) != 0 ||
			input.Method != protocol.PluginConnectorKindOauth2 && input.Method != protocol.PluginConnectorKindMcpOauth {
			return false, denied()
		}
		if _, _, err := ConnectorDeclaration(ctx, db, input.Package, input.Connector); err != nil {
			return false, err
		}
		if input.Connection != nil {
			record, err := ReadConnectorRecord(ctx, db, *input.Connection)
			if err != nil {
				return false, err
			}
			if record.Plugin != input.Package.Name || record.Connector != input.Connector {
				return false, denied()
			}
		}
		return true, nil
	case "inspect_connector_cli", "update_connection", "set_connection_enabled", "disconnect_connection", "remove_connection", "confirm_connector_consent", "probe_connection":
		return false, denied()
	}
	return false, nil
}

// checkPluginSessionStart confines new sessions to the package's resources.
// Ordinary turn/session surfaces cannot create another conversation. A verified
// dispatch callback retains its source session and may create a fresh one within
// that source's resource and permission bounds.
func checkPluginSessionStart(ctx context.Context, db *sql.Conn, request protocol.Request, dispatched bool) error {
	scope := request.Plugin
	if scope.Turn != nil || scope.Session != nil && !dispatched {
		return fault(protocol.ErrorCodePermissionDenied, "command is not exposed to plugin software actions")
	}
	draft, err := providerPayload[protocol.ConversationStart](request.Command)
	if err != nil {
		return err
	}
	return checkPluginSessionDraft(ctx, db, *scope, draft, dispatched)
}

func checkPluginScheduledStart(ctx context.Context, db *sql.Conn, scope protocol.PluginContext, callback protocol.DispatchCallback) error {
	// The fixed draft carries the saved permission ceiling. Event bindings
	// may supply content, but cannot replace the authority checked at save.
	for target := range callback.Bindings {
		for _, field := range []string{"/data/config", "/data/project", "/data/worktree"} {
			if target == field || strings.HasPrefix(target, field+"/") || strings.HasPrefix(field, target+"/") {
				return fault(protocol.ErrorCodePermissionDenied, "scheduled session bindings cannot change captured authority")
			}
		}
	}
	draft, err := providerPayload[protocol.ConversationStart](*callback.Command)
	if err != nil {
		return err
	}
	if draft.Config == nil {
		return fault(protocol.ErrorCodePermissionDenied, "scheduled session requires an explicit configuration")
	}
	return checkPluginSessionDraft(ctx, db, scope, draft, false)
}

func checkPluginSessionDraft(ctx context.Context, db *sql.Conn, scope protocol.PluginContext, draft protocol.ConversationStart, dispatched bool) error {
	if draft.Association != nil {
		if err := bindDirectoryDraft(ctx, db, &draft); err != nil {
			return err
		}
		if draft.Association.IsGroupChat() || draft.Project == nil && draft.Association.IsSailryBotDiscussionFor(draft.Silent) {
			return fault(protocol.ErrorCodePermissionDenied, "discussion associations require a native controller")
		}
		if err := validateSessionAssociation(*draft.Association); err != nil {
			return err
		}
		if draft.Association.Namespace != scope.Package.Name {
			return fault(protocol.ErrorCodePermissionDenied, "session association belongs to another package")
		}
	}
	// A verified callback uses its immutable, validated draft even if the
	// originating conversation was later reconfigured or removed.
	unassigned := dispatched && scope.Session != nil && draft.Project == nil && draft.Worktree == nil
	var previous *protocol.SessionConfig
	if scope.Session != nil && !dispatched {
		source, err := ReadSession(ctx, db, *scope.Session)
		if err != nil {
			return err
		}
		ceiling := source.Config
		if scope.Turn != nil {
			capture, err := readTurnCapture(ctx, db, *scope.Turn)
			if err != nil {
				return err
			}
			ceiling = capture.Config
		}
		previous = &ceiling
		if draft.Config == nil || !withinSessionPermissions(ceiling, *draft.Config) {
			return fault(protocol.ErrorCodePermissionDenied, "scheduled session exceeds source permissions")
		}
		if !sameProject(source.Project, draft.Project) {
			return fault(protocol.ErrorCodePermissionDenied, "session creation is outside the captured project")
		}
		unassigned = source.Project == nil && source.Config.Assistant == nil && source.Config.Resource == nil && draft.Worktree == nil
	}
	if draft.Config != nil && !dispatched {
		if err := checkPluginSessionOptions(ctx, db, previous, *draft.Config, scope.Package); err != nil {
			return err
		}
	}
	if scope.Worktree != nil && !unassigned && (draft.Worktree == nil || *draft.Worktree != *scope.Worktree) {
		return fault(protocol.ErrorCodePermissionDenied, "session creation is outside the captured worktree")
	}
	if draft.Config != nil && (draft.Config.Assistant != nil || draft.Config.Resource != nil) {
		return fault(protocol.ErrorCodePermissionDenied, "session creation requires a project or unassigned scope")
	}
	return nil
}

// checkPluginSessionOptions lets a package change only its own conversation
// options, to values its current declaration accepts.
func checkPluginSessionOptions(ctx context.Context, db *sql.Conn, previous *protocol.SessionConfig, config protocol.SessionConfig, caller protocol.PluginReference) error {
	names := map[string]bool{}
	for name := range config.Options {
		names[name] = true
	}
	if previous != nil {
		for name := range previous.Options {
			names[name] = true
		}
	}
	for name := range names {
		var before map[string]json.RawMessage
		if previous != nil {
			before = previous.Options[name]
		}
		after := config.Options[name]
		if pluginOptionsEqual(before, after) {
			continue
		}
		if caller.Name != name {
			return fault(protocol.ErrorCodePermissionDenied, "conversation options belong to another package")
		}
		info, err := ReadPlugin(ctx, db, name)
		if err != nil {
			return err
		}
		if info == nil {
			return fault(protocol.ErrorCodeNotConfigured, "conversation option package is unavailable")
		}
		if plugins.PackageReference(*info) != caller {
			return fault(protocol.ErrorCodeRevisionConflict, "conversation option package changed")
		}
		if info.Extension == nil || info.Extension.ConversationOptions == nil {
			return invalid("package has no conversation options")
		}
		schema, err := plugins.OptionSchema(*info.Extension.ConversationOptions)
		if err != nil {
			return err
		}
		for _, values := range []map[string]json.RawMessage{before, after} {
			for key := range values {
				if _, declared := schema.Properties[key]; !declared && !bytes.Equal(before[key], after[key]) {
					return invalid("conversation option was not declared")
				}
			}
		}
		if _, err := plugins.CapturedOptions(*info, config); err != nil {
			return err
		}
	}
	return nil
}

func pluginOptionsEqual(before, after map[string]json.RawMessage) bool {
	if len(before) != len(after) {
		return false
	}
	for key, value := range before {
		other, exists := after[key]
		if !exists || !bytes.Equal(value, other) {
			return false
		}
	}
	return true
}

// pluginOwnsSession reports whether a scope without a turn or session may
// address the session: only one it associated with itself at creation.
func pluginOwnsSession(ctx context.Context, db *sql.Conn, scope protocol.PluginContext, id protocol.SessionID) (bool, error) {
	if scope.Turn != nil || scope.Session != nil {
		return false, nil
	}
	session, err := ReadSession(ctx, db, id)
	if err != nil {
		var missing *protocol.Fault
		if errors.As(err, &missing) && missing.Code == protocol.ErrorCodeNotFound {
			return false, nil
		}
		return false, err
	}
	return session.Delegation == nil && (scope.Worktree == nil || *scope.Worktree == session.Worktree) &&
		session.Association != nil && session.Association.Namespace == scope.Package.Name, nil
}
