package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/node/files"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/office"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) inspectWorkspaceFiles(ctx context.Context, request protocol.Request, root string, access core.FileAccess, capturedTurn *protocol.TurnID) (protocol.Output, error) {
	if input, ok := request.Command.Data.(*protocol.CommandReadOfficePayload); ok && input.Options.Source.Kind == "attachment" {
		turn := capturedTurn
		if request.Plugin != nil && request.Plugin.Turn != nil {
			if turn != nil && *turn != *request.Plugin.Turn {
				return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "attachment inspection turn mismatch"}
			}
			if turn == nil {
				turn = request.Plugin.Turn
			}
		}
		if turn == nil {
			return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "attachment inspection requires a captured turn"}
		}
		raw, _ := json.Marshal(input.Options.Source.Data)
		var id protocol.AttachmentID
		if err := json.Unmarshal(raw, &id); err != nil {
			return protocol.Output{}, err
		}
		var attachment protocol.Attachment
		err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			attachment, err = store.ResolveTurnAttachment(ctx, db, *turn, id)
			return err
		})
		if err != nil {
			return protocol.Output{}, err
		}
		if attachment.Spec.Worktree != input.Worktree {
			return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "attachment belongs to another worktree"}
		}
		if attachment.Spec.Size > office.Limit {
			return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "Office file exceeds 32 MiB"}
		}
		data, err := node.transfers.AttachmentBytes(ctx, attachment)
		if err != nil {
			return protocol.Output{}, err
		}
		value, err := node.inspectDocumentOptions(ctx, attachment.Spec.Name, data, input.Options)
		return protocol.Output{Kind: "office_content", Data: value}, err
	}
	if request.Command.Kind == "browse_files" && node.projectRoot != "" {
		v := request.Command.Data.(*protocol.CommandBrowseFilesPayload)
		if v.Directory == nil || strings.TrimSpace(*v.Directory) == "" {
			return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "project directory is outside this workspace"}
		}
		bounded, err := node.boundedProjectPath(*v.Directory)
		if err != nil {
			return protocol.Output{}, err
		}
		boundedCmd := *v
		boundedCmd.Directory = &bounded
		req := request
		req.Command.Data = &boundedCmd
		out, err := files.Inspect(ctx, root, req.Command, access, node.inspectDocumentOptions)
		if err != nil {
			return out, err
		}
		if listing, ok := out.Data.(protocol.FileBrowserListing); ok {
			if listing.Parent != nil && !withinWorkspace(*listing.Parent, node.projectRoot) {
				listing.Parent = nil
			}
			var kept []protocol.FileBrowserLocation
			for _, loc := range listing.Locations {
				if withinWorkspace(loc.Path, node.projectRoot) {
					kept = append(kept, loc)
				}
			}
			listing.Locations = kept
			out.Data = listing
		}
		return out, nil
	}
	return files.Inspect(ctx, root, request.Command, access, node.inspectDocumentOptions)
}
func (node *Node) readWorkspaceArtifact(ctx context.Context, request protocol.Request) (protocol.Output, error) {
	return node.readArtifact(ctx, request, store.CaptureArtifactRead)
}

