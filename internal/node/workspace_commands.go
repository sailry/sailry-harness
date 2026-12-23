package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/node/agent/prompt"
	"github.com/sailry/sailry-harness/internal/node/files"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type workspaceCompletion struct {
	external       bool
	commit         func(context.Context, *sql.Conn, protocol.Output) (protocol.Output, []protocol.Event, error)
	release        func()
	after          func()
	commandControl *process.ControlTarget
	fileScope      externalFileScope
	turn           *protocol.TurnID
	// timedOut marks a foreground command that reached its timeout.
	timedOut bool
}

func (effect *workspaceCompletion) close() {
	if effect.after != nil {
		effect.after()
	}
	if effect.release != nil {
		effect.release()
	}
}

func (node *Node) handlesWorkspaceCommand(kind string) bool {
	return workspaceCommand(kind) || node.workspace.Commands[kind].Run != nil
}

func workspaceCommand(kind string) bool {
	if terminalCommand(kind) {
		return true
	}
	if networkCommand(kind) {
		return true
	}
	if files.SupportsRead(kind) || files.SupportsMutation(kind) || store.SupportsFilesCommand(kind) {
		return true
	}
	switch kind {
	case "read_project_catalog", "read_worktree_catalog":
		return true
	case "fetch_web", "cancel_web_fetch", "search_web", "cancel_web_search", "test_search_driver", "read_search_settings", "save_search_settings", "write_artifact", "upload_file", "upload_attachment", "download_file", "download_attachment", "download_image", "finish_file_upload", "cancel_file_transfer", "restore_file_checkpoint", "apply_turn_hunk", "read_personal_instructions", "save_personal_instructions", "read_hooks", "save_hooks", "read_sandbox_settings", "save_sandbox_settings", "run_command", "list_commands", "read_command", "read_command_page", "write_command", "stop_command", "stop_commands":
		return true
	}
	return false
}
func fileTextMutation(kind string) bool {
	switch kind {
	case "write_file", "edit_file", "edit_notebook", "delete_file", "move_file", "apply_changes":
		return true
	}
	return false
}
func (node *Node) workspaceRoot(ctx context.Context, id protocol.WorktreeID, internal bool) (string, error) {
	var root string
	owned := false
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		root, err = store.ReadWorkspaceRoot(ctx, db, id, internal)
		if err != nil {
			return err
		}
		profile := node.profile.Ownership.Path
		user, err := store.CurrentUser(ctx, db)
		if err != nil {
			return err
		}
		if !user.Local && strings.HasPrefix(root, filepath.Join(profile, "users", user.ID.String())+string(filepath.Separator)) {
			profile = filepath.Join(profile, "users", user.ID.String())
		}
		if session, err := protocol.ParseSessionID(filepath.Base(root)); err == nil && root == core.SessionWorkspace(profile, session) {
			return db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sessions WHERE id=?1 AND worktree=?2 AND project IS NULL)", session.String(), id.String()).Scan(&owned)
		}
		if owner := filepath.Dir(filepath.Dir(root)); (owner == filepath.Join(profile, "assistants") ||
			filepath.Dir(owner) == filepath.Join(profile, "connections")) && core.ManagedWorkspace(root, profile) {
			// Every conversation of one plugin assistant or saved connection shares this scratch root.
			return db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sessions WHERE worktree=?1 AND project IS NULL)", id.String()).Scan(&owned)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if !owned {
		return node.boundedProjectPath(root)
	}
	profile, err := core.OpenFiles(node.profile.Ownership.Path, core.ManualFiles)
	if err != nil {
		return "", err
	}
	defer profile.Close()
	relative, err := filepath.Rel(node.profile.Ownership.Path, root)
	if err != nil {
		return "", err
	}
	if err = profile.CreatePrivateDirectories(filepath.ToSlash(filepath.Dir(relative))); err != nil {
		return "", err
	}
	// The managed root itself needs an explicit private ACL on Windows;
	// inheriting its private parent's access still fails profile validation.
	if err = core.PrivateDirectory(root); err != nil {
		return "", err
	}
	return root, nil
}
func (node *Node) workspaceRoots(ctx context.Context, command protocol.Command, internal bool) (source, root string, err error) {
	if command.UsesDraftAttachment() {
		return
	}
	if id, ok := commandWorktree(command); ok {
		root, err = node.workspaceRoot(ctx, id, internal)
		if err != nil {
			return
		}
		source = root
	}
	var id protocol.WorktreeID
	switch input := command.Data.(type) {
	case *protocol.CommandCopyEntryToPayload:
		id = input.Source
	case *protocol.CommandMoveEntryToPayload:
		id = input.Source
	case *protocol.ConversationCheckpointHunkSelection:
		id = input.Worktree
	}
	if id != (protocol.WorktreeID{}) {
		source, err = node.workspaceRoot(ctx, id, internal)
		if root == "" {
			root = source
		}
	}
	return
}

