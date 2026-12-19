package live

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type importTransport struct {
	*workspaceUploadTransport
	directories []protocol.CommandCreateDirectoryPayload
}

func (f *importTransport) Dispatch(ctx context.Context, req protocol.Request) (link.Admission, error) {
	if req.Command.Kind != "create_directory" {
		return f.workspaceUploadTransport.Dispatch(ctx, req)
	}
	payload, _ := detail[protocol.CommandCreateDirectoryPayload](req.Command.Data)
	f.directories = append(f.directories, payload)
	done := make(chan link.Response, 1)
	done <- link.Response{Output: protocol.Output{Kind: "directory_created", Data: protocol.OutputDirectoryCreatedPayload{Path: payload.Path}}}
	return link.Admission{Receipt: protocol.Receipt{ID: req.ID, Durable: req.Command.Durable()}, Completion: done}, nil
}

func TestWindowImportFile(t *testing.T) {
	f := &importTransport{workspaceUploadTransport: &workspaceUploadTransport{node: protocol.NodeID{7}, specs: map[protocol.StreamID]protocol.FileUploadSpec{}, bytes: map[protocol.StreamID][]byte{}, outcomes: map[protocol.RequestID]protocol.Output{}}}
	local := &workspaceUploadTransport{node: protocol.NodeID{1}}
	h := &windowViewHost{runtime: &Runtime{controller: client.New(local)}, syncedNodes: map[protocol.NodeID]syncedNodeEntry{f.node: {id: f.node, client: client.New(f)}}}
	payload := []byte{0, 1, 0xff, 0, 4}
	source := filepath.Join(t.TempDir(), "local.bin")
	if err := os.WriteFile(source, payload, 0600); err != nil {
		t.Fatal(err)
	}
	tree := protocol.NewWorktreeID()
	in := view.FileImport{Worktree: tree, Path: "a/b/local.bin", Source: source}
	if err := h.importFile(t.Context(), f.node, in); err != nil {
		t.Fatal(err)
	}
	if len(f.directories) != 2 || f.directories[0].Path != "a" || f.directories[1].Path != "a/b" || f.directories[1].Worktree != tree {
		t.Fatalf("wrong parents: %+v", f.directories)
	}
	in.Source, in.Data, in.Path = "", payload, "paste.png"
	f.uncertain = true
	if err := h.importFile(t.Context(), f.node, in); err != nil {
		t.Fatal(err)
	}
	if len(f.specs) != 2 || len(local.requests) != 0 {
		t.Fatal("wrong target or duplicate publication")
	}
	for id, spec := range f.specs {
		if spec.Worktree != tree || spec.ExpectedRevision != nil || !bytes.Equal(payload, f.bytes[id]) {
			t.Fatalf("changed upload: %+v", spec)
		}
	}
	f.conflict = true
	if err := h.importFile(t.Context(), f.node, in); faultCode(err) != protocol.ErrorCodeRevisionConflict || len(f.specs) != 2 {
		t.Fatalf("overwrote conflict: %v", err)
	}
	for _, invalid := range []view.FileImport{{Worktree: tree, Path: "../outside", Data: payload}, {Worktree: tree, Path: "valid", Source: source, Data: payload}, {Worktree: tree, Path: "valid", Source: "relative"}} {
		if err := h.importFile(t.Context(), f.node, invalid); faultCode(err) != protocol.ErrorCodeInvalidRequest {
			t.Errorf("invalid import: %v", err)
		}
	}
}