func (node *Node) readArtifact(ctx context.Context, request protocol.Request, captureRead func(context.Context, *sql.Conn, protocol.Request) (store.ArtifactRead, error)) (protocol.Output, error) {
	var capture store.ArtifactRead
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		capture, err = captureRead(ctx, db, request)
		return err
	})
	if err != nil {
		return protocol.Output{}, err
	}
	capture.Content.Html, err = files.ReadArtifactHTML(ctx, node.profile.Ownership.Path, capture.Content.Artifact, capture.Digest)
	if err != nil {
		return protocol.Output{}, err
	}
	// A controller, or a package surface it mounts, composes a document's
	// page from the renderer of its stored revision. Tool reads within a turn
	// keep the fragment alone, so a model never receives renderer code. Without
	// its renderer a document renders as the plain fragment.
	if (request.Plugin == nil || request.Plugin.Turn == nil) && capture.Content.Artifact.Kind == protocol.ArtifactKindDocument {
		if view, err := node.readArtifactView(ctx, capture.Content.Artifact.Package); err == nil {
			capture.Content.View = view
		}
	}
	err = node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		current, err := captureRead(ctx, db, request)
		if err != nil {
			return err
		}
		if current.Digest != capture.Digest || current.Content.Artifact.Revision != capture.Content.Artifact.Revision {
			return unavailable()
		}
		return nil
	})
	return protocol.Output{Kind: "artifact", Data: capture.Content}, err
}
func (node *Node) restoreWorkspaceCheckpoint(ctx context.Context, request protocol.Request, root string, effect *workspaceCompletion) (protocol.Output, error) {
	input := request.Command.Data.(*protocol.CommandRestoreFileCheckpointPayload)
	var capture protocol.ConversationCheckpointContent
	var settled []*protocol.ConversationCheckpointVersion
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		capture, settled, err = store.PrepareCheckpointRestore(ctx, db, input.Session, input.Checkpoint, input.Worktree, root)
		return err
	})
	if err != nil {
		return protocol.Output{}, err
	}
	if err = node.protectEntry(root, capture.File.Path); err != nil {
		return protocol.Output{}, err
	}
	defer node.watches.changed(root, nil)
	value, err := files.RestoreCheckpoint(ctx, root, capture, settled)
	if err == nil {
		// The file is restored; that it was undone is stored with the receipt.
		effect.external = true
		effect.commit = func(ctx context.Context, db *sql.Conn, out protocol.Output) (protocol.Output, []protocol.Event, error) {
			return out, nil, store.MarkCheckpointRestored(ctx, db, input.Checkpoint)
		}
	}
	return protocol.Output{Kind: "file_restored", Data: value}, err
}
func (node *Node) applyWorkspaceHunk(ctx context.Context, request protocol.Request, root string) (protocol.Output, error) {
	input := *request.Command.Data.(*protocol.ConversationCheckpointHunkSelection)
	var capture files.HunkChange
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		capture, err = store.PrepareTurnHunk(ctx, db, input, root)
		return err
	})
	if err != nil {
		return protocol.Output{}, err
	}
	if err = node.protectEntry(root, input.Path); err != nil {
		return protocol.Output{}, err
	}
	defer node.watches.changed(root, nil)
	if input.Operation == protocol.ConversationCheckpointHunkOperationReject {
		value, err := files.RejectHunk(ctx, root, input, capture)
		return protocol.Output{Kind: "hunk_applied", Data: value}, err
	}
	return node.workspace.StageTurnHunk(ctx, root, input, func(text string) (string, error) {
		return files.ApplyHunkText(text, capture.Before, capture.After)
	})
}

func (node *Node) writeWorkspaceArtifact(ctx context.Context, request protocol.Request, effect *workspaceCompletion) (protocol.Output, error) {
	return node.writeArtifact(ctx, request, effect, store.CaptureArtifactWrite)
}

func (node *Node) writeArtifact(ctx context.Context, request protocol.Request, effect *workspaceCompletion, captureWrite func(context.Context, *sql.Conn, protocol.Request, []string, time.Time) (store.ArtifactWrite, error)) (protocol.Output, error) {
	var classes []string
	if request.Plugin != nil {
		classes = node.artifactClasses(ctx, request.Plugin.Package)
	}
	var capture store.ArtifactWrite
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		capture, err = captureWrite(ctx, db, request, classes, time.Now())
		return err
	})
	if err != nil {
		return protocol.Output{}, err
	}
	node.stored.publish(effect)
	digest, err := files.WriteArtifactHTML(ctx, node.profile.Ownership.Path, capture.Artifact, capture.HTML)
	if err != nil {
		return protocol.Output{}, err
	}
	effect.external = true
	effect.commit = func(ctx context.Context, db *sql.Conn, out protocol.Output) (protocol.Output, []protocol.Event, error) {
		value, err := store.PublishArtifactWrite(ctx, db, capture, digest)
		return value, nil, err
	}
	return protocol.Output{Kind: "artifact_written", Data: protocol.OutputArtifactWrittenPayload{Artifact: capture.Artifact, Warnings: capture.Warnings}}, nil
}