// dispatchWorkspace records durable admission before starting any resource IO.
// Its worker owns Node lifetime; losing the controller never repeats an effect.
func (node *Node) dispatchWorkspace(ctx context.Context, caller protocol.NodeID, request protocol.Request, body []byte) (link.Admission, error) {
	if err := node.checkCommandModule(request.Command); err != nil {
		return link.Admission{}, err
	}
	// The admission is Node work, so Stop waits for it, but the Node mutex is
	// not held across its write: a slow store write would otherwise stall
	// every request and subscription that begins meanwhile.
	if err := node.begin(); err != nil {
		return link.Admission{}, err
	}
	if err := ctx.Err(); err != nil {
		node.work.Done()
		return link.Admission{}, nodeFault(err)
	}
	completion := make(chan link.Response, 1)
	result := link.Admission{Receipt: protocol.Receipt{ID: request.ID, Durable: request.Command.Durable()}, Completion: completion}
	var previous *link.Response
	if result.Receipt.Durable {
		if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			var err error
			previous, err = admission.Admit(ctx, db, caller, request, body)
			return err
		}); err != nil {
			node.work.Done()
			return link.Admission{}, nodeFault(err)
		}
	}
	if previous != nil {
		completion <- *previous
		close(completion)
		node.work.Done()
		return result, nil
	}
	go func() {
		defer node.work.Done()
		defer close(completion)
		operationContext := ctx
		if result.Receipt.Durable {
			operationContext = node.commandContext(commandJob{user: userFromContext(ctx), scope: ctx})
		}
		effect := &workspaceCompletion{}
		output, effectErr := node.workspaceIO(operationContext, caller, request, nil, effect)
		if result.Receipt.Durable {
			output, effectErr = node.recordWorkspaceEffect(context.WithoutCancel(operationContext), caller, request, output, effectErr, effect)
		}
		// A completed command's effect is visible to its caller's next command.
		effect.close()
		completion <- response(output, effectErr)
	}()
	return result, nil
}

