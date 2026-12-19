package live

import (
	"context"
	"io/fs"
	"math"
	"strings"
	"time"
	"unicode"

	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Use the same worktree operations as Files. Keep one controller throughout:
// switching the active project must never redirect a stream or publication.
func (h *windowViewHost) importFile(ctx context.Context, node protocol.NodeID, in view.FileImport) error {
	if node == (protocol.NodeID{}) || in.Worktree == (protocol.WorktreeID{}) || (in.Source == "") == (in.Data == nil) ||
		!fs.ValidPath(in.Path) || in.Path == "." || strings.ContainsAny(in.Path, `\:`) || strings.ContainsFunc(in.Path, unicode.IsControl) {
		return fileActionFault(protocol.ErrorCodeInvalidRequest, "invalid file import")
	}
	entry, ok := h.entryFor(node)
	if !ok || entry.client == nil || entry.client.Target() != node {
		return fileActionFault(protocol.ErrorCodeUnavailable, "execution Node is unavailable")
	}
	controller := entry.client
	source, err := localSource(ctx, in.Source, in.Data, "", math.MaxInt64)
	if err != nil {
		return err
	}
	defer source.reader.Close()
	// create_directory accepts existing real directories, not files or links.
	for i, ch := range in.Path {
		if ch != '/' {
			continue
		}
		req := controller.Prepare(protocol.Command{Kind: "create_directory", Data: protocol.CommandCreateDirectoryPayload{Worktree: in.Worktree, Path: in.Path[:i]}})
		out, err := controller.Settle(ctx, req)
		if err != nil {
			return err
		}
		dir, ok := detail[protocol.OutputDirectoryCreatedPayload](out.Data)
		if !ok || out.Kind != "directory_created" || dir.Path != in.Path[:i] {
			return fileActionFault(protocol.ErrorCodeOutcomeUnknown, "directory creation result changed")
		}
	}
	// A nil ExpectedRevision is create-only, including at publication time.
	spec := protocol.FileUploadSpec{Worktree: in.Worktree, Path: in.Path, Size: source.size, Revision: source.revision}
	out, err := controller.Do(ctx, protocol.Command{Kind: "upload_file", Data: spec})
	if err != nil {
		return err
	}
	upload, ok := detail[protocol.FileUpload](out.Data)
	if !ok || upload.Stream == (protocol.StreamID{}) {
		return fileActionFault(protocol.ErrorCodeInvalidRequest, "invalid file upload descriptor")
	}
	abort := func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = controller.Do(cleanup, protocol.Command{Kind: "cancel_file_transfer", Data: protocol.CommandCancelFileTransferPayload{Stream: upload.Stream}})
	}
	if out.Kind != "file_upload" || !sameWorkspaceUploadSpec(upload.Spec, spec) {
		abort()
		return fileActionFault(protocol.ErrorCodeInvalidRequest, "file upload descriptor changed")
	}
	if err := controller.Upload(ctx, upload.Stream, spec.Size, spec.Revision, source.reader, nil); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		abort()
		return err
	}
	req := controller.Prepare(protocol.Command{Kind: "finish_file_upload", Data: protocol.CommandFinishFileUploadPayload{Worktree: spec.Worktree, Path: spec.Path, Stream: upload.Stream}})
	out, err = controller.Settle(ctx, req)
	if err != nil {
		return err
	}
	written, ok := detail[protocol.FileWritten](out.Data)
	if out.Kind != "file_written" || !ok || written.Path != spec.Path || written.Size != spec.Size || written.Revision != spec.Revision || written.Excerpt != nil {
		return fileActionFault(protocol.ErrorCodeOutcomeUnknown, "file publication result changed")
	}
	return nil
}