func (node *Node) workspaceIO(ctx context.Context, caller protocol.NodeID, request protocol.Request, prepared *files.Prepared, effect *workspaceCompletion) (protocol.Output, error) {
	var accessErr error
	ctx, accessErr = node.authorizeCommand(ctx, caller, request)
	if accessErr != nil {
		return protocol.Output{}, accessErr
	}
	command := request.Command
	workspaceHandler := node.workspace.Commands[command.Kind]
	if workspaceHandler.Run == nil && !workspaceCommand(command.Kind) {
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "workspace command is unavailable"}
	}
	draft := command.UsesDraftAttachment()
	var transferUser protocol.UserID
	if request.Plugin == nil {
		transferUser = userFromContext(ctx).ID
	}
	if terminalCommand(command.Kind) {
		if err := node.checkCommandModule(command); err != nil {
			return protocol.Output{}, err
		}
		handler := node.modules.CommandHandlerFor(command.Kind)
		if handler == nil {
			return protocol.Output{}, moduleUnavailable("terminal")
		}
		mod, _ := handler.(moduleapi.Module)
		output, events, err := handler.ExecuteCommand(ctx, node.moduleHostFor(mod), caller, request)
		if err != nil {
			return protocol.Output{}, err
		}
		if effect != nil {
			effect.external = true
			if len(events) > 0 {
				recorded := events
				effect.commit = func(_ context.Context, _ *sql.Conn, out protocol.Output) (protocol.Output, []protocol.Event, error) {
					return out, recorded, nil
				}
			}
		}
		return output, nil
	}
	if networkCommand(command.Kind) {
		return node.networkIO(ctx, command)
	}
	if command.Kind == "read_project_catalog" || command.Kind == "read_worktree_catalog" {
		return node.readWorkspaceCatalog(ctx, command)
	}
	access := core.FileAccessForRequest(request, request.Plugin != nil)
	registrations := node.locks.registrations.Load()
	resolveRoots := func() (string, string, error) {
		if workspaceHandler.ProjectRoot != nil {
			root, err := node.projectWorkspaceRoot(ctx, workspaceHandler.ProjectRoot(command))
			return root, root, err
		}
		return node.workspaceRoots(ctx, command, request.Plugin != nil)
	}
	source, root, err := resolveRoots()
	if err != nil {
		return protocol.Output{}, err
	}
	if request.Command.Durable() {
		switch {
		case workspaceHandler.Lock == moduleapi.WorkspaceLockLocal:
			// The service locks only the local part of the effect.
		case workspaceHandler.Lock == moduleapi.WorkspaceLockChange:
			effect.release = node.locks.change(source, root)
		case command.Kind == "run_command", command.Kind == "stop_command", command.Kind == "stop_commands", command.Kind == "write_command":
		case command.Kind == "save_search_settings":
			// One save at a time, to the end of its refresh (workspaceLocks).
			node.locks.settings.Lock()
			release := node.locks.effect()
			effect.release = func() { release(); node.locks.settings.Unlock() }
		case prepared != nil && prepared.Rejected == nil && fileTextMutation(command.Kind):
			fileRoot := root
			if effect.fileScope.root != "" {
				fileRoot = effect.fileScope.root
			}
			effect.release = node.locks.fileEffect(fileRoot, prepared)
		default:
			effect.release = node.locks.effect(source, root)
		}
		if effect.release != nil && node.locks.registrations.Load() != registrations {
			// A project or worktree was registered, moved or removed while
			// this effect waited; it must not run in a root that changed.
			current, target, err := resolveRoots()
			if err != nil {
				return protocol.Output{}, err
			}
			if current != source || target != root {
				return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "worktree changed while the operation waited; retry"}
			}
		}
	}
	if workspaceHandler.Run != nil {
		scope := moduleWorkspaceScope{node: node, ctx: ctx, caller: caller, request: request, root: root, effect: effect}
		return workspaceHandler.Run(ctx, scope, command)
	}
	if files.SupportsRead(command.Kind) {
		var capturedTurn *protocol.TurnID
		if effect != nil {
			capturedTurn = effect.turn
		}
		return node.inspectWorkspaceFiles(ctx, request, root, access, capturedTurn)
	}
	if files.SupportsMutation(command.Kind) {
		scope := effect.fileScope
		if scope.worktree != "" && resolvedPath(filepath.Clean(root)) != scope.worktree {
			return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "worktree changed while the operation waited; retry"}
		}
		if err := node.protectWorkspaceMutation(source, root, command, prepared, scope); err != nil {
			return protocol.Output{}, err
		}
		node.watches.changed(root, nil)
		defer node.watches.changed(root, nil)
		if source != root {
			node.watches.changed(source, nil)
			defer node.watches.changed(source, nil)
		}
		if fileTextMutation(command.Kind) {
			if prepared == nil {
				prepared, err = files.Prepare(ctx, root, command, access)
				if err != nil {
					return protocol.Output{}, err
				}
			}
			if scope.worktree != "" {
				output, err := files.Apply(ctx, scope.root, prepared)
				return scope.result(output), err
			}
			return files.Apply(ctx, root, prepared)
		}
		return files.MutateEntries(ctx, source, root, command, access)
	}
	var thumbnailEdge uint32
	switch input := command.Data.(type) {
	case *protocol.CommandDownloadFilePayload:
		thumbnailEdge = input.ThumbnailEdge
	case *protocol.CommandDownloadAttachmentPayload:
		thumbnailEdge = input.ThumbnailEdge
	case *protocol.CommandDownloadImagePayload:
		thumbnailEdge = input.ThumbnailEdge
	}
	if thumbnailEdge != 0 {
		var done func()
		ctx, done, err = node.transfers.BeginThumbnail(ctx, thumbnailEdge)
		if err != nil {
			return protocol.Output{}, err
		}
		defer done()
	}
	switch command.Kind {
	case "fetch_web", "cancel_web_fetch", "search_web", "cancel_web_search", "test_search_driver", "read_search_settings", "save_search_settings":
		return node.workspaceWebIO(ctx, caller, request, effect)
	case "upload_attachment":
		value, err := node.transfers.UploadAttachment(ctx, caller, transferUser, root, *command.Data.(*protocol.AttachmentSpec))
		if err == nil && !draft {
			err = node.recheckWorkspaceStream(ctx, value.Spec.Worktree, root, caller, value.Stream)
		}
		return protocol.Output{Kind: "attachment_upload", Data: value}, err
	case "upload_file":
		input := command.Data.(*protocol.FileUploadSpec)
		if err = node.protectEntry(root, input.Path); err != nil {
			return protocol.Output{}, err
		}
		value, err := node.transfers.UploadFile(ctx, caller, root, *input, access)
		if err == nil {
			err = node.recheckWorkspaceStream(ctx, value.Spec.Worktree, root, caller, value.Stream)
		}
		return protocol.Output{Kind: "file_upload", Data: value}, err
	case "download_file":
		input := command.Data.(*protocol.CommandDownloadFilePayload)
		var value protocol.FileDownload
		if thumbnailEdge != 0 {
			value, err = node.transfers.DownloadFileThumbnail(ctx, caller, root, input.Worktree, input.Path, access, thumbnailEdge)
		} else {
			value, err = node.transfers.DownloadFile(ctx, caller, root, input.Worktree, input.Path, access)
		}
		if err == nil {
			err = node.recheckWorkspaceStream(ctx, input.Worktree, root, caller, value.Stream)
		}
		return protocol.Output{Kind: "file_download", Data: value}, err
	case "download_attachment":
		input := command.Data.(*protocol.CommandDownloadAttachmentPayload)
		read := func() (attachment protocol.Attachment, err error) {
			err = node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
				var e error
				if draft {
					attachment, e = store.ReadDraftAttachment(ctx, db, caller, input.Attachment)
				} else {
					attachment, e = store.ReadAttachment(ctx, db, input.Worktree, input.Attachment)
				}
				return e
			})
			return
		}
		attachment, err := read()
		if err != nil {
			return protocol.Output{}, err
		}
		var value protocol.AttachmentDownload
		if thumbnailEdge == 0 {
			value, err = node.transfers.DownloadAttachment(ctx, caller, transferUser, root, attachment)
		} else {
			value, err = node.transfers.DownloadAttachmentThumbnail(ctx, caller, transferUser, root, attachment, thumbnailEdge)
			if err == nil {
				var current protocol.Attachment
				current, err = read()
				if err == nil && current != attachment {
					err = &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "attachment content changed"}
				}
				if err != nil {
					_ = node.transfers.Cancel(caller, transferUser, value.Stream)
				}
			}
		}
		if err == nil && !draft {
			err = node.recheckWorkspaceStream(ctx, input.Worktree, root, caller, value.Stream)
		}
		return protocol.Output{Kind: "attachment_download", Data: value}, err
	case "download_image":
		input := command.Data.(*protocol.CommandDownloadImagePayload)
		check := func(db *sql.Conn) error {
			return store.CheckCanonicalImage(ctx, db, input.Session, input.Image)
		}
		resolve := func(original bool) (string, []byte, error) {
			var data []byte
			read := check
			if original {
				read = func(db *sql.Conn) error {
					var err error
					data, err = store.ReadCanonicalImage(ctx, db, input.Session, input.Image)
					return err
				}
			}
			if err := node.profile.Store.Node.Read(ctx, read); err != nil {
				return "", nil, err
			}
			root, err := node.workspaceRoot(ctx, input.Image.Attachment.Spec.Worktree, false)
			return root, data, err
		}
		value, err := node.transfers.DownloadCanonicalImage(ctx, caller, input.Image.Attachment, thumbnailEdge, resolve)
		if err == nil {
			err = node.profile.Store.Node.Read(ctx, check)
			if err != nil {
				_ = node.transfers.Cancel(caller, protocol.UserID{}, value.Stream)
			}
		}
		return protocol.Output{Kind: "attachment_download", Data: value}, err
	case "finish_file_upload", "finish_attachment_upload":
		if command.Kind == "finish_file_upload" {
			if err = node.protectEntry(root, command.Data.(*protocol.CommandFinishFileUploadPayload).Path); err != nil {
				return protocol.Output{}, err
			}
			defer node.watches.changed(root, nil)
		} else {
			node.stored.publish(effect)
		}
		return node.transfers.Finish(ctx, caller, transferUser, root, command)
	case "cancel_file_transfer":
		id := command.Data.(*protocol.CommandCancelFileTransferPayload).Stream
		return protocol.Output{Kind: "file_transfer_cancelled", Data: protocol.OutputFileTransferCancelledPayload{Stream: id}}, node.transfers.Cancel(caller, transferUser, id)
	case "read_artifact":
		return node.readWorkspaceArtifact(ctx, request)
	case "write_artifact":
		return node.writeWorkspaceArtifact(ctx, request, effect)
	case "discard_attachment":
		input := command.Data.(*protocol.CommandDiscardAttachmentPayload)
		effect.commit = func(ctx context.Context, db *sql.Conn, out protocol.Output) (protocol.Output, []protocol.Event, error) {
			if draft {
				return out, nil, store.DiscardDraftAttachment(ctx, db, caller, input.Attachment)
			}
			return out, nil, store.DiscardAttachment(ctx, db, caller, input.Worktree, input.Attachment)
		}
		// The discarded file goes once the row is gone. The worktree lock this
		// command still holds orders nothing in the attachment store.
		effect.after = func() { node.collectAttachments(context.WithoutCancel(ctx)) }
		return protocol.Output{Kind: "attachment_discarded", Data: protocol.OutputAttachmentDiscardedPayload{Attachment: input.Attachment}}, nil
	case "restore_file_checkpoint":
		return node.restoreWorkspaceCheckpoint(ctx, request, root, effect)
	case "apply_turn_hunk":
		return node.applyWorkspaceHunk(ctx, request, root)
	case "read_personal_instructions":
		value, err := prompt.ReadPersonalInstructions(ctx, node.profile.Ownership.Path)
		return protocol.Output{Kind: "personal_instructions", Data: value}, err
	case "save_personal_instructions":
		value, err := prompt.SavePersonalInstructions(ctx, node.profile.Ownership.Path, *command.Data.(*protocol.CommandSavePersonalInstructionsPayload))
		effect.external = err == nil
		return protocol.Output{Kind: "personal_instructions", Data: value}, err
	case "read_hooks", "save_hooks", "read_sandbox_settings", "save_sandbox_settings":
		return node.workspaceSettings(ctx, command, effect)
	case "run_command", "list_commands", "read_command", "read_command_page", "write_command", "stop_command", "stop_commands":
		return node.workspaceProcess(ctx, caller, request, effect)
	default:
		var out protocol.Output
		err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			out, err = store.ReadFilesCommand(ctx, db, caller, request)
			return err
		})
		return out, err
	}
}
func (node *Node) recheckWorkspaceStream(ctx context.Context, id protocol.WorktreeID, root string, caller protocol.NodeID, stream protocol.StreamID) error {
	current, err := node.workspaceRoot(ctx, id, false)
	if err != nil || current != root {
		_ = node.transfers.Cancel(caller, protocol.UserID{}, stream)
		return unavailable()
	}
	return nil
}
func withinWorkspace(path, root string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && (relative == "." || relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}

type entryTarget struct{ root, path string }

func (node *Node) protectEntry(root, path string) error {
	return node.protectEntries([]entryTarget{{root, path}})
}

// protectEntries refuses targets that contain a registered worktree or Node
// storage. A target inside the profile is allowed only in the managed
// workspace of a conversation without a project. The registrations are read
// once for every target: this runs before and again during each file change.
func (node *Node) protectEntries(targets []entryTarget) error {
	if len(targets) == 0 {
		return nil
	}
	profile := node.profile.Ownership.Path
	var trees []protocol.Worktree
	managed := map[string]bool{}
	err := node.profile.Store.Node.Read(node.ctx, func(db *sql.Conn) error {
		var err error
		trees, err = store.ReadWorktrees(node.ctx, db)
		if err != nil {
			return err
		}
		for _, target := range targets {
			if _, known := managed[target.root]; known {
				continue
			}
			managed[target.root] = false
			for _, tree := range trees {
				if tree.Path != target.root || tree.Main || !core.ManagedWorkspace(target.root, profile) {
					continue
				}
				owned, err := node.managedWorkspace(db, tree)
				if err != nil {
					return err
				}
				managed[target.root] = managed[target.root] || owned
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, target := range targets {
		absolute := filepath.Clean(filepath.Join(target.root, filepath.FromSlash(target.path)))
		if info, err := os.Lstat(absolute); err == nil && info.Mode()&os.ModeSymlink == 0 {
			if actual, e := filepath.EvalSymlinks(absolute); e == nil {
				absolute = actual
			}
		} else if parent, e := filepath.EvalSymlinks(filepath.Dir(absolute)); e == nil {
			absolute = filepath.Join(parent, filepath.Base(absolute))
		}
		for _, tree := range trees {
			if withinWorkspace(tree.Path, absolute) {
				return &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "entry contains registered resources or Node storage"}
			}
		}
		if withinWorkspace(profile, absolute) || withinWorkspace(absolute, profile) && !managed[target.root] {
			return &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "entry contains registered resources or Node storage"}
		}
	}
	return nil
}

// managedWorkspace reports whether tree is the managed workspace of an
// accessible conversation without a project that uses it. Only the sessions of
// that worktree are read, without their activity summaries.
func (node *Node) managedWorkspace(db *sql.Conn, tree protocol.Worktree) (bool, error) {
	rows, err := db.QueryContext(node.ctx, "SELECT s.id,r.config FROM sessions s JOIN session_revisions r ON r.session=s.id AND r.revision=s.revision WHERE s.worktree=?1 AND s.project IS NULL AND s.state!='removed'", tree.ID.String())
	if err != nil {
		return false, err
	}
	type candidate struct {
		id     protocol.SessionID
		config protocol.SessionConfig
	}
	var candidates []candidate
	for rows.Next() {
		var id string
		var config []byte
		if err = rows.Scan(&id, &config); err != nil {
			break
		}
		value := candidate{config: protocol.DefaultSession().Config}
		if value.id, err = protocol.ParseSessionID(id); err != nil {
			break
		}
		if err = json.Unmarshal(config, &value.config); err != nil {
			break
		}
		candidates = append(candidates, value)
	}
	if err = errors.Join(err, rows.Err(), rows.Close()); err != nil {
		return false, err
	}
	profile := node.profile.Ownership.Path
	for _, session := range candidates {
		if err := store.CheckSessionAccess(node.ctx, db, session.id); err != nil {
			var denied *protocol.Fault
			if errors.As(err, &denied) && denied.Code == protocol.ErrorCodePermissionDenied {
				continue
			}
			return false, err
		}
		expected := core.SessionWorkspace(profile, session.id)
		if session.config.Resource != nil {
			expected, _ = core.ConnectionWorkspace(profile, *session.config.Resource)
		} else if session.config.Assistant != nil {
			expected, _ = core.AssistantWorkspace(profile, *session.config.Assistant)
		}
		if expected == tree.Path {
			return true, nil
		}
	}
	return false, nil
}
func (node *Node) protectWorkspaceMutation(source, root string, command protocol.Command, prepared *files.Prepared, scope externalFileScope) error {
	var targets []entryTarget
	add := func(root, path string) {
		if scope.worktree != "" {
			if local := scope.resultPath(path); filepath.IsAbs(local) {
				root = scope.root
			} else {
				path = local
			}
		}
		if !slices.Contains(targets, entryTarget{root, path}) {
			targets = append(targets, entryTarget{root, path})
		}
	}
	if prepared != nil {
		for _, value := range prepared.Changes {
			add(root, value.Path)
			if value.Destination != nil {
				add(root, *value.Destination)
			}
		}
	}
	switch v := command.Data.(type) {
	case *protocol.CommandWriteFilePayload:
		add(root, v.Path)
	case *protocol.CommandEditFilePayload:
		add(root, v.Path)
	case *protocol.CommandDeleteFilePayload:
		add(root, v.Path)
	case *protocol.CommandMoveFilePayload:
		add(root, v.From)
		add(root, v.To)
	case *protocol.CommandEditNotebookPayload:
		add(root, v.Edit.Path)
	case *protocol.CommandCreateDirectoryPayload:
		add(root, v.Path)
	case *protocol.CommandRenameEntryPayload:
		add(root, v.From)
		add(root, v.To)
	case *protocol.CommandCopyEntryPayload:
		add(root, v.From)
		add(root, v.To)
	case *protocol.CommandCopyEntryToPayload:
		add(source, v.From)
		add(root, v.To)
	case *protocol.CommandMoveEntryToPayload:
		add(source, v.From)
		add(root, v.To)
	case *protocol.CommandTrashEntryPayload:
		add(root, v.Path)
	case *protocol.CommandTrashFilePayload:
		add(root, v.Path)
	case *protocol.FileBrowserAction:
		values, err := files.BrowserTargets(*v)
		if err != nil {
			return err
		}
		for _, value := range values {
			if node.projectRoot != "" {
				if _, err := node.boundedProjectPath(value.Root); err != nil {
					return err
				}
				targetPath := filepath.Join(value.Root, value.Name)
				if _, statErr := os.Lstat(targetPath); statErr == nil {
					if _, err := node.boundedProjectFile(targetPath); err != nil {
						return err
					}
				}
			}
			add(value.Root, value.Name)
		}
	case *protocol.CommandApplyChangesPayload:
		for _, change := range v.Changes {
			raw, _ := json.Marshal(change.Data)
			var value struct {
				Path        string  `json:"path"`
				Destination *string `json:"destination"`
			}
			if err := json.Unmarshal(raw, &value); err != nil {
				return err
			}
			add(root, value.Path)
			if value.Destination != nil {
				add(root, *value.Destination)
			}
		}
	}
	return node.protectEntries(targets)
}

func (node *Node) workspaceSettings(ctx context.Context, command protocol.Command, effect *workspaceCompletion) (protocol.Output, error) {
	var output protocol.Output
	operation := func(ctx context.Context, db *sql.Conn) error {
		switch command.Kind {
		case "read_hooks":
			value, err := store.ReadHooks(ctx, db)
			output = protocol.Output{Kind: "hook_settings", Data: protocol.HooksState{Settings: value, Sandboxed: process.SandboxSupported()}}
			return err
		case "save_hooks":
			v := command.Data.(*protocol.CommandSaveHooksPayload)
			value, err := store.SaveHooks(ctx, db, v.Settings, v.ExpectedRevision)
			output = protocol.Output{Kind: "hook_settings", Data: protocol.HooksState{Settings: value, Sandboxed: process.SandboxSupported()}}
			return err
		case "read_sandbox_settings":
			value, err := store.ReadSandboxSettings(ctx, db)
			output = protocol.Output{Kind: "sandbox_settings", Data: value}
			return err
		case "save_sandbox_settings":
			value, err := store.SaveSandboxSettings(ctx, db, *command.Data.(*protocol.SandboxSettings))
			output = protocol.Output{Kind: "sandbox_settings", Data: value}
			if err != nil {
				return err
			}
			_, err = store.RecordEvents(ctx, db, node.ID(), []protocol.Event{{Kind: "sandbox_settings_changed", Data: protocol.EventSandboxSettingsChangedPayload{Revision: value.Revision}}})
			return err
		}
		return errors.New("workspace settings command required")
	}
	if command.Durable() {
		effect.commit = func(ctx context.Context, db *sql.Conn, out protocol.Output) (protocol.Output, []protocol.Event, error) {
			err := operation(ctx, db)
			return output, nil, err
		}
		return protocol.Output{}, nil
	}
	return outputAfter(&output, node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error { return operation(ctx, db) }))
}
func outputAfter(value *protocol.Output, err error) (protocol.Output, error) { return *value, err }

// recordWorkspaceEffect commits resource metadata and its receipt together and
// answers with the result the ledger holds. When that transaction fails, the
// request is settled in a transaction of its own (Node.settle), so it never
// stays admitted after it ended:
//
//   - an operation that failed, or one with nothing but its result to store,
//     keeps the result it had;
//   - an effect outside the database whose metadata was in the failed
//     transaction is recorded as an unknown outcome: the effect is there and
//     its record is not;
//   - a command whose whole change was in the failed transaction changed
//     nothing, and that failure is its result (Node.unapplied). An attachment
//     whose row did not commit is one of these: the next collection removes
//     its file.
func (node *Node) recordWorkspaceEffect(ctx context.Context, caller protocol.NodeID, request protocol.Request, output protocol.Output, effectErr error, effect *workspaceCompletion) (protocol.Output, error) {
	ran, ranErr := output, effectErr
	var changes []protocol.Event
	// Attachment rows and receipts have no transcript frames. stored.publish
	// already excludes file collection until this effect closes after COMMIT.
	var unlock func()
	if request.Command.Kind != "finish_attachment_upload" || effect.commit != nil {
		unlock = node.agent.LockPublication()
	}
	err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if _, err := db.ExecContext(ctx, "SAVEPOINT workspace_metadata"); err != nil {
			return err
		}
		if effectErr == nil && effect.commit != nil {
			output, changes, effectErr = effect.commit(ctx, db, output)
			if effectErr != nil && effect.external {
				effectErr = unrecordedEffect()
			}
		}
		if effectErr != nil {
			if _, err := db.ExecContext(ctx, "ROLLBACK TO workspace_metadata"); err != nil {
				return err
			}
			changes = nil
		}
		if _, err := db.ExecContext(ctx, "RELEASE workspace_metadata"); err != nil {
			return err
		}
		fileChanges, err := store.FinishFilesCommand(ctx, db, caller, request, output, effectErr)
		if err != nil {
			return err
		}
		changes = append(changes, fileChanges...)
		if _, err = store.RecordEvents(ctx, db, node.ID(), changes); err != nil {
			return err
		}
		return admission.Complete(ctx, db, caller, request.ID, response(output, effectErr))
	})
	if err == nil && unlock != nil {
		node.publish()
		node.conversationEvents(changes)
		// A committed artifact reaches the open conversation; one that opens
		// later reads it in its snapshot.
		if written, ok := output.Data.(protocol.OutputArtifactWrittenPayload); ok && effectErr == nil && output.Kind == "artifact_written" {
			node.feed.Publish(written.Artifact.Session, protocol.ConversationChange{Kind: "artifact", Data: written.Artifact})
		}
	}
	if unlock != nil {
		unlock()
	}
	if err == nil {
		return output, effectErr
	}
	var settled link.Response
	switch {
	case nodeFault(err).(*protocol.Fault).Code == protocol.ErrorCodeOutcomeUnknown:
		// The store could not confirm the commit: the request stays admitted
		// until the next start.
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "operation result could not be recorded; inspect the target before retrying"}
	case ranErr != nil:
		settled = node.settle(caller, request.ID, response(ran, ranErr))
	case effect.external:
		settled = node.settle(caller, request.ID, link.Response{Fault: unrecordedEffect()})
	case effect.commit != nil || request.Command.Kind == "finish_attachment_upload":
		settled = node.unapplied(caller, request.ID, err)
	default:
		settled = node.settle(caller, request.ID, response(ran, nil))
	}
	if settled.Fault != nil {
		return protocol.Output{}, settled.Fault
	}
	return settled.Output, nil
}

func unrecordedEffect() *protocol.Fault {
	return &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "operation completed but its resource metadata could not be recorded; inspect the target before retrying"}
}
